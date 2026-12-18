//! In-app updates. The page never reaches GitHub; only this module does, through the official
//! updater plugin, which accepts nothing that is not signed with the app's updater key. The Go
//! server owns the state and the schedule: it sends `check` and `install` over the sidecar's
//! stdout and this module answers with `update-state` lines (see `protocol`).
//!
//! The plugin reads its endpoint, public key and Windows install mode from `plugins.updater` of
//! the Tauri config, which the build overlay `tauri.updater.conf.json` adds. A plain build has no
//! such entry and the plugin would refuse to start, so it is registered only when
//! [`updater_enabled`] says the entry is complete and its key is not the placeholder. Otherwise
//! every `check` and `install` is answered with an error state and nothing else happens.

use crate::protocol::UpdateMsg;
use crate::supervisor::Supervisor;
use serde_json::Value;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use tauri::AppHandle;
use tauri_plugin_updater::{Update, UpdaterExt};

/// What `tauri.updater.conf.json` holds until the owner pastes the real public key.
pub const PUBKEY_PLACEHOLDER: &str = "REPLACE_WITH_TAURI_SIGNER_PUBLIC_KEY";

pub const MSG_NOT_SET_UP: &str = "Updates are not set up in this build.";
pub const MSG_CHECK_FAILED: &str = "The update check failed.";
pub const MSG_INSTALL_FAILED: &str = "The update could not be installed.";
pub const MSG_NOT_HERE: &str = "This copy is updated outside the app.";

/// Whether the `plugins.updater` entry is complete: it parses as the plugin's own config (an
/// `https` endpoint list and a key) and the key is not empty or the placeholder.
pub fn updater_enabled(entry: Option<&Value>) -> bool {
    let Some(entry) = entry else {
        return false;
    };
    let key = entry.get("pubkey").and_then(Value::as_str).unwrap_or("");
    if key.trim().is_empty() || key.contains(PUBKEY_PLACEHOLDER) {
        return false;
    }
    serde_json::from_value::<tauri_plugin_updater::Config>(entry.clone()).is_ok_and(|c| {
        // The plugin allows plain http in a debug build; this app never does.
        !c.endpoints.is_empty() && c.endpoints.iter().all(|e| e.scheme() == "https")
    })
}

/// A Linux copy can replace itself only as an AppImage (the plugin needs `APPIMAGE`); a `.deb`
/// belongs to the package manager.
pub fn can_replace_itself(linux: bool, appimage: Option<&str>) -> bool {
    !linux || appimage.is_some_and(|p| !p.is_empty())
}

pub struct Updater {
    app: AppHandle,
    sup: Arc<Supervisor>,
    /// The plugin is registered and this copy may replace itself.
    enabled: bool,
    homebase: bool,
    /// One check or install at a time.
    busy: AtomicBool,
    /// The update the last check found; installed as is, so nothing is fetched twice.
    found: Mutex<Option<Update>>,
}

struct Busy<'a>(&'a AtomicBool);

impl Drop for Busy<'_> {
    fn drop(&mut self) {
        self.0.store(false, Ordering::SeqCst);
    }
}

impl Updater {
    pub fn new(app: AppHandle, sup: Arc<Supervisor>, enabled: bool, homebase: bool) -> Arc<Self> {
        Arc::new(Self {
            app,
            sup,
            enabled,
            homebase,
            busy: AtomicBool::new(false),
            found: Mutex::new(None),
        })
    }

