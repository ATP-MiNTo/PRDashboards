# Desktop app

Status: Partial. The shell is built, unit tested and bundled as a `.deb` on Linux, and it was run headless there against the real sidecar. Nothing of it has run on real Windows or macOS (only compiled for Windows, and built in CI for both): the window, the Windows job object, the NSIS and DMG installers, Gatekeeper and SmartScreen, the in-app update on every OS and the HomeBase start of the installed program are untested. PRD: [PRD.md](../PRD.md) (not in it). Spec: [TECH_SPEC.md](../TECH_SPEC.md) (not in it). Related: [updates.md](updates.md), [app-shell.md](app-shell.md), [security.md](security.md), [auth.md](auth.md), [installable-app.md](installable-app.md), [homebase-notifications.md](homebase-notifications.md).

## Purpose

An installable program for Windows, macOS and Linux: a Tauri 2 shell with one window that shows the dashboard, and the Go server inside it as a sidecar. The person installs it, opens it like any program and gets in-app updates ([updates.md](updates.md)). It is the same app as `scripts/start.sh`: the same server, the same page, the same data dir (`~/.prdashboards`), so a person can switch between them (not at the same time: only one copy runs, the second says so).

Decisions:

- The page is loaded from the loopback server as an external URL (`http://127.0.0.1:<port>`), never from Tauri's own assets. It stays same-origin with the API, so every Host, Origin, Sec-Fetch-Site, session and CSRF check works unchanged. The shell's own `frontendDist` is a one-line splash page that is never shown.
- The page has no Tauri IPC: `app.security.capabilities` is empty, `withGlobalTauri` is false and no plugin command is exposed. All native work (the sidecar, links, updates) is done by Rust from events it sees, never on a request of the page.
- Closing the window quits the app. There is no tray and no background mode.
- Linux: the binary is `pr-dashboards` (the sidecar is `prdash` next to it). Windows and macOS keep the product name "PR Dashboards".
- Updates exist only when the build carries the updater overlay with a real public key ([updates.md](updates.md)). A plain build answers every check with "Updates are not set up in this build." A Linux copy can replace itself only as an AppImage; a `.deb` is updated by reinstalling.

## Data model

- Nothing of its own is stored. The data dir, the database and the secrets belong to the sidecar ([storage.md](storage.md)).
- Identity, in [tauri.conf.json](../../desktop/src-tauri/tauri.conf.json): product name and main binary "PR Dashboards", identifier `com.atpminto.prdashboards`, version equal to `VERSION`, publisher and copyright "ATP-MiNTo", category DeveloperTool. The Windows WiX `upgradeCode` is `1b4e60ae-ee27-4e12-ba17-31e545dd829c`: it must never change, or an MSI upgrade installs next to the old one. [tauri.linux.conf.json](../../desktop/src-tauri/tauri.linux.conf.json) sets the main binary to `pr-dashboards`.
- Bundles: `nsis` (current user, WebView2 bootstrapper), `msi`, `dmg`, `app`, `deb`, `appimage`. macOS 11 or later, signed ad hoc (`signingIdentity "-"`), no hardened runtime, no notarization.
- [tauri.updater.conf.json](../../desktop/src-tauri/tauri.updater.conf.json), merged with `--config` only in release builds: `bundle.createUpdaterArtifacts`, the public key (the placeholder `REPLACE_WITH_TAURI_SIGNER_PUBLIC_KEY` until the owner pastes the real one), the endpoint `https://github.com/ATP-MiNTo/PRDashboards/releases/latest/download/latest.json` and Windows `installMode` passive.
- Versions: `tauri.conf.json`, `Cargo.toml` and `Cargo.lock` carry the `VERSION` value; `pnpm version-check` fails when one differs.
- Environment read once at start: `HOMEBASE` (on only when exactly `1`) and `HOMEBASE_HUB_TOKEN`. Command line: `--port N` (default 4317, 1 to 65535; anything else is an error dialog and exit 2).
- Pinned: `@tauri-apps/cli` 2.13.1 (exact). The crates resolve to what `Cargo.lock` holds (tauri 2.12.7, tauri-plugin-updater 2.14.1, tauri-plugin-single-instance 2.5.5, tauri-plugin-opener 2.7.3).

## Code map

Shell ([desktop/src-tauri/src](../../desktop/src-tauri/src)):

