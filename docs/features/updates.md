# In-app updates and the desktop mode

Status: Built. The Go side, the API, the UI and the Tauri shell are built; the shell's update path has been compiled and unit tested but not run against a real release on Windows, macOS or Linux (see [desktop-app.md](desktop-app.md)). PRD: [PRD.md](../PRD.md). Spec: [TECH_SPEC.md](../TECH_SPEC.md). Related: [desktop-app.md](desktop-app.md), [app-shell.md](app-shell.md), [settings.md](settings.md), [header.md](header.md), [security.md](security.md), [storage.md](storage.md), [merge-and-transition.md](merge-and-transition.md), [poller.md](poller.md), [dialog-and-popover.md](dialog-and-popover.md).

## Purpose

The app becomes a desktop app: a Tauri 2 shell ([desktop-app.md](desktop-app.md), in `desktop/`, not in the Go or web code) starts `prdash --desktop` as a sidecar and shows `http://127.0.0.1:<port>` in a WebView window. The page keeps talking only HTTP to the Go server; it has no Tauri IPC. The shell checks for and installs updates with `tauri-plugin-updater`. The Go server owns the update state, the check schedule, the pause and the API, and talks to the shell over the sidecar's stdout and stdin as JSON lines. This feature is not in the PRD or the spec.

What the person sees, only in the desktop app (`supported`):

- An "Update available" circle with a dot in the header's right pill while an update is available ([header.md](header.md)). It opens the update dialog.
- An Updates section in the Settings sidebar: the version, a status sentence, the time of the last check, "Check now", whether the automatic checks are on or paused (with "Resume"), and "See what's new" when an update is available ([settings.md](settings.md)).
- The update dialog: "Update to <latest>", "You have <current>", the notes of every version between them newest first, and "Update and restart", "Pause auto-update" and "Later".

The server makes no outside call for any of this. Everything that touches the network (the update manifest, the download, the signature check, the install) is the shell's.

Without `--desktop` the service exists with `supported: false`: `GET /api/update` answers it, the three write routes answer `409 update_unsupported`, no section or button is shown, nothing is scheduled.

Decisions:

- A manual check is allowed while the automatic checks are paused; the pause stops only the schedule.
- A pause lasts until a newer version of the app runs: it is stored with the running version, and a start at another version clears it.
- An update to a version that is not newer than the running one is treated as "none".
- A running version that is not `x.y.z` (a `dev` build) cannot be compared: the shell's `available` stands, and the notes list is empty ("first version or unknown shows nothing").
- While a check or an install runs, `Check()` does nothing. An install is refused (`update_busy`) while a merge, a transition (including a retry) or a poller refresh is running, and also when an install has already started.
- When HomeBase runs the app (`HOMEBASE=1`) the app can see updates but not install them (`installable: false`): HomeBase's copy is built from a git checkout and a restart would orphan it.

## Data model

- Settings key `update.paused_at_version` ([storage.md](storage.md)): the app version at which the automatic checks were paused, as a plain string. Absent when not paused. `store.UpdatePausedVersion` and `store.SaveUpdatePausedVersion` (an empty value deletes the key). At start `Service.Load` compares it with the running version: when they differ the key is removed and the pause is off.
- In memory only (`update.Service`, behind one mutex): `state` (`idle`, `checking`, `none`, `available`, `installing`, `error`), `latest`, `entries`, `paused`, `lastChecked`, `message`. Nothing else is stored; after a restart the state is `idle` until the next check.
- API schemas (from [api/openapi.yaml](../../api/openapi.yaml)):
  - `UpdateState` `{supported, installable, state, current, latest (string|null), entries[], paused, lastChecked (date-time|null), message}`.
  - `UpdateEntry` `{version, date ("YYYY-MM-DD" or ""), groups[]}` and `UpdateGroup` `{title, items[]}`.
  - `UpdatePauseRequest` `{paused}` (no other field).
