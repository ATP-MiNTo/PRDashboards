# App shell, launch and session

Status: Built. PRD: [PRD.md](../PRD.md). Spec: [TECH_SPEC.md](../TECH_SPEC.md) sections 3, 4 and 8.3. Related: [security.md](security.md), [storage.md](storage.md), [auth.md](auth.md), [desktop-app.md](desktop-app.md), [updates.md](updates.md).

## Purpose

Starts the single binary, serves the embedded UI and the API on `127.0.0.1`, and signs the browser
in with a one-time launch URL. `/` is the dashboard ([command-table.md](command-table.md)) and
`/accounts/` shows "Signed in", the server version and the Connected accounts panel
([auth.md](auth.md)); the dashboard shows it in its Accounts dialog. The poller runs inside the binary ([poller.md](poller.md)).

Differences from the spec:

- `GET /events` streams server-sent events ([poller.md](poller.md)). The web app manifest and
  service worker are described in [installable-app.md](installable-app.md).
- The dashboard has two floating header pills ([header.md](header.md)), a left sidebar with the Settings content toggled by the burger in the left pill ([sidebar-shell.md](sidebar-shell.md)), and a right-hand side panel for the Connected accounts, opened by "Manage accounts" at the bottom of the sidebar ([settings.md](settings.md)). Toasts at the top right confirm a refresh and a theme choice ([toast.md](toast.md)).
- The Next export has pages `/`, `/accounts/`, `/auth/launch/`, `/setup/`, `/auth/done/` and `/oauth/finish/`.
- TanStack Query 5 carries all server state in the UI (`web/src/api/queries.ts`).
- Tailwind CSS 3.4 and daisyUI 4.12 are build-time dev dependencies of the web app. Preflight is off and daisyUI's root styles are off, so the CSS Modules and `globals.css` own the base look: fonts, page background, colour tokens, glass panes, shared control classes and cursors ([theme.md](theme.md)). Components may use Tailwind utilities and daisyUI classes. Only the `winter` (light) and `night` (dark) themes are generated, and their variables (`--b1`, `--bc` and so on) are the base of the tokens.

## Data model

- Files in the data dir (default `~/.prdashboards`, mode 0700): `prdash.lock` (exclusive lock),
  `launch.token` (JSON `{"port":N,"token":"..."}`, newest launch token, mode 0600, atomic write),
  `data.db` (SQLite) and the secrets file: `vault.enc` with a keychain, `secrets.enc` without one
  (all 0600, see [storage.md](storage.md)). The cookie signing key is the secrets item `session.key`. A
  `session.key` file from an earlier version is imported once and deleted.
- API schemas (from [api/openapi.yaml](../../api/openapi.yaml)): `CreateSessionRequest`
  `{launchToken}`, `Session` `{csrfToken, expiresAt, version}`, `Problem`.
- Flags: `--port` (default 4317), `--data-dir`, `--no-browser`, `--desktop` (run as the sidecar of the desktop app, see below), `--version` (prints the stamped version, `dev` when unstamped, and exits) and `--fake` in the e2e build only.
- `--desktop`: the Tauri shell starts the binary and shows `http://127.0.0.1:<port>` in a WebView ([updates.md](updates.md)). It implies no browser and no "Open <url>" line. Logs go to stderr, and stdout carries only JSON protocol lines: `{"type":"ready","url":"http://127.0.0.1:<port>/auth/launch#t=<token>"}` once after the listener is up (the launch token goes only to the parent process), and `{"type":"running"}` when another instance holds the lock (then exit code 75 and nothing is opened). stdin carries the shell's lines; its end or a read error is a graceful shutdown. The secrets backend never prompts in this mode: without an OS keychain the start fails (exit 1) saying the desktop app needs it. `HOMEBASE=1` is read as before. Without the flag nothing changes.
- The desktop app ([desktop-app.md](desktop-app.md)) is a second way to start the same binary: the Tauri shell runs it with `--desktop --port N` and shows the page in its own window instead of a browser tab. The launch URL from the `ready` line goes only to the shell, and the page exchanges its token as in the browser.
- [homebase.json](../../homebase.json): HomeBase app protocol 1. Id `prdash`, branch `main`, the
  start script for macOS and Linux (`bash scripts/start.sh`) and Windows
  (`cmd /c scripts\start.cmd`), health path `/`, Go 1.26, Node 22 and pnpm 10, and the fixed
  `port` 4317, so HomeBase does not proxy it and opens `http://127.0.0.1:4317`, and `open`
  `/homebase/open`, the path HomeBase posts to for a signed-in link ([auth.md](auth.md)), and the `desktop` block with the installed program's path per OS (`%LOCALAPPDATA%\PR Dashboards\PR Dashboards.exe`, `/Applications/PR Dashboards.app/Contents/MacOS/PR Dashboards`, `/usr/bin/pr-dashboards`), so HomeBase 0.14 or later starts the installed app instead of `scripts/start.sh` when it is there ([desktop-app.md](desktop-app.md)).