- [lib.rs](../../desktop/src-tauri/src/lib.rs): `run` (environment, builder, single instance, updater registration, setup, exit handler), `take_hub_token`, `exit_on_signal` (SIGTERM and SIGINT on Unix).
- [args.rs](../../desktop/src-tauri/src/args.rs): `parse_port`, `homebase_from`.
- [sidecar.rs](../../desktop/src-tauri/src/sidecar.rs): `sidecar_path`, `command`, `spawn`, `Sidecar` (`send`, `wait`, `stop`), the Windows job object.
- [protocol.rs](../../desktop/src-tauri/src/protocol.rs): `parse_line`, `Event`, `UpdateMsg::to_line`, `cap_notes`.
- [supervisor.rs](../../desktop/src-tauri/src/supervisor.rs): `Supervisor` (start, reader thread, ready timeout, restart, shutdown, the window), `exit_action` (the exit policy, pure), `valid_ready_url`, `open_external`.
- [nav.rs](../../desktop/src-tauri/src/nav.rs): `decide`, `next_auth`, `decide_new_window`, `is_loopback`, `is_auth_start` (pure).
- [update.rs](../../desktop/src-tauri/src/update.rs): `Updater` (`check`, `install`), `updater_enabled`, `can_replace_itself`.
- [build.rs](../../desktop/src-tauri/build.rs): in a debug build, an empty sidecar placeholder when the real one is missing, so `cargo check`, `clippy` and `test` need no Go build. A release build never gets one.
- [splash/index.html](../../desktop/splash/index.html): the `frontendDist`. [icons/](../../desktop/src-tauri/icons) come from [app-icon.png](../../desktop/app-icon.png) (drawn by [web/scripts/pwa-assets.mjs](../../web/scripts/pwa-assets.mjs) at 1024 px) with `pnpm tauri icon desktop/app-icon.png`.

Repository:

- [scripts/build-sidecar.mjs](../../scripts/build-sidecar.mjs): `pnpm desktop:sidecar [--target <triple>]` builds the web export when missing, embeds it in `server/web`, and builds Go with `CGO_ENABLED=0 -trimpath -ldflags "-X main.version=<VERSION>"` into `desktop/src-tauri/binaries/prdash-<triple>[.exe]` (git-ignored). `goTarget`, `sidecarName`, `hostTriple`.
- [scripts/release-manifest.mjs](../../scripts/release-manifest.mjs): `stage` and `manifest` ([updates.md](updates.md)). [scripts/check-version.mjs](../../scripts/check-version.mjs): `checkDesktopVersions`.
- [.github/workflows/ci.yml](../../.github/workflows/ci.yml): jobs `rust` and `desktop`. [release.yml](../../.github/workflows/release.yml): jobs `windows` (zip, draft), `desktop` and `manifest`.
- [homebase.json](../../homebase.json): the `desktop` block.
- Server side: [server/cmd/prdash/desktop.go](../../server/cmd/prdash/desktop.go) ([updates.md](updates.md)).

## Key flows