- The `update` event of `GET /events` carries the same JSON as `GET /api/update` (`update.Snapshot`, with the same tags; a test compares them). The hub keeps the last one and replays it to a new stream.

## Code map

Server:

- [server/internal/update/notes.go](../../server/internal/update/notes.go): pure. `ParseVersion` (strict `x.y.z`), `Compare`, `Entries(notes, current, latest)`. No network, no database, no clock. In the coverage gate ([scripts/check-coverage.sh](../../scripts/check-coverage.sh)).
- [server/internal/update/service.go](../../server/internal/update/service.go): `Service` (`New`, `Load`, `Run`, `Snapshot`, `Check`, `Install`, `SetPaused`, `Apply`), the `Shell`, `Store` and `Publisher` interfaces, the typed errors `ErrUnsupported`, `ErrNotInstallable`, `ErrNoUpdate`, `ErrBusy`, `ErrInvalidInput`. The clock and the timer (`After`) are injected. `Busy` functions are injected, so the package imports neither `merge` nor `poller`.
- [server/cmd/prdash/desktop.go](../../server/cmd/prdash/desktop.go): the protocol: `lineWriter` (mutex-protected JSON line writer over stdout), `shellLink` (the `Shell` that writes commands), `readShell` (stdin reader), `errAlreadyRunning` and the exit code 75.
- [server/cmd/prdash/run.go](../../server/cmd/prdash/run.go) and [main.go](../../server/cmd/prdash/main.go): the `--desktop` flag, logs to stderr, no browser, the `ready` line, the stdin goroutine, the no-prompt secrets backend, wiring of the service (`merge.Service.Busy`, `poller.Status().Running`).
- [server/internal/api/handlers_update.go](../../server/internal/api/handlers_update.go): `GetUpdate`, `CheckUpdate`, `InstallUpdate`, `PutUpdatePause` and the mapping of the typed errors to 409 problems.
- [server/internal/store/settings.go](../../server/internal/store/settings.go): the two functions of the pause key. [server/internal/events/events.go](../../server/internal/events/events.go): the `Update` event name. [server/internal/merge/flow.go](../../server/internal/merge/flow.go): `Service.Busy`.

Shell ([desktop/src-tauri/src](../../desktop/src-tauri/src)):

- [update.rs](../../desktop/src-tauri/src/update.rs): `Updater` answers `check` and `install`; `updater_enabled` decides whether the plugin is registered; `can_replace_itself`.
- [protocol.rs](../../desktop/src-tauri/src/protocol.rs): `UpdateMsg::to_line` writes the `update-state` lines and cuts the notes. [supervisor.rs](../../desktop/src-tauri/src/supervisor.rs): reads the app's `check` and `install` lines, stops the sidecar for an install (`stop_for_update`, `resume_after_failed_update`).
- [tauri.updater.conf.json](../../desktop/src-tauri/tauri.updater.conf.json): the overlay with the public key and endpoint. [scripts/release-manifest.mjs](../../scripts/release-manifest.mjs): `stage`, `manifest`.

Web:

- [web/src/api/client.ts](../../web/src/api/client.ts) (`getUpdate`, `checkUpdate`, `installUpdate`, `putUpdatePause`), [queries.ts](../../web/src/api/queries.ts) (`useUpdate`, `useCheckUpdate`, `useInstallUpdate`, `usePauseUpdate`, key `keys.update`). `useUpdate` reads once (`staleTime: Infinity`, no refetch on focus, no polling); the mutations store the answer with `setQueryData`.
- [web/src/components/CommandTable/useSnapshotEvents.ts](../../web/src/components/CommandTable/useSnapshotEvents.ts): the `update` listener sets the query data, in every tab (the leader hands it over the BroadcastChannel). It refetches nothing.
- [web/src/components/Update/UpdateDialog.tsx](../../web/src/components/Update/UpdateDialog.tsx), [UpdateButton.tsx](../../web/src/components/Update/UpdateButton.tsx), [UpdatesSection.tsx](../../web/src/components/Update/UpdatesSection.tsx), [Update.module.css](../../web/src/components/Update/Update.module.css). The header renders `UpdateButton`, `SettingsContent` renders `UpdatesSection` when `supported`.