- `VERSION` is stamped into the binary with `-ldflags "-X main.version=..."` and returned as
  `Session.version`.
- Releases: pushing the tag `vX.Y.Z` runs [release.yml](../../.github/workflows/release.yml). It fails unless the tag equals
  `VERSION`, builds the web export, runs `go test ./...`, cross-builds `windows/amd64` with `CGO_ENABLED=0`, zips
  `prdash.exe`, `LICENSE` and `README.md` as `prdash_<version>_windows_amd64.zip`, writes `SHA256SUMS.txt` and creates the
  GitHub Release with the `CHANGELOG.md` entry of that version as its notes (it fails when the entry is missing). The
  binary is not signed; the README tells users how to check the SHA-256 and what the SmartScreen prompt means. Only
  `windows/amd64` is published: nobody tests arm64. A published tag is never moved: fix forward with a new patch version.

## Code map

Server:

- [server/cmd/prdash/main.go](../../server/cmd/prdash/main.go): flags, signal handling, exit codes.
- [server/cmd/prdash/run.go](../../server/cmd/prdash/run.go): `run`, the start order and wiring, `newHTTPServer` (timeouts), shutdown, and `openRunning` for a second start.
- [server/cmd/prdash/datadir.go](../../server/cmd/prdash/datadir.go): `expandHome`, `prepareDataDir` and `checkPrivateFiles`.
- [server/cmd/prdash/fake_e2e.go](../../server/cmd/prdash/fake_e2e.go): `--fake` (e2e build tag only).
- [server/cmd/prdash/browser.go](../../server/cmd/prdash/browser.go): `browserCommand` and `openBrowser` (no shell).
- [server/cmd/prdash/desktop.go](../../server/cmd/prdash/desktop.go): `--desktop`: the mutex-protected line writer, the stdin reader, `errAlreadyRunning` (`main` maps it to exit 75). The protocol is in [updates.md](updates.md).
- [server/web.go](../../server/web.go): `go:embed` of `server/web/`, filled by the web build. Only `.gitkeep` is committed.
- [server/internal/api/static.go](../../server/internal/api/static.go): static UI server and the "UI not built" page.
- [server/internal/api/server.go](../../server/internal/api/server.go): `New`, handlers.
- [go.work](../../go.work): lets `go test ./server/...` run from the repo root.

Web:

- [web/src/app/page.tsx](../../web/src/app/page.tsx): `/`, calls `GET /api/session` and shows the Command Table.
- [web/src/app/accounts/page.tsx](../../web/src/app/accounts/page.tsx): `/accounts/`, the signed-in state and the accounts panel.
- Other pages: `/setup/`, `/auth/done/` and `/oauth/finish/` are described in [auth.md](auth.md).
- [web/src/app/auth/launch/page.tsx](../../web/src/app/auth/launch/page.tsx): reads the fragment, posts the token, goes to `/`.
- [web/src/lib/launch.ts](../../web/src/lib/launch.ts): `parseLaunchToken` and `runLaunch` (pure logic, no DOM).
- [web/src/api/client.ts](../../web/src/api/client.ts): typed fetch client over the generated [schema.d.ts](../../web/src/api/schema.d.ts).
- [web/next.config.ts](../../web/next.config.ts): `output: 'export'`, `trailingSlash: true`.
- [web/tailwind.config.ts](../../web/tailwind.config.ts): content globs for `web/src`, `corePlugins.preflight: false`, the daisyUI plugin with `themes: ['winter', 'night']`, `base: false` and `logs: false`.
- [web/postcss.config.mjs](../../web/postcss.config.mjs): Tailwind and Autoprefixer.
- [web/src/app/tailwind.css](../../web/src/app/tailwind.css): the `@tailwind` directives, imported by `layout.tsx` before `globals.css`. The build emits them as a static CSS file under `_next/static/`.

Scripts and CI:

