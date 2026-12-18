//! The Go server, run as a child process (`prdash --desktop --port N`).
//!
//! The pipes are the protocol (see `protocol`): stdout carries the app's lines, stdin the shell's.
//! stderr is inherited, so the app's log goes where the shell's own goes (HomeBase captures it).
//! Closing stdin is how the app is asked to stop; it shuts down gracefully when it sees the end.
//! On Windows the child also lives in a job object that kills it when the shell goes away, so it
//! can never be orphaned; on Unix an end of stdin does the same when the shell dies.

use std::io::{self, Write};
use std::path::{Path, PathBuf};
use std::process::{Child, ChildStdin, ChildStdout, Command, ExitStatus, Stdio};
use std::sync::{Arc, Mutex, MutexGuard};
use std::thread::sleep;
use std::time::{Duration, Instant};

/// How long a stopping app may take before it is killed.
pub const STOP_GRACE: Duration = Duration::from_secs(5);
const POLL: Duration = Duration::from_millis(25);

/// The sidecar sits next to the shell's executable, where Tauri puts an `externalBin`
/// (without the target triple in its name).
pub fn sidecar_path() -> io::Result<PathBuf> {
    let exe = std::env::current_exe()?;
    let dir = exe
        .parent()
        .ok_or_else(|| io::Error::new(io::ErrorKind::NotFound, "no parent directory"))?;
    Ok(dir.join(if cfg!(windows) {
        "prdash.exe"
    } else {
        "prdash"
    }))
}

/// The command line of the sidecar. The environment is passed through, with the HomeBase hub token
/// set explicitly from the shell's own memory (the shell removed it from its environment at
/// start), so only this child ever has it.
pub fn command(path: &Path, port: u16, hub_token: Option<&str>) -> Command {
    let mut cmd = Command::new(path);
    cmd.arg("--desktop")
        .arg("--port")
        .arg(port.to_string())
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::inherit());
    match hub_token {
        Some(token) => cmd.env("HOMEBASE_HUB_TOKEN", token),
        None => cmd.env_remove("HOMEBASE_HUB_TOKEN"),
    };
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        const CREATE_NO_WINDOW: u32 = 0x0800_0000;
        cmd.creation_flags(CREATE_NO_WINDOW);
    }
    cmd
}

pub struct Sidecar {
    child: Mutex<Child>,
    stdin: Mutex<Option<ChildStdin>>,
}

fn lock<T>(m: &Mutex<T>) -> MutexGuard<'_, T> {
    m.lock().unwrap_or_else(std::sync::PoisonError::into_inner)
}

/// Starts the command, which must have piped stdin and stdout. Returns the handle and the
/// stdout to read the protocol from.
pub fn spawn(mut cmd: Command) -> io::Result<(Arc<Sidecar>, ChildStdout)> {
    let mut child = cmd.spawn()?;
    #[cfg(windows)]
    job::attach(&child);
    let (Some(stdin), Some(stdout)) = (child.stdin.take(), child.stdout.take()) else {
        let _ = child.kill();
        let _ = child.wait();
        return Err(io::Error::other("the sidecar has no pipes"));
    };
    Ok((
        Arc::new(Sidecar {
            child: Mutex::new(child),
            stdin: Mutex::new(Some(stdin)),
        }),
        stdout,
    ))
}

impl Sidecar {
    /// Writes one line (which carries its own newline).
    pub fn send(&self, line: &str) -> io::Result<()> {
        match lock(&self.stdin).as_mut() {
            Some(stdin) => {
                stdin.write_all(line.as_bytes())?;
                stdin.flush()
            }
            None => Err(io::Error::new(io::ErrorKind::BrokenPipe, "stdin is closed")),
        }
    }

    /// Waits up to `limit` for the process to end. `None` when it is still running.
    pub fn wait(&self, limit: Duration) -> Option<ExitStatus> {
        let started = Instant::now();
        loop {
            if let Ok(Some(status)) = lock(&self.child).try_wait() {
                return Some(status);
            }
            if started.elapsed() >= limit {
                return None;
            }
            sleep(POLL);
        }
    }

    /// Closes stdin, waits up to `grace` for a graceful end, then kills. Safe to call twice.
    pub fn stop(&self, grace: Duration) {
        drop(lock(&self.stdin).take());
        if self.wait(grace).is_none() {
            let mut child = lock(&self.child);
            let _ = child.kill();
            let _ = child.wait();
        }
    }
}

#[cfg(windows)]
mod job {
    //! A job object with KILL_ON_JOB_CLOSE: when the shell exits, however it exits, Windows ends
    //! every process in it. The handle is never closed on purpose.