## Key flows

1. **Start (desktop).** The shell runs `prdash --desktop --port N` (the default data dir, shared with `scripts/start.sh`) and passes `HOMEBASE=1` and the hub variables through when HomeBase started it. `run` takes the lock, listens, opens the secrets store (keychain only), builds the update service with `Supported: true`, starts the stdin reader and `Service.Run`, and writes the `ready` line. The shell loads the URL in the WebView; the page exchanges the launch token as in [app-shell.md](app-shell.md).
2. **Schedule.** `Service.Run` waits 10 s after start, then every 24 h. Each time it is neither paused nor busy checking, it calls `Check`, which sets `checking`, publishes, and sends `{"type":"check"}`. While paused the tick sends nothing.
3. **Shell answers.** The shell writes `update-state` lines to the app's stdin as its state changes. `readShell` decodes them and calls `Service.Apply`, which validates, computes the notes (`Entries(notes, current, version)`), stores the state and publishes the `update` event. The browsers store the event's payload; the header button appears.
4. **Check now.** The Settings button calls `POST /api/update/check`: `Service.Check` (also when paused; a no-op while `checking` or `installing`) answers 202 with the state; the result arrives as `update` events.
5. **Install.** The dialog calls `POST /api/update/install`: `Service.Install` refuses when unsupported, not installable, nothing is available or an install is running, or when `merge.Service.Busy()` or `poller.Status().Running` is true; otherwise it sets `installing`, publishes and sends `{"type":"install"}`. The shell downloads, installs and restarts the whole app; the dialog shows "Installing… the app will restart".
6. **Pause.** "Pause auto-update" calls `PUT /api/update/pause {"paused":true}`: the version is stored under `update.paused_at_version`, the event is published, the dialog closes. "Resume" sends `false` and the key is deleted. After the next installed update the app starts at another version and `Load` clears the pause.
7. **Stop.** The shell closes the sidecar's stdin (or exits). `readShell` returns, the run context is cancelled and the normal graceful shutdown runs (see [app-shell.md](app-shell.md)).

### The shell's side

- **Availability.** The updater plugin is registered only when `plugins.updater` is complete (an https endpoint list and a public key that is not empty or the placeholder `REPLACE_WITH_TAURI_SIGNER_PUBLIC_KEY`) and, on Linux, the copy runs as an AppImage (`APPIMAGE` is set). Otherwise `check` and `install` are answered with `{"type":"update-state","state":"error","message":"Updates are not set up in this build."}`. A plain build, a local build and a `.deb` are in this case.
- **Check.** On `check` the shell sends `checking`, asks the endpoint on the async runtime and sends `none`, `available` (version, date as `YYYY-MM-DD` and the release notes, which are the CHANGELOG markdown) or `error` ("The update check failed."). One check or install runs at a time; a `check` while one runs is dropped. The notes are cut to 512 KiB at a line boundary, and further when the escaped line would pass 1 MiB, so the app never sees a line over its limit.
- **Install.** On `install` the shell sends `installing`, takes the update of the last check (it checks again when there is none), downloads it (the plugin verifies its signature against the public key before it returns), stops the sidecar gracefully (stdin closed, up to 5 seconds, then killed, so the installer can replace its file), installs and restarts the app. If the download fails it sends `error` ("The update could not be installed.") and keeps running; if the install fails after the sidecar was stopped, the sidecar is started again and then the same `error` is sent. Under HomeBase (`HOMEBASE=1`) the shell never installs: it answers `error`, as the app refuses first.
- **Platforms.** Windows installs the NSIS setup in passive mode (the installer closes the app); macOS replaces the `.app` from the `.app.tar.gz` and restarts; Linux replaces the AppImage.

### The release manifest