- [scripts/start.sh](../../scripts/start.sh), [start.command](../../scripts/start.command), [start.cmd](../../scripts/start.cmd): check `VERSION` (plain `MAJOR.MINOR.PATCH`), check tools, rebuild when the source hash changed, run `bin/prdash`. Extra arguments go to the binary. Both scripts hash the same set of files: `web/`, `server/` and `api/` without `node_modules`, `.next`, `web/out/`, `server/web/`, `web/public/icons/`, `manifest.webmanifest`, `next-env.d.ts` and `*.tsbuildinfo`, plus the lockfiles. [.gitattributes](../../.gitattributes) keeps `start.cmd` CRLF and the shell scripts, `VERSION` and `.nvmrc` LF, because cmd.exe misreads a batch file with bare LF and bash fails on `\r`. The index stores `start.cmd` with LF; the working tree has CRLF on every platform.
- [scripts/windows-smoke.ps1](../../scripts/windows-smoke.ps1): the CI job `windows-smoke` runs it on `windows-latest`. It starts `cmd /c scripts\start.cmd --port 4317 --no-browser` as HomeBase does (stdin redirected, no terminal), waits for the launch URL, requests `/`, starts a second copy to check that it finds the running one, and compares `bin\prdash.exe --version` with `VERSION`. When the runner has no keychain it accepts the exit with "no keychain is available and stdin is not a terminal" after a successful build.
- [.github/workflows/ci.yml](../../.github/workflows/ci.yml) also has `go-windows` (`go vet`, `go test -race ./...` and a `CGO_ENABLED=0` cross-build, in `server/`) so the Windows-only code (`acl_windows.go`, `fsutil` retry, wincred) runs on every pull request.
- [scripts/e2e.mjs](../../scripts/e2e.mjs): `pnpm e2e`, builds the web export and the e2e binary, runs Playwright.
- [server/cmd/prdash/addrinuse_windows.go](../../server/cmd/prdash/addrinuse_windows.go) and [addrinuse_other.go](../../server/cmd/prdash/addrinuse_other.go): `isAddrInUse`.
- [scripts/check-docs.mjs](../../scripts/check-docs.mjs), [scripts/check-version.mjs](../../scripts/check-version.mjs), [scripts/check-coverage.sh](../../scripts/check-coverage.sh).
- [.github/workflows/ci.yml](../../.github/workflows/ci.yml): jobs `go`, `web`, `e2e`, `contract`, `docs`.

## Key flows

1. `scripts/start.sh`: check `go` (against `server/go.mod`), `node` (against `.nvmrc`) and `pnpm`.
   Hash `web/`, `server/` (without `server/web/`), `api/` and the lockfiles. When the hash differs
   from `.build-hash` or `bin/prdash` is missing: `pnpm install --frozen-lockfile`,
   `pnpm -C web build` (which also writes `out/csp.json`), copy `web/out/*` into `server/web/`,
   `go build -trimpath`, store the hash. Then `exec bin/prdash "$@"`.
2. `run`: expand the data dir, `prepareDataDir` (create 0700, refuse a group- or world-writable
   dir on POSIX), take the lock with `flock`, then `checkPrivateFiles` (refuse a `session.key`,
   `secrets.enc` or `data.db` that group or others can access, naming the `chmod 600` to run).
3. Lock held by another instance: with `--desktop` the app writes `{"type":"running"}` to stdout and exits with code 75, opening nothing. Otherwise `openRunning` reads the port and token from `launch.token` and
   opens `http://127.0.0.1:<port>/auth/launch#t=<token>` (or prints it with `--no-browser`), exit
   0. The port comes from the file, so a second start without `--port` still finds an instance on
   another port.