1. **Start.** `run` reads `HOMEBASE` and takes `HOMEBASE_HUB_TOKEN` out of the environment into memory, parses `--port`, registers the single-instance plugin (a second launch focuses the window of the first and exits) and the updater plugin when enabled, builds the app and, in `setup`, starts the sidecar: `prdash --desktop --port N` next to the executable, stdin and stdout piped, stderr inherited (HomeBase's log gets it), the hub token set explicitly in the child's environment. On Windows it runs without a console and inside a job object that kills it when the shell goes away.
2. **Ready.** The reader thread of the child parses its JSON lines ([updates.md](updates.md) has the protocol). `ready` carries the launch URL: the shell accepts it only when it is the app's own origin, then opens the window (label `main`, "PR Dashboards", 1440 x 900, minimum 960 x 640) on it, or points the existing window at it after a restart. The URL is never logged. If `ready` does not come within 60 seconds the shell says "PR Dashboards could not start." and exits 1.
3. **Already running.** `running` (or exit code 75) means another copy holds the data dir. Under HomeBase the shell exits 75 silently (HomeBase says it); otherwise it shows "PR Dashboards is already running from scripts/start.sh or HomeBase. Close that copy, then open the app again." and exits 75.
4. **The sidecar ends.** Before `ready`: a dialog with a generic text (the exit code, never its output) and the same exit code. After `ready`: one automatic restart (the next `ready` points the window at the new address); a second end shows "PR Dashboards stopped unexpectedly." and exits 1.
5. **Navigation.** `on_navigation` runs `decide`: the app's origin is allowed; any other http or https address is cancelled and opened in the system browser; any other scheme is cancelled. Sign-in exception: when the window goes to `/oauth/github/start` or `/oauth/atlassian/start` on the origin, https navigations are allowed (company SSO hops included) until the window is back on the origin. `target=_blank` links and `window.open` (every GitHub and Jira link of the UI) arrive at `on_new_window` of `WebviewWindowBuilder` (available in the pinned Tauri): http and https are opened in the system browser and the new window is always denied; other schemes are dropped.
6. **Update.** `check` and `install` lines go to `Updater` ([updates.md](updates.md)).
7. **Stop.** Closing the window calls `app.exit(0)`. On `ExitRequested` and `Exit` the shell closes the child's stdin, waits up to 5 seconds for its graceful stop, then kills it. SIGTERM and SIGINT (HomeBase stop on macOS and Linux) take the same path; on Windows HomeBase's WM_CLOSE closes the window. If the shell dies without cleaning up, the end of stdin stops the app (Unix) or the job object kills it (Windows).
8. **Build and release.** `pnpm desktop:build` builds the sidecar and the bundles for the host. CI builds them for the three systems without the overlay. A release builds them with the overlay when the signing secret is set ([updates.md](updates.md)).

## Outside calls

None to GitHub or Jira. The shell makes one kind of outbound call: the signed update check and download to this repository's GitHub Releases ([updates.md](updates.md)). It opens links in the system browser, which is the person's program, not a call by the shell.

## Rules and invariants

- The shell never loads anything but the app's own origin, except the provider's https pages during a sign-in. No other scheme is ever loaded or opened.
- The page has no IPC: no capability, no `withGlobalTauri`, no plugin registered for it. `tauri-plugin-opener` is used as a Rust library only.
- Nothing the sidecar prints is logged or shown. Dialog texts are fixed words and an exit code. The launch URL and the hub token are never logged.
- The hub token lives in the shell's memory and the child's environment only. It is removed from the shell's own environment first thing in `run`, before any thread exists (`remove_var` is not thread safe on Unix), so no other child (a browser opened for a link) inherits it.
- The sidecar is always stopped with the shell: stdin closed, 5 seconds, then killed; on Windows also by the job object. Never an orphan.
- The shell never installs an update under HomeBase (`HOMEBASE=1`), whatever the app asks.
- Updates run only from signed artifacts: the plugin checks the signature against the public key in the build before it installs.
- The version of `tauri.conf.json`, `Cargo.toml` and `Cargo.lock` equals `VERSION`.
- `cargo fmt`, `cargo clippy -D warnings` and `cargo test` pass in `desktop/src-tauri` (CI job `rust`).

## Tests

- Rust unit tests, run by `cargo test` in `desktop/src-tauri`: [nav.rs](../../desktop/src-tauri/src/nav.rs) (the decision table, the sign-in state, new windows), [protocol.rs](../../desktop/src-tauri/src/protocol.rs) (lines in and out, notes cut at a line boundary and under both limits), [sidecar.rs](../../desktop/src-tauri/src/sidecar.rs) (the command and the token, lines both ways, graceful stop, kill after the grace, exit code 75, a missing binary; Unix only), [supervisor.rs](../../desktop/src-tauri/src/supervisor.rs) (the exit policy, the ready URL check), [update.rs](../../desktop/src-tauri/src/update.rs) (the updater config check, the shipped overlay), [args.rs](../../desktop/src-tauri/src/args.rs).
- Node tests, `pnpm test:scripts`: [build-sidecar.test.mjs](../../scripts/build-sidecar.test.mjs), [release-manifest.test.mjs](../../scripts/release-manifest.test.mjs), [check-version.test.mjs](../../scripts/check-version.test.mjs).
- CI: the `desktop` job builds the NSIS, app and DMG (macOS builds both, since Tauri deletes the `.app` when it makes only a DMG) and deb bundles and checks they exist (the deb must hold `/usr/bin/pr-dashboards` and `/usr/bin/prdash`).
- By hand on Linux (not automated): the built binary under `xvfb-run` with a keyring starts the sidecar, loads the page (the launch URL, the session and the API calls were served) and a SIGTERM stops both with nothing left running.