A tag `vX.Y.Z` runs [release.yml](../../.github/workflows/release.yml): the `windows` job builds the zip and creates the release as a draft, the `desktop` job builds the installers on each OS (with the updater overlay when the secret `TAURI_SIGNING_PRIVATE_KEY` is set, and `TAURI_SIGNING_PRIVATE_KEY_PASSWORD` for its password) and uploads them with their `.sig` files, and the `manifest` job downloads the signatures, runs `scripts/release-manifest.mjs manifest` and uploads `latest.json`, then publishes the draft. File names have spaces replaced by dashes, because GitHub rewrites them.

`latest.json` is `{version, notes, pub_date, platforms}`. `notes` is the raw markdown of the newest 30 CHANGELOG entries (the app filters the versions between the installed one and the latest). `platforms`: `windows-x86_64` (the NSIS `-setup.exe` and its signature), `darwin-aarch64` (the `.app.tar.gz`) and `linux-x86_64` (the AppImage), each `{signature, url}` with the url of the release asset. The script fails before writing anything when the tag is not `v` plus `VERSION`, the CHANGELOG has no entry for it, or a platform has no or an empty signature. Without the signing secret the `manifest` job skips `latest.json` with a warning and still publishes the release: no installed app sees it as an update. Intel macs and ARM Windows or Linux are not in the manifest.

### The protocol

JSON Lines: one JSON object per line, UTF-8, `\n` ends a line, no blank-line framing. Both directions use an object with a `type` string.