4. Lock acquired: bind `tcp4 127.0.0.1:<port>` (a busy port exits with `port N is busy; ...`; `isAddrInUse` also matches Winsock's `WSAEADDRINUSE`, which `syscall.EADDRINUSE` does not on Windows), open the
   secrets store (keychain-keyed vault, else the passphrase prompt, else exit when there is no terminal), open
   SQLite, load or create the session key, load sessions, create the `Launcher` (writes
   `launch.token` with the port), build the `netguard` client, the GitHub client and `auth.OAuth`,
   build the Jira client, the SSE hub and the poller (which loads the stored snapshot), build the
   handler with `api.New`, serve, start the poller, and open the browser or print the URL to
   stderr. Rotation runs every 60 s. With `--fake` (e2e build) the fakes start first and secrets are in
   memory.
5. Browser: `/auth/launch/#t=...` loads the static page, which clears the fragment with
   `history.replaceState`, posts `{launchToken}` to `POST /api/session`, and on `204` calls
   `location.replace('/')`. `/` calls `GET /api/session` and shows the dashboard, or "Open the app
   with scripts/start.sh" on `401`. `/accounts/` shows "Signed in" and the version.
6. HomeBase: after its own `git fetch`, it runs the start script from `homebase.json` with
   `--port 4317 --no-browser` with `HOMEBASE=1` and the hub variables. The binary then prints
   "prdash: started by HomeBase; open it from HomeBase" and no launch URL (outside HomeBase it
   prints the URL). To open the app, HomeBase posts a signed `{}` to `/homebase/open` and opens
   the returned path, which signs the browser in (step 5). With an older HomeBase that has no `open`
   support it opens `http://127.0.0.1:4317/`: a session cookie from an earlier sign-in shows the
   dashboard, otherwise "Open the app with scripts/start.sh", and running the script once more signs
   the browser in through `openRunning` (step 3). The start scripts run `pnpm install` with
   `--config.confirm-modules-purge=false`, because pnpm otherwise aborts without a terminal when it
   wants to purge `node_modules`.
7. SIGINT or SIGTERM (on Windows also Ctrl+C, Ctrl+Break and closing the console window, which Go maps to these): `srv.Shutdown` with a 10 s limit, 4 s on Windows because it kills a console process about 5 s after the window is closed (`shutdownTimeout`; the SSE hub closes its streams first), stop the poller and rotation, remove `launch.token`,
   release the lock.

## Outside calls

None.

## Rules and invariants

- The listener is `tcp4` on `127.0.0.1` and the port is fixed. Never `0.0.0.0`, `::` or a random port.
  When the port is not 4317 the binary logs a warning, because OAuth callbacks are registered for 4317.
- Order at start: data dir, mode check, lock, bind. The lock is released and `launch.token` removed
  on shutdown.
- The browser opens through `open`, `xdg-open` or `rundll32 url.dll,FileProtocolHandler`, run
  without a shell.
- The launch URL is never written to the log.
- The UI is served with `http.FileServerFS` semantics: `/auth/launch` redirects to `/auth/launch/`,
  directories without an `index.html` are not listed, dotfiles and `csp.json` are not served, and an
  unknown path gets `404.html` from the export when present. With no web build embedded, every
  non-API path answers `503` with a plain page that says to run `scripts/start.sh`.
- The HTTP server sets `ReadHeaderTimeout` 10 s and `ReadTimeout` 30 s. `WriteTimeout` stays unset
  on purpose: a write deadline would cut off the long-lived SSE stream (`/events`). The hub sets a
  deadline per write instead. Handlers that must not hang rely on the request context and the outbound client
  timeouts instead.
- The web app has no inline script beyond what Next emits, no external fonts or CDNs (Tailwind and daisyUI are compiled into the static CSS at build time, and the Inter and Space Grotesk font files are emitted under `_next/static/media/` from the `@fontsource-variable` packages, so `font-src 'self'` is enough), no inline `<style>` blocks or `style` attributes (`csp-hashes.mjs` fails the build on either, because the CSP allows only `style-src 'self'`), and no
  `dangerouslySetInnerHTML` (ESLint enforces it).
- Generated code (`server/internal/api/gen`, `web/src/api/schema.d.ts`) is committed and never
  edited by hand. `pnpm gen` regenerates it, and CI fails when the result differs.
- Every merged change bumps `VERSION` and `CHANGELOG.md` (checked by `scripts/check-version.mjs`).

## Tests

- [server/cmd/prdash/desktop_test.go](../../server/cmd/prdash/desktop_test.go): `--desktop` ([updates.md](updates.md)).
- [server/cmd/prdash/main_test.go](../../server/cmd/prdash/main_test.go): flags, data dir modes, private file refusal, browser commands, start, shutdown cleanup, second instance reading the port from the launch file, busy port (`isAddrInUse`, also on Windows), `--version`, shutdown timeout, bind address, server timeouts, restart with sessions kept, legacy key import, no-terminal exit, file backend.
- [e2e/](../../e2e/playwright.config.ts): Playwright specs, see [auth.md](auth.md).
- [server/internal/api/static_test.go](../../server/internal/api/static_test.go): static serving, redirect, 404 page, empty embed fallback.
- [server/internal/api/api_test.go](../../server/internal/api/api_test.go): launch flow end to end.
- [web/src/lib/launch.test.ts](../../web/src/lib/launch.test.ts), [web/src/app/accounts/page.test.tsx](../../web/src/app/accounts/page.test.tsx), [web/src/app/auth/launch/page.test.tsx](../../web/src/app/auth/launch/page.test.tsx), [web/src/api/client.test.ts](../../web/src/api/client.test.ts).
- [scripts/check-docs.test.mjs](../../scripts/check-docs.test.mjs) and [scripts/check-version.test.mjs](../../scripts/check-version.test.mjs) and [scripts/start.test.mjs](../../scripts/start.test.mjs) (`pnpm test:scripts`).
