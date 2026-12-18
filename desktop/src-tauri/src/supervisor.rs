//! Runs the sidecar and the window that shows it.
//!
//! One `Supervisor` owns the child process. A reader thread per child parses its stdout lines and
//! acts on them (`ready` opens the window, `running` ends the shell, `check` and `install` go to
//! the updater). A child that ends before `ready` ends the shell with the same exit code; one that
//! ends after `ready` is restarted once, and a second end is final. Nothing the child prints is
//! logged: the `ready` URL holds the one-time launch token.

use crate::nav;
use crate::protocol::{parse_line, Event, UpdateMsg};
use crate::sidecar::{self, Sidecar, STOP_GRACE};
use crate::update::Updater;
use std::io::{BufRead, BufReader};
use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, AtomicU32, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, OnceLock};
use std::time::Duration;
use tauri::{AppHandle, Manager, Url, WebviewUrl, WebviewWindowBuilder};

/// How long the app has to say `ready`.
pub const READY_TIMEOUT: Duration = Duration::from_secs(60);
/// The exit code of an app that found another copy running.
pub const EXIT_ALREADY_RUNNING: i32 = 75;

pub const TITLE: &str = "PR Dashboards";
const MSG_START_FAILED: &str = "PR Dashboards could not start.";
const MSG_RUNNING: &str = "PR Dashboards is already running from scripts/start.sh or HomeBase. Close that copy, then open the app again.";
const MSG_STOPPED: &str = "PR Dashboards stopped unexpectedly.";

/// What to do when the sidecar ends on its own.
#[derive(Debug, PartialEq, Eq)]
pub enum ExitAction {
    /// Start it again (the first end after `ready`).
    Restart,
    /// End the shell with `code`, after showing `message` when there is one.
    Fatal { code: i32, message: Option<String> },
}

/// Pure policy. `ready`: the child had said `ready`. `crashes`: how many restarts happened.
/// `code`: its exit code (`None` when a signal ended it).
pub fn exit_action(ready: bool, crashes: u32, code: Option<i32>, homebase: bool) -> ExitAction {
    if ready {
        return if crashes == 0 {
            ExitAction::Restart
        } else {
            ExitAction::Fatal {
                code: 1,
                message: Some(MSG_STOPPED.into()),
            }
        };
    }
    match code {
        Some(EXIT_ALREADY_RUNNING) => ExitAction::Fatal {
            code: EXIT_ALREADY_RUNNING,
            message: (!homebase).then(|| MSG_RUNNING.into()),
        },
        Some(c) if c != 0 => ExitAction::Fatal {
            code: c,
            message: Some(format!(
                "{MSG_START_FAILED}\n\nThe background service exited with code {c}."
            )),
        },
        _ => ExitAction::Fatal {
            code: 1,
            message: Some(format!(
                "{MSG_START_FAILED}\n\nThe background service stopped."
            )),
        },
    }
}

/// The address the page is loaded from: the app's own origin, nothing else.
pub fn valid_ready_url(raw: &str, port: u16) -> Option<Url> {
    let url = Url::parse(raw).ok()?;
    nav::is_loopback(&url, port).then_some(url)
}

struct Slot {
    /// Counts starts, so a reader of an older child knows it is stale.
    generation: u64,
    sidecar: Option<Arc<Sidecar>>,
    ready: bool,
}

pub struct Supervisor {
    port: u16,
    homebase: bool,
    path: PathBuf,
    /// Kept in memory only, for the child's environment.
    hub_token: Option<String>,
    slot: Mutex<Slot>,
    restarts: AtomicU32,
    shutting_down: AtomicBool,
    in_auth: Arc<AtomicBool>,
    app: OnceLock<AppHandle>,
    updater: OnceLock<Arc<Updater>>,
}

/// Shows `message` (when there is one) and ends the process. The sidecar is stopped first.
pub fn show_error(message: &str) {
    rfd::MessageDialog::new()
        .set_level(rfd::MessageLevel::Error)
        .set_title(TITLE)
        .set_description(message)
        .set_buttons(rfd::MessageButtons::Ok)
        .show();
}

impl Supervisor {
    pub fn new(port: u16, homebase: bool, path: PathBuf, hub_token: Option<String>) -> Arc<Self> {
        Arc::new(Self {
            port,
            homebase,
            path,
            hub_token,
            slot: Mutex::new(Slot {
                generation: 0,
                sidecar: None,
                ready: false,
            }),
            restarts: AtomicU32::new(0),
            shutting_down: AtomicBool::new(false),
            in_auth: Arc::new(AtomicBool::new(false)),
            app: OnceLock::new(),
            updater: OnceLock::new(),
        })
    }