App to shell (the sidecar's stdout; nothing else is ever written to stdout in desktop mode, the logs go to stderr):

| Line | When |
| --- | --- |
| `{"type":"ready","url":"http://127.0.0.1:<port>/auth/launch#t=<token>"}` | Once, after the listener is up and the server is serving. The URL holds the one-time launch token; it goes only to the parent process and is never logged. |
| `{"type":"running"}` | Once, when another instance holds the data dir lock. The app then exits with code 75 and opens nothing. |
| `{"type":"check"}` | The shell must check for an update now and answer with `update-state` lines. |
| `{"type":"install"}` | The shell must download and install the update it reported, then restart the app. |

Shell to app (the sidecar's stdin; lines up to 1 MiB):

```json
{"type":"update-state","state":"checking|none|available|installing|error","version":"x.y.z","date":"...","notes":"<markdown>","message":"..."}
```

- `state` is required and one of the five. `version` is required (strict `x.y.z`) for `available`. `date` is accepted and not used (the dates come from the notes). `notes` is CHANGELOG-format markdown of at most 512 KiB (more is refused and the state stays as it was). `message` is for `error`: it is cleaned (control characters removed, whitespace collapsed) and cut to 200 characters; without one the app says "The update check failed.". Fields that do not apply are omitted.
- The shell should send `checking` when it starts a check, then `none`, `available` or `error`; `installing` when the install starts; `error` when it fails. `available` for a version that is not newer than the running one is taken as `none`.
- A line with an unknown `type` is ignored (a debug log without its content). A line that is not JSON is ignored with a warning that does not include it. An invalid `update-state` is ignored with a warning that names the reason, not the content. Blank lines are skipped.
- End of file or a read error cancels the run context: the app shuts down gracefully. A line over 1 MiB is discarded with a warning (no content) and reading goes on. The shell therefore closes stdin to stop the app, and must keep the pipe open while it runs.

Exit codes in desktop mode: 0 after a graceful stop, 1 for a start failure (including no OS keychain), 2 for bad flags, 75 when another instance is running (after writing `running`).

### Release notes format

`Entries` reads the notes the shell passes (the release body, which is the CHANGELOG entry): sections `## [X.Y.Z] - YYYY-MM-DD`, groups `### Title`, bullets `- item` (or `*`), continuation lines indented. It keeps the versions with `current < version <= latest`, newest first. Limits: 30 entries, 8 groups per entry, 40 items per group, an item cut to 600 characters, a group title to 40. Item text is plain: markdown links become their text, control and format characters (including bidi overrides) are removed, whitespace is collapsed, backticks stay. Bullets before the first `###` form a group with an empty title. Content inside code fences and sections that are not `## [version]` are skipped. A date that is not a real `YYYY-MM-DD` becomes `""`. If the running version is not valid, or nothing is newer, the list is empty.

## Outside calls

None from the Go side. The shell makes the only call: `GET` of `https://github.com/ATP-MiNTo/PRDashboards/releases/latest/download/latest.json`, then the download of the installer it names, through the updater plugin (https only; the plugin follows GitHub's redirects to its asset host). It sends nothing about the person. Nothing is installed unless the signature matches the public key built into the app.

## Rules and invariants

- `supported` is true only with `--desktop`. Without it no command is ever sent and the three write routes answer `409 update_unsupported`.
- All four routes pass the whole middleware chain (Host, Sec-Fetch-Site, Origin, session, CSRF, body size, schema). `PUT /api/update/pause` rejects any body but `{"paused": bool}`.
- Problem codes (all 409): `update_unsupported`, `update_not_installable`, `update_none`, `update_busy`. The text of a problem is ours; nothing from the shell is echoed except the cleaned `message` in the state.
- Nothing from the shell is logged beyond fixed words. The `ready` URL (with the launch token) is written only to stdout.
- `Service` never holds its mutex across a write to the shell. State changes are published while the lock is held, so events keep their order.
- Only `store` touches SQLite, and `update` does not import `merge`, `poller` or `store`.
- In desktop mode the secrets backend never prompts: stdin is the protocol pipe. Without an OS keychain the start fails with "the desktop app needs the OS keychain".
- The shell never installs under HomeBase, never installs an unsigned or wrongly signed update, and makes no other outside call ([desktop-app.md](desktop-app.md)).
- The notes are rendered as text (`<li>{item}</li>`); there is no `dangerouslySetInnerHTML` and no inline style.
- No polling in the browser: the state follows the `update` event.

## Tests

- [notes_test.go](../../server/internal/update/notes_test.go): versions, comparison, the sample CHANGELOG, ranges, ordering and duplicates, every limit, text cleaning.
- [service_test.go](../../server/internal/update/service_test.go): initial state and JSON shape, unsupported, single-flight check and a check while paused, send failures, every `Apply` branch and the invalid inputs, install refusals and success, the pause round trip and its clearing by a new version, event publishing, the schedule with an injected timer.
- [update_api_test.go](../../server/internal/api/update_api_test.go): the routes, the flow, the four 409 codes, unsupported and nil service, pause validation, the whole middleware stack on every route, and the equality of the event payload and the GET body.
- [store_test.go](../../server/internal/store/store_test.go): the pause key round trip. [flow_test.go](../../server/internal/merge/flow_test.go): `Busy`.
- [desktop_test.go](../../server/cmd/prdash/desktop_test.go): the flag, stdout carries only the `ready` line, no browser, stdin EOF stops the app, the end-to-end protocol (check, ignored lines, available, install), `running` and exit code 75, no passphrase prompt, non-desktop unchanged, the line writer, the stdin limit (an oversize line is discarded and reading goes on).
- Shell: [update.rs](../../desktop/src-tauri/src/update.rs) and [protocol.rs](../../desktop/src-tauri/src/protocol.rs) tests (the config check, the placeholder, the lines, the notes cap), [release-manifest.test.mjs](../../scripts/release-manifest.test.mjs) (stage, manifest, the failures). The download and install themselves are not tested.
- [Update.test.tsx](../../web/src/components/Update/Update.test.tsx): the header button, the dialog (entries, none, not installable, pause, install, busy), the section. [HeaderUpdate.test.tsx](../../web/src/components/Header/HeaderUpdate.test.tsx): the button in the header. [useSnapshotEvents.test.tsx](../../web/src/components/CommandTable/useSnapshotEvents.test.tsx): the `update` event. [client.test.ts](../../web/src/api/client.test.ts): the wrappers.