    fn take_busy(&self) -> Option<Busy<'_>> {
        (!self.busy.swap(true, Ordering::SeqCst)).then(|| Busy(&self.busy))
    }

    fn cached(&self) -> Option<Update> {
        self.found
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner)
            .clone()
    }

    fn remember(&self, update: Option<Update>) {
        *self
            .found
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner) = update;
    }

    /// `{"type":"check"}`: runs on the async runtime and answers with state lines.
    pub fn check(self: &Arc<Self>) {
        if !self.enabled {
            self.sup.send(&UpdateMsg::Error(MSG_NOT_SET_UP.into()));
            return;
        }
        let this = Arc::clone(self);
        tauri::async_runtime::spawn(async move {
            let Some(_busy) = this.take_busy() else {
                return;
            };
            this.sup.send(&UpdateMsg::Checking);
            let msg = match this.fetch().await {
                Ok(None) => UpdateMsg::None,
                Ok(Some(u)) => UpdateMsg::Available {
                    version: u.version.clone(),
                    date: u.date.map(|d| d.date().to_string()),
                    notes: u.body.clone(),
                },
                Err(()) => UpdateMsg::Error(MSG_CHECK_FAILED.into()),
            };
            this.sup.send(&msg);
        });
    }

    /// One request to the release endpoint; remembers what it found.
    async fn fetch(&self) -> Result<Option<Update>, ()> {
        let update = self
            .app
            .updater()
            .map_err(|_| ())?
            .check()
            .await
            .map_err(|_| ())?;
        self.remember(update.clone());
        Ok(update)
    }

    /// `{"type":"install"}`: downloads and verifies, stops the sidecar, installs and restarts.
    pub fn install(self: &Arc<Self>) {
        if self.homebase || !self.enabled {
            // The app refuses too; this is the second lock on the door.
            let why = if self.enabled {
                MSG_NOT_HERE
            } else {
                MSG_NOT_SET_UP
            };
            self.sup.send(&UpdateMsg::Error(why.into()));
            return;
        }
        let this = Arc::clone(self);
        tauri::async_runtime::spawn(async move {
            let Some(_busy) = this.take_busy() else {
                return;
            };
            this.sup.send(&UpdateMsg::Installing);
            if !this.run_install().await {
                this.sup.send(&UpdateMsg::Error(MSG_INSTALL_FAILED.into()));
            }
        });
    }

    /// Returns only when the install failed (a success restarts the app).
    async fn run_install(&self) -> bool {
        let update = match self.cached() {
            Some(u) => u,
            None => match self.fetch().await {
                Ok(Some(u)) => u,
                _ => return false,
            },
        };
        // The plugin verifies the signature against the configured key before it returns.
        let Ok(bytes) = update.download(|_, _| {}, || {}).await else {
            return false;
        };
        // The installer replaces the sidecar's file, so the app is stopped first, gracefully.
        self.sup.stop_for_update();
        if update.install(bytes).is_err() {
            // Nothing was replaced: bring the app back so the person is not left without one.
            self.sup.resume_after_failed_update();
            return false;
        }
        // Windows hands over to the installer inside `install`; the others restart here.
        self.app.restart()
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    fn entry(pubkey: &str) -> Value {
        json!({
            "pubkey": pubkey,
            "endpoints": ["https://github.com/ATP-MiNTo/PRDashboards/releases/latest/download/latest.json"],
            "windows": { "installMode": "passive" }
        })
    }

    #[test]
    fn a_complete_entry_with_a_real_key_is_enabled() {
        assert!(updater_enabled(Some(&entry("dW50cnVzdGVkIGNvbW1lbnQ="))));
    }

    #[test]
    fn missing_placeholder_or_incomplete_is_not() {
        assert!(!updater_enabled(None));
        assert!(!updater_enabled(Some(&entry(PUBKEY_PLACEHOLDER))));
        assert!(!updater_enabled(Some(&entry(""))));
        assert!(!updater_enabled(Some(&entry("  "))));
        assert!(!updater_enabled(Some(&json!({ "pubkey": "k" }))));
        assert!(!updater_enabled(Some(
            &json!({ "pubkey": "k", "endpoints": [] })
        )));
        assert!(!updater_enabled(Some(
            &json!({ "endpoints": ["https://a.test/x.json"] })
        )));
        assert!(!updater_enabled(Some(&json!(null))));
        // An insecure endpoint is refused.
        assert!(!updater_enabled(Some(&json!({
            "pubkey": "k", "endpoints": ["http://a.test/x.json"]
        }))));
    }

    /// The shipped overlay is a complete entry, but its key is still the placeholder until the
    /// owner pastes the real one.
    #[test]
    fn the_shipped_overlay_is_complete_and_waits_for_a_key() {
        let overlay: Value =
            serde_json::from_str(include_str!("../tauri.updater.conf.json")).unwrap();
        let entry = &overlay["plugins"]["updater"];
        let placeholder = entry["pubkey"] == PUBKEY_PLACEHOLDER;
        assert_eq!(updater_enabled(Some(entry)), !placeholder);
        let mut with_key = entry.clone();
        with_key["pubkey"] = Value::from("dW50cnVzdGVkIGNvbW1lbnQ=");
        assert!(updater_enabled(Some(&with_key)));
        assert_eq!(overlay["bundle"]["createUpdaterArtifacts"], true);
        assert_eq!(entry["windows"]["installMode"], "passive");
        assert_eq!(
            entry["endpoints"],
            json!([
                "https://github.com/ATP-MiNTo/PRDashboards/releases/latest/download/latest.json"
            ])
        );
    }

    #[test]
    fn linux_needs_an_appimage() {
        assert!(can_replace_itself(false, None));
        assert!(can_replace_itself(true, Some("/home/u/PR.AppImage")));
        assert!(!can_replace_itself(true, None));
        assert!(!can_replace_itself(true, Some("")));
    }

    #[test]
    fn busy_guard_releases_on_drop() {
        let flag = AtomicBool::new(false);
        assert!(!flag.swap(true, Ordering::SeqCst));
        {
            let _b = Busy(&flag);
        }
        assert!(!flag.load(Ordering::SeqCst));
    }
}