    fn slot(&self) -> MutexGuard<'_, Slot> {
        self.slot
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner)
    }

    pub fn attach(&self, app: AppHandle, updater: Arc<Updater>) {
        let _ = self.app.set(app);
        let _ = self.updater.set(updater);
    }

    /// Writes an update state to the app. Failures are silent: the app may be gone.
    pub fn send(&self, msg: &UpdateMsg) {
        let sidecar = self.slot().sidecar.clone();
        if let Some(sidecar) = sidecar {
            let _ = sidecar.send(&msg.to_line());
        }
    }

    /// Starts the sidecar and its reader.
    pub fn start(self: &Arc<Self>) -> Result<(), String> {
        let cmd = sidecar::command(&self.path, self.port, self.hub_token.as_deref());
        let (child, stdout) =
            sidecar::spawn(cmd).map_err(|e| format!("{MSG_START_FAILED}\n\n{e}"))?;
        let generation = {
            let mut slot = self.slot();
            slot.generation += 1;
            slot.sidecar = Some(Arc::clone(&child));
            slot.ready = false;
            slot.generation
        };
        let this = Arc::clone(self);
        std::thread::spawn(move || this.read(generation, &child, stdout));
        let this = Arc::clone(self);
        std::thread::spawn(move || {
            std::thread::sleep(READY_TIMEOUT);
            let waiting = {
                let slot = this.slot();
                slot.generation == generation && !slot.ready
            };
            if waiting && !this.shutting_down.load(Ordering::SeqCst) {
                this.fatal(Some(MSG_START_FAILED), 1);
            }
        });
        Ok(())
    }

    fn current(&self, generation: u64) -> bool {
        self.slot().generation == generation && !self.shutting_down.load(Ordering::SeqCst)
    }

    fn read(
        self: &Arc<Self>,
        generation: u64,
        child: &Arc<Sidecar>,
        stdout: std::process::ChildStdout,
    ) {
        for line in BufReader::new(stdout).lines() {
            let Ok(line) = line else { break };
            if !self.current(generation) {
                return;
            }
            self.on_event(generation, parse_line(&line));
        }
        // The pipe closed: the app is ending. Give it a moment, then make sure.
        if child.wait(STOP_GRACE).is_none() {
            child.stop(Duration::ZERO);
        }
        let code = child.wait(Duration::ZERO).and_then(|s| s.code());
        self.on_exit(generation, code);
    }

    fn on_event(self: &Arc<Self>, generation: u64, event: Event) {
        match event {
            Event::Ready { url } => {
                let Some(url) = valid_ready_url(&url, self.port) else {
                    return;
                };
                {
                    let mut slot = self.slot();
                    if slot.generation != generation {
                        return;
                    }
                    slot.ready = true;
                }
                self.show_window(url);
            }
            Event::Running => {
                let message = (!self.homebase).then_some(MSG_RUNNING);
                self.fatal(message, EXIT_ALREADY_RUNNING);
            }
            Event::Check => {
                if let Some(updater) = self.updater.get() {
                    updater.check();
                }
            }
            Event::Install => {
                if let Some(updater) = self.updater.get() {
                    updater.install();
                }
            }
            Event::Ignored => {}
        }
    }

    fn on_exit(self: &Arc<Self>, generation: u64, code: Option<i32>) {
        let ready = {
            let mut slot = self.slot();
            if slot.generation != generation || self.shutting_down.load(Ordering::SeqCst) {
                return;
            }
            slot.sidecar = None;
            slot.ready
        };
        let restarts = self.restarts.load(Ordering::SeqCst);
        match exit_action(ready, restarts, code, self.homebase) {
            ExitAction::Restart => {
                self.restarts.fetch_add(1, Ordering::SeqCst);
                if let Err(message) = self.start() {
                    self.fatal(Some(&message), 1);
                }
            }
            ExitAction::Fatal { code, message } => self.fatal(message.as_deref(), code),
        }
    }

    /// Ends the whole process: the dialog (when there is a message), the sidecar, the exit code.
    fn fatal(&self, message: Option<&str>, code: i32) -> ! {
        if let Some(message) = message {
            show_error(message);
        }
        self.shutdown();
        std::process::exit(code);
    }

    /// Stops the sidecar for good: stdin closed, up to 5 s, then killed. Safe to call twice.
    pub fn shutdown(&self) {
        self.shutting_down.store(true, Ordering::SeqCst);
        let sidecar = self.slot().sidecar.take();
        if let Some(sidecar) = sidecar {
            sidecar.stop(STOP_GRACE);
        }
    }

    /// Stops the sidecar before an update replaces its file. Its reader goes stale quietly.
    pub fn stop_for_update(&self) {
        let sidecar = {
            let mut slot = self.slot();
            slot.generation += 1;
            slot.sidecar.take()
        };
        if let Some(sidecar) = sidecar {
            sidecar.stop(STOP_GRACE);
        }
    }

    /// Starts the sidecar again after an update failed to install.
    pub fn resume_after_failed_update(self: &Arc<Self>) {
        if let Err(message) = self.start() {
            self.fatal(Some(&message), 1);
        }
    }

    /// Opens the window on the page, or points the existing one at the new address (after the
    /// sidecar was restarted). Runs on the main thread.
    fn show_window(self: &Arc<Self>, url: Url) {
        let Some(app) = self.app.get().cloned() else {
            return;
        };
        let port = self.port;
        let in_auth = Arc::clone(&self.in_auth);
        let handle = app.clone();
        let _ = app.run_on_main_thread(move || {
            if let Some(window) = handle.get_webview_window("main") {
                let _ = window.navigate(url);
                let _ = window.show();
                let _ = window.set_focus();
                return;
            }
            let nav_app = handle.clone();
            let nav_auth = Arc::clone(&in_auth);
            let new_app = handle.clone();
            let built = WebviewWindowBuilder::new(&handle, "main", WebviewUrl::External(url))
                .title(TITLE)
                .inner_size(1440.0, 900.0)
                .min_inner_size(960.0, 640.0)
                .resizable(true)
                .on_navigation(move |target| {
                    let auth = nav_auth.load(Ordering::SeqCst);
                    let decision = nav::decide(target, port, auth);
                    match decision {
                        nav::Decision::Allow => {
                            nav_auth.store(nav::next_auth(target, port, auth), Ordering::SeqCst);
                            true
                        }
                        nav::Decision::External => {
                            open_external(&nav_app, target);
                            false
                        }
                        nav::Decision::Deny => false,
                    }
                })
                .on_new_window(move |target, _features| {
                    if nav::decide_new_window(&target) == nav::Decision::External {
                        open_external(&new_app, &target);
                    }
                    tauri::webview::NewWindowResponse::Deny
                })
                .build();
            match built {
                Ok(window) => {
                    // Closing the window quits the whole app (no tray).
                    let quit = handle.clone();
                    window.on_window_event(move |event| {
                        if let tauri::WindowEvent::CloseRequested { .. } = event {
                            quit.exit(0);
                        }
                    });
                }
                Err(e) => {
                    eprintln!("could not open the window: {e}");
                    show_error(MSG_START_FAILED);
                    handle.exit(1);
                }
            }
        });
    }
}

