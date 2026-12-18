//! PR Dashboards desktop shell. A Tauri 2 shell around the Go server, which it runs as a sidecar
//! (`prdash --desktop`). The window loads `http://127.0.0.1:<port>` as an external URL, so the
//! page stays same-origin with the API and every Host, Origin and Sec-Fetch-Site check works
//! unchanged. The page gets no Tauri IPC at all (no capabilities, no global): it talks only HTTP.
//! The shell's one outbound call is the signed update check and download.

mod args;
mod nav;
mod protocol;
mod sidecar;
mod supervisor;
mod update;

use std::sync::Arc;
use tauri::{Manager, RunEvent};

fn fail(message: &str, code: i32) -> ! {
    supervisor::show_error(message);
    std::process::exit(code);
}

/// Takes the HomeBase hub token out of the environment into memory.
///
/// The sidecar needs it and nothing else does: a link opened in the browser, or any other child
/// of this process, must not inherit it. The child gets it explicitly (see `sidecar::command`).
fn take_hub_token() -> Option<String> {
    let token = std::env::var("HOMEBASE_HUB_TOKEN")
        .ok()
        .filter(|t| !t.is_empty());
    // `remove_var` is not thread safe against readers of the environment on Unix. This runs first
    // in `run`, before the Tauri builder, GTK, the async runtime or any thread of ours exists,
    // so nothing can be reading the environment at the same time.
    std::env::remove_var("HOMEBASE_HUB_TOKEN");
    token
}

/// Waits for SIGTERM or SIGINT (HomeBase stop, Ctrl+C), then exits the normal way so the exit
/// handler stops the sidecar.
#[cfg(unix)]
async fn exit_on_signal(app: tauri::AppHandle) {
    use tokio::signal::unix::{signal, SignalKind};
    let (Ok(mut term), Ok(mut int)) = (
        signal(SignalKind::terminate()),
        signal(SignalKind::interrupt()),
    ) else {
        return;
    };
    tokio::select! {
        _ = term.recv() => {}
        _ = int.recv() => {}
    }
    app.exit(0);
}

pub fn run() {
    // The environment is read here, once, before the builder or any thread exists.
    let homebase = args::homebase_from(std::env::var("HOMEBASE").ok().as_deref());
    let hub_token = take_hub_token();
    let argv: Vec<String> = std::env::args().collect();
    let port = args::parse_port(&argv).unwrap_or_else(|e| fail(&e, 2));
    let appimage = std::env::var("APPIMAGE").ok();

    let context = tauri::generate_context!();
    // The updater plugin refuses to start without a complete `plugins.updater` entry, which only
    // the release overlay carries. Without one (or with the placeholder key) it is not registered.
    let updates = update::updater_enabled(context.config().plugins.0.get("updater"))
        && update::can_replace_itself(cfg!(target_os = "linux"), appimage.as_deref());

    let path = sidecar::sidecar_path()
        .unwrap_or_else(|e| fail(&format!("PR Dashboards could not start.\n\n{e}"), 1));
    let sup = supervisor::Supervisor::new(port, homebase, path, hub_token);

    let mut builder = tauri::Builder::default()
        // Registered first: a second launch hands over to the running copy and exits.
        .plugin(tauri_plugin_single_instance::init(|app, _args, _cwd| {
            if let Some(window) = app.get_webview_window("main") {
                let _ = window.unminimize();
                let _ = window.show();
                let _ = window.set_focus();
            }
        }));
    if updates {
        builder = builder.plugin(tauri_plugin_updater::Builder::new().build());
    }
    let setup_sup = Arc::clone(&sup);
    let app = builder
        .setup(move |app| {
            let updater = update::Updater::new(
                app.handle().clone(),
                Arc::clone(&setup_sup),
                updates,
                homebase,
            );
            setup_sup.attach(app.handle().clone(), updater);
            #[cfg(unix)]
            tauri::async_runtime::spawn(exit_on_signal(app.handle().clone()));
            if let Err(message) = setup_sup.start() {
                fail(&message, 1);
            }
            Ok(())
        })
        .build(context)
        .unwrap_or_else(|e| fail(&format!("PR Dashboards could not start.\n\n{e}"), 1));

    app.run(move |_handle, event| {
        if matches!(event, RunEvent::ExitRequested { .. } | RunEvent::Exit) {
            sup.shutdown();
        }
    });
}