    use std::os::windows::io::AsRawHandle;
    use std::process::Child;
    use std::sync::OnceLock;
    use windows_sys::Win32::Foundation::HANDLE;
    use windows_sys::Win32::System::JobObjects::{
        AssignProcessToJobObject, CreateJobObjectW, JobObjectExtendedLimitInformation,
        SetInformationJobObject, JOBOBJECT_EXTENDED_LIMIT_INFORMATION,
        JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
    };

    /// The job's handle, as an integer (a raw handle is not `Send`).
    static JOB: OnceLock<usize> = OnceLock::new();

    fn create() -> usize {
        // SAFETY: plain Win32 calls with a zeroed, correctly sized structure; a null result is
        // kept as 0 and means "no job" (the child is then still stopped through stdin).
        unsafe {
            let job = CreateJobObjectW(std::ptr::null(), std::ptr::null());
            if job.is_null() {
                return 0;
            }
            let mut info: JOBOBJECT_EXTENDED_LIMIT_INFORMATION = std::mem::zeroed();
            info.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
            let ok = SetInformationJobObject(
                job,
                JobObjectExtendedLimitInformation,
                std::ptr::addr_of!(info).cast(),
                std::mem::size_of::<JOBOBJECT_EXTENDED_LIMIT_INFORMATION>() as u32,
            );
            if ok == 0 {
                return 0;
            }
            job as usize
        }
    }

    pub fn attach(child: &Child) {
        let job = *JOB.get_or_init(create);
        if job != 0 {
            // SAFETY: both handles are valid; the child handle outlives the call.
            unsafe {
                AssignProcessToJobObject(job as HANDLE, child.as_raw_handle() as HANDLE);
            }
        }
    }
}

#[cfg(all(test, unix))]
mod tests {
    use super::*;
    use std::io::{BufRead, BufReader};

    fn sh(script: &str) -> Command {
        let mut cmd = Command::new("sh");
        cmd.arg("-c")
            .arg(script)
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::inherit());
        cmd
    }

    #[test]
    fn command_line_and_token_handling() {
        let cmd = command(Path::new("/x/prdash"), 4317, Some("tok"));
        let args: Vec<_> = cmd
            .get_args()
            .map(|a| a.to_string_lossy().into_owned())
            .collect();
        assert_eq!(args, ["--desktop", "--port", "4317"]);
        let env: Vec<_> = cmd.get_envs().collect();
        assert!(env
            .iter()
            .any(|(k, v)| *k == "HOMEBASE_HUB_TOKEN" && v.is_some()));
        let cmd = command(Path::new("/x/prdash"), 1, None);
        let env: Vec<_> = cmd.get_envs().collect();
        assert!(env
            .iter()
            .any(|(k, v)| *k == "HOMEBASE_HUB_TOKEN" && v.is_none()));
    }

    #[test]
    fn lines_go_both_ways_and_stdin_close_stops_it() {
        let (sc, out) = spawn(sh(
            "echo '{\"type\":\"ready\"}'; read line; echo \"got $line\"",
        ))
        .unwrap();
        let mut lines = BufReader::new(out).lines();
        assert_eq!(lines.next().unwrap().unwrap(), r#"{"type":"ready"}"#);
        sc.send("hello\n").unwrap();
        assert_eq!(lines.next().unwrap().unwrap(), "got hello");
        let started = Instant::now();
        sc.stop(Duration::from_secs(5));
        assert!(started.elapsed() < Duration::from_secs(4));
        assert!(sc.wait(Duration::ZERO).unwrap().success());
        assert!(sc.send("x\n").is_err(), "stdin is closed after stop");
        sc.stop(Duration::from_secs(1)); // twice is fine
    }

    #[test]
    fn a_child_that_ignores_stdin_is_killed_after_the_grace() {
        let (sc, _out) = spawn(sh("sleep 30")).unwrap();
        let started = Instant::now();
        sc.stop(Duration::from_millis(200));
        assert!(started.elapsed() < Duration::from_secs(3));
        let status = sc.wait(Duration::ZERO).unwrap();
        assert!(!status.success());
    }

    #[test]
    fn exit_code_is_reported() {
        let (sc, _out) = spawn(sh("exit 75")).unwrap();
        assert_eq!(sc.wait(Duration::from_secs(5)).unwrap().code(), Some(75));
        assert!(sc.wait(Duration::ZERO).is_some());
    }

    #[test]
    fn a_missing_binary_is_an_error() {
        assert!(spawn(command(Path::new("/nonexistent/prdash"), 1, None)).is_err());
    }
}