/// Hands an http or https address to the system browser. Anything else is refused here too.
pub fn open_external(_app: &AppHandle, url: &Url) {
    if !matches!(url.scheme(), "http" | "https") {
        return;
    }
    if tauri_plugin_opener::open_url(url.as_str(), None::<&str>).is_err() {
        eprintln!("could not open a link in the system browser");
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn exit_policy() {
        use ExitAction::*;
        let msg = |a: &ExitAction| match a {
            Fatal { message, .. } => message.clone(),
            Restart => None,
        };
        // Before ready: the same code, with a generic message that never carries output.
        for (code, want) in [
            (Some(1), 1),
            (Some(2), 2),
            (Some(3), 3),
            (None, 1),
            (Some(0), 1),
        ] {
            match exit_action(false, 0, code, false) {
                Fatal { code, message } => {
                    assert_eq!(code, want);
                    assert!(message.unwrap().starts_with(MSG_START_FAILED));
                }
                Restart => panic!("restarted before ready"),
            }
        }
        // Already running: passthrough of 75, silent under HomeBase.
        assert_eq!(
            exit_action(false, 0, Some(75), true),
            Fatal {
                code: 75,
                message: None
            }
        );
        let a = exit_action(false, 0, Some(75), false);
        assert!(matches!(&a, Fatal { code: 75, .. }));
        assert!(msg(&a).unwrap().contains("already running"));
        // After ready: one restart, then final.
        assert_eq!(exit_action(true, 0, Some(1), false), Restart);
        assert_eq!(exit_action(true, 0, None, true), Restart);
        assert_eq!(exit_action(true, 0, Some(0), false), Restart);
        assert!(matches!(
            exit_action(true, 1, Some(1), false),
            Fatal {
                code: 1,
                message: Some(_)
            }
        ));
    }

    #[test]
    fn ready_url_must_be_the_apps_own_origin() {
        let ok = "http://127.0.0.1:4317/auth/launch#t=secret";
        assert!(valid_ready_url(ok, 4317).is_some());
        for bad in [
            "http://127.0.0.1:4318/auth/launch#t=x",
            "https://127.0.0.1:4317/",
            "http://localhost:4317/",
            "http://evil.test/",
            "file:///etc/passwd",
            "javascript:1",
            "not a url",
            "",
        ] {
            assert!(valid_ready_url(bad, 4317).is_none(), "{bad}");
        }
    }
}
