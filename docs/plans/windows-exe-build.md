# Plan: ship prdash as a Windows .exe

Status: Steps 1 to 10 are built, as one change in 2.11.0 (see "Built differently from the plan" below).
Step 11 (code signing) is not started. When a step lands, its PR updates the
feature docs it touches ([app-shell.md](../features/app-shell.md),
[security.md](../features/security.md), [storage.md](../features/storage.md)) and ticks the step
here.

Related: [architecture.md](../architecture.md), [TECH_SPEC.md](../TECH_SPEC.md),
[ci.yml](../../.github/workflows/ci.yml), [start.cmd](../../scripts/start.cmd),
[start.sh](../../scripts/start.sh).

## 1. Purpose and when it is worth it

Today a Windows user needs Go, Node and pnpm installed and runs `scripts\start.cmd`, which builds
the app on their machine. This plan adds a prebuilt `prdash.exe` per release, so a user downloads a
zip, unpacks it and double-clicks.

It is worth doing when at least one of these is true:

- Someone who does not have a Go and Node toolchain needs to run the dashboard on Windows.
- More than one Windows user runs the dashboard and the build on each machine is a support cost.
- We want `start.cmd` and the Windows-only code (`acl_windows.go`, wincred) tested on every PR
  instead of by hand.

It is not worth doing if the only Windows user is a developer with the toolchain. In that case do
only Phase 1 (CI on Windows plus the bug fixes), which keeps `start.cmd` honest, and stop.

## 2. Scope and non-goals

In scope:

- A `windows-latest` CI job: `go test -race ./...` and a smoke test of `scripts\start.cmd`.
- Fixes for the Windows defects listed in section 3.
- A release workflow that builds `windows/amd64` (and optionally `windows/arm64`), zips them,
  writes SHA-256 checksums and attaches everything to a GitHub Release.
- A decision on code signing and a SmartScreen note for users.
- A manual Windows verification checklist.

Non-goals:

- An installer (MSI, MSIX, winget, Scoop, Chocolatey). A zip is enough for now.
- A tray icon, a Windows service, auto start, auto update.
- A GUI-subsystem build (`-H windowsgui`). The console is needed, see 3.12.
- Linux and macOS release binaries. The same workflow can add them later, but this plan does not.
- Changing the security model. The binary still binds `127.0.0.1` only and keeps secrets in the
  OS keychain or the encrypted file.

## 3. Readiness findings

Each finding from the first survey was checked against the files in this worktree (branch
`claude/project-thread-rdnltw`, `origin/main` at `1660228`). "Confirmed" means the file says so.
"Corrected" means the first survey was wrong or too strong. "Open" means it can only be settled by
running on Windows, and step 2 does that. Line numbers are from this commit; they will drift.

### 3.1 Cross-compiling works (confirmed)

- `server/go.mod` has `go 1.26.0` and `toolchain go1.27.4`. Dependencies: `modernc.org/sqlite
  v1.63.0` (pure Go, no cgo), `github.com/zalando/go-keyring v0.2.8` (wincred through
  `github.com/danieljoos/wincred v1.2.3`, `go.mod:24`), `github.com/gofrs/flock v0.13.2`,
  `golang.org/x/sys v0.50.0`.
- Checked here: `cd server && GOOS=windows CGO_ENABLED=0 go build -trimpath -ldflags "-X
  main.version=2.7.1" -o prdash.exe ./cmd/prdash` succeeds and produces a 22 MB binary, and
  `GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go vet ./cmd/prdash` is clean.
- `syscall.SIGTERM` compiles on Windows (`main.go:34`), so no build tag is needed for it.

Race detector note: `go test -race` needs cgo, so on Windows it needs gcc. GitHub's
`windows-latest` image ships MinGW gcc. The shipped binary is still built with `CGO_ENABLED=0`.

### 3.2 `scripts/start.cmd` has LF line endings and there is no `.gitattributes` (confirmed)

- `grep -c $'\r' scripts/start.cmd` prints 0. There is no `.gitattributes` in the repo root.
- cmd.exe is known to misread LF-only batch files in two ways: a `goto` or `call` to a label can
  fail when the label sits across a 512-byte boundary, and multi-line `( )` blocks can misbehave.
  `start.cmd` uses `goto run` (`start.cmd:50`) and `:run` (`start.cmd:69`) and several `if ( ... )` blocks.
  A fresh clone on Windows with `core.autocrlf=true` converts to CRLF and works; a clone with
  `core.autocrlf=false` or a downloaded zip of the repo does not get CRLF.
- Fix: step 1 adds `.gitattributes` so the working tree has CRLF for `*.cmd` on every platform.

### 3.3 `findstr` VERSION check (corrected: it was a bug on LF files)

- `start.cmd:6` used `findstr /v /r /x /c:"[0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*" VERSION`. `findstr /x` needs a CR before
  the LF to anchor the end of a line, so on the LF-only `VERSION` (`eol=lf`) every line counted as non-matching and the
  `windows-smoke` job failed with "VERSION must look like 1.2.3". An earlier version of this note said CRLF and LF both work;
  that was wrong. `set /p VER=<VERSION` can also keep stray characters from an LF-only file.
- Fix: one PowerShell call reads `VERSION` raw, strips trailing CR/LF, requires exactly one line `^[0-9]+\.[0-9]+\.[0-9]+$`
  and prints it; `start.cmd` captures it with `for /f` (empty file: "VERSION is empty"). It works with LF, CRLF and no final
  newline. `VERSION text eol=lf` stays in `.gitattributes` because the shell scripts rely on it.

### 3.4 Source hash differs from `start.sh` (confirmed)

- `start.sh:45-49` excludes `node_modules`, `.next`, `web/out/*`, `server/web/*`,
  `web/public/icons/*`, `manifest.webmanifest`, `next-env.d.ts` and any `*.tsbuildinfo`.
- The PowerShell hash in `start.cmd:40` excludes `node_modules`, `.next`, `web/out/`,
  `web/next-env.d.ts`, `web/tsconfig.tsbuildinfo` and `server/web/`. It does not exclude
  `web/public/icons/` or `web/public/manifest.webmanifest`. `pnpm -C web build` writes both
  (see [installable-app.md](../features/installable-app.md)), and they are git-ignored
  (`.gitignore`: `web/public/icons/`, `web/public/manifest.webmanifest`).
- Effect: the hash is computed before the build, so the first run stores a hash without those
  files, and the second run sees them and rebuilds once more. If the icon generator is not
  byte-stable, every run rebuilds. Either way "sources unchanged, skipping build" is not reliable.
- It also lists every file under `node_modules` before filtering, which is slow on Windows. The fix
  in step 4 prunes `node_modules` and `.next` before hashing.

### 3.5 `run.go:86` misses the Windows "port busy" error (confirmed)

- `run.go:86` is `errors.Is(err, syscall.EADDRINUSE)`. On Windows, `syscall.EADDRINUSE` is an
  invented Go constant, not the Winsock code, and `net.Listen` returns `WSAEADDRINUSE` (10048).
  So the friendly message "port %d is busy" is never shown; the user sees
  `listen on 127.0.0.1:4317: listen tcp4 ...: bind: Only one usage of each socket address ...`.
- Not confirmed by running on Windows. Step 3 adds a test that runs on Windows and fails today.

### 3.6 `acl_windows.go` and a fresh `~/.prdashboards` (corrected: usually fine, can fail elsewhere)

- `acl.go:17-25` (`strangers`) lists every SID with a non-empty mask that is not the current user,
  SYSTEM or Administrators. It does not look at the inherited flag, and `os.MkdirAll(dir, 0o700)`
  in `datadir.go:33` sets no ACL on Windows, so the new directory inherits from its parent.
- Under a normal profile (`C:\Users\<name>`) the parent grants only the user, SYSTEM and
  Administrators, so a fresh directory passes. The first survey assumed it would be rejected; that
  is wrong for the default case.
- It is rejected when the data dir inherits from a parent that has extra principals: a data dir on
  another drive (`D:\` grants `Authenticated Users` and `Users`), a redirected or OneDrive-managed
  home, or a profile with `CREATOR OWNER` (`S-1-3-0`) inheritance. `--data-dir D:\prdash` is the
  likely way to hit it.
- Also note `checkPathACL` runs for `data.db` and the other private files
  (`datadir.go:59-64`), and those inherit from the data dir, so one bad ancestor fails everything.
- `acl_windows_test.go` exists and is correct in shape, but never runs: `ci.yml` has only
  `ubuntu-latest` jobs. Step 2 makes it run. Step 5 decides the fix from what it shows.

### 3.7 `flock` and `os.Rename` over an open file (corrected)

- `flock` is used once, on `prdash.lock` (`run.go:71`). That file is never renamed, and gofrs/flock
  uses `LockFileEx` on Windows, so the lock itself is fine.
- The rename risk is real but separate: `auth/atomic.go:21` and `secrets/file.go:258` rename a temp
  file over `launch.token`, `session.key`, `secrets.enc` and the vault. On Windows `os.Rename`
  fails with `ERROR_ACCESS_DENIED` or `ERROR_SHARING_VIOLATION` when another handle (a second
  `prdash` reading `launch.token` in `openRunning`, `run.go:241`; an antivirus scan; the search
  indexer) has the target open without delete sharing. It is transient.
- Fix in step 6: a short retry loop around the rename on Windows only. Do this only if step 2 or
  the manual run shows the failure, or if we decide to be defensive (recommended: do it, it is
  small).

### 3.8 SIGTERM (corrected)

- `main.go:34` registers `os.Interrupt` and `syscall.SIGTERM`. Nothing sends SIGTERM to a Windows
  process, so `taskkill` without `/f` and `Stop-Process` do not trigger a graceful stop.
- The first survey said it is never delivered. That is too strong: the Go runtime maps the console
  events `CTRL_CLOSE_EVENT`, `CTRL_LOGOFF_EVENT` and `CTRL_SHUTDOWN_EVENT` to SIGTERM, and
  `CTRL_C_EVENT` and `CTRL_BREAK_EVENT` to `os.Interrupt`. So Ctrl+C and closing the console
  window both start the shutdown path in `run.go:222-230`.
- The catch: Windows gives a process about 5 seconds after `CTRL_CLOSE_EVENT` before it kills it,
  and the shutdown budget is 10 seconds (`run.go:226`). The SQLite WAL is checkpointed in
  `Store.Close`. A hard kill is safe for SQLite (WAL recovers) but the clean path is better. Step 7
  shortens the Windows budget to 4 seconds. Not confirmed by running; the checklist covers it.

### 3.9 No Windows CI, no release workflow (confirmed)

- `.github/workflows/ci.yml` has jobs `go`, `web`, `e2e`, `contract` and `docs`, all
  `ubuntu-latest`, triggered only by `pull_request`. There is no `push`, `tag` or `release`
  trigger and no other workflow file. `acl_windows.go`, `acl_windows_test.go` and `start.cmd` are
  untested in CI.

### 3.10 SQLite path with backslashes (open, probably fine)

- `store.go:68` builds `url.URL{Scheme: "file", Opaque: escapePath(path), RawQuery: ...}` and
  `escapePath` (`store.go:80-83`) is `url.URL{Path: p}.EscapedPath()`. For `C:\Users\Ann Lee\.prdashboards\data.db` this gives
  `C:%5CUsers%5CAnn%20Lee%5C.prdashboards%5Cdata.db`, so the URI is
  `file:C:%5CUsers%5C...`. SQLite decodes `%HH` in URI filenames and accepts `file:C:...` on
  Windows, so it should open. Not run on Windows.
- The existing store tests use `t.TempDir()`, which on Windows gives such a path, so step 2
  exercises this without new tests. Add one explicit test with a space and a non-ASCII character in
  the path (step 2).

### 3.11 Secrets backends on Windows (new)

- `keychain.go` uses go-keyring, which on Windows uses Credential Manager. Credential blobs are
  limited to 2560 bytes; `maxKeychainValue` is 2048 (`keychain.go:15`) and only the 32-byte vault
  key is stored, so it fits.
- When the keychain fails, `secrets.Open` falls back to the encrypted file and asks for a
  passphrase through `TerminalPrompter` (`open.go:38`), which uses `term.ReadPassword` on the
  console. That works in `cmd.exe` and PowerShell. It fails with `ErrNoTerminal` when stdin is not
  a console, which matters for the CI smoke test (step 8).

### 3.12 No `-H windowsgui` (confirmed, and intended)

- Nothing sets the subsystem, so the binary is a console program. Keep it. Double-click opens a
  console window, which shows the launch URL, the log and the passphrase prompt, and closing the
  window stops the app (see 3.8). A GUI build would lose the passphrase prompt.

### 3.13 Things the first survey did not mention

- `cmd/prdash` has no `--version` flag (`main.go:62-80`), so a release smoke test cannot ask the
  binary for its version. Step 7 adds one. The version is also logged at start (`run.go:216`).
- `openBrowser` already handles Windows (`browser.go:15`, `rundll32 url.dll,FileProtocolHandler`).
- `server/web` is embedded (`//go:embed all:web`) and only `.gitkeep` is tracked, so every release
  build must run the web export and copy `web/out` into `server/web` first, as `start.sh` does.
- The e2e suite runs only on Ubuntu and stays there. Do not add Playwright to Windows.
- Some Go tests may assume POSIX behaviour (mode bits, `chmod`, `/tmp` paths, signals). Step 2
  will show which. Fix each in its own commit with a Windows skip only when the behaviour has no
  Windows meaning, never to hide a bug.

## 4. Phases and order

| Phase | Steps | Outcome | Needed for the .exe? |
| --- | --- | --- | --- |
| 1. Make Windows a tested target | 1 to 8 | Windows CI green, `start.cmd` reliable, known bugs fixed | Yes |
| 2. Publish | 9, 10 | Tagged release with zip and checksums, README section | Yes |
| 3. Trust | 11 | Signed binary, or an accepted unsigned state | No, optional |

One small PR per step. Steps 3, 4, 5, 6 and 7 are independent once step 2 is merged and can go in
any order. Step 8 needs 1 and 2. Step 9 needs 2, 7 and 8. Every PR bumps `VERSION` and adds a dated
`CHANGELOG.md` entry (CLAUDE.md, Versioning); the plan assumes the next free patch number and the
engineer uses the next free one at the time.

Every PR body follows CLAUDE.md: ticket line, `# Overview`, `# Change`, and a `Note:` line. Commit
messages are Conventional Commits.

## 5. Step 1: line endings

Branch: `chore/PRD-XX-add-gitattributes-for-windows`
Commit: `chore: pin line endings for batch, shell and version files`

Create `.gitattributes` at the repo root:

```gitattributes
* text=auto
*.cmd text eol=crlf
*.bat text eol=crlf
*.sh text eol=lf
*.command text eol=lf
VERSION text eol=lf
.nvmrc text eol=lf
*.go text eol=lf
*.png binary
*.ico binary
```

Why each line: `*.cmd` must be CRLF for cmd.exe (3.2). `*.sh` and `*.command` must stay LF or bash
fails with `\r: command not found`. `VERSION` and `.nvmrc` are read by both shells and by the
linker flags, so they stay LF. `*.go` stays LF so `gofmt` and `golangci-lint` do not complain on
Windows checkouts.

Commands, from the repo root:

```sh
git add .gitattributes
git add --renormalize .
git status --short
```

Expected output: `A  .gitattributes` and `M  scripts/start.cmd` (the only file that changes, now
CRLF). If other files show, stop and look: they had mixed endings.

```sh
git ls-files --eol scripts/start.cmd scripts/start.sh VERSION
```

Expected:

```text
i/crlf  w/crlf  attr/text eol=crlf 	scripts/start.cmd
i/lf    w/lf    attr/text eol=lf   	scripts/start.sh
i/lf    w/lf    attr/text eol=lf   	VERSION
```

Test to add: in `scripts/start.test.mjs` add

```js
test('start.cmd is committed with CRLF line endings', () => {
  const bytes = readFileSync(join(here, 'start.cmd'));
  const text = bytes.toString('latin1');
  assert.ok(text.includes('\r\n'));
  assert.equal(text.replace(/\r\n/g, '').includes('\n'), false, 'a bare LF is left in start.cmd');
});
```

The existing test at `start.test.mjs:42-47` matches single-line strings and still passes with
CRLF. Run `node --test "scripts/*.test.mjs"`; expect all pass.

Acceptance: `git ls-files --eol` shows `i/crlf` for `start.cmd`; docs and version checks pass.
Rollback: revert the PR. `start.cmd` returns to LF, which is the state today.

Also update [app-shell.md](../features/app-shell.md) (the line that describes the start scripts)
with one sentence: "`.gitattributes` keeps `start.cmd` CRLF and the shell scripts LF."
VERSION bump: `2.7.2`. CHANGELOG: `### Fixed`.

## 6. Step 2: Windows job in CI

Branch: `ci/PRD-XX-add-windows-go-tests`
Commit: `ci: run the Go tests on windows-latest`

Edit `.github/workflows/ci.yml`. Add this job after `go`:

```yaml
  go-windows:
    runs-on: windows-latest
    timeout-minutes: 20
    defaults:
      run:
        working-directory: server
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: ${{ env.GO_VERSION }}
          cache-dependency-path: server/go.sum
      - run: go vet ./...
      - run: go test -race ./...
      - name: Cross-build the release shape
        shell: bash
        env:
          CGO_ENABLED: '0'
        run: go build -trimpath -ldflags "-X main.version=ci" -o "$RUNNER_TEMP/prdash.exe" ./cmd/prdash
```

`go test -race` works here because the image has MinGW gcc. The cross-build line uses
`CGO_ENABLED=0` so a cgo dependency creeping in fails CI.

First push: set `continue-on-error: true` on the job only while triaging, so the PR can merge, and
remove it in the last commit of the same PR once green. Do not merge with it on.

There is no way to run these locally from Linux, so read the Actions log. For each failing test,
decide:

1. Real Windows bug: fix in this PR if under 20 lines, otherwise open a ticket and make a
   step of this plan.
2. Test assumes POSIX (mode bits, signals, `/tmp`): make the test portable, or skip with
   `if runtime.GOOS == "windows" { t.Skip("<reason>") }` only when the behaviour has no Windows
   meaning.

Add a test for 3.10 in `server/internal/store/store_test.go`:

```go
func TestOpenPathWithSpaceAndNonASCII(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Ann Lee", "données")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	s, err := Open(filepath.Join(dir, "data.db"), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}
```

Use the real `Open` signature from `store.go`; adjust the call if it differs.

Expected CI result: job `go-windows` green, and the log shows `ok  github.com/ATP-MiNTo/PRDashboards/server/cmd/prdash`
with `TestCheckPathACLAcceptsAPrivateDirAndRefusesAnOpenOne` run (check with `go test -v -run
TestCheckPathACL ./cmd/prdash` in a temporary extra step, then remove it).

Acceptance: `go-windows` is green and required in branch protection (ask the repo admin to add it).
The ACL test ran. Record in the PR description which tests were skipped and why.
Rollback: delete the job.
VERSION `2.7.3`, CHANGELOG `### Changed`: "CI runs the Go tests on Windows."

## 7. Step 3: port-busy error on Windows

Branch: `fix/PRD-XX-detect-busy-port-on-windows`
Commit: `fix: show the busy-port message on Windows`

Add `server/cmd/prdash/addrinuse_windows.go`:

```go
//go:build windows

package main

import (
	"errors"
	"syscall"

	"golang.org/x/sys/windows"
)

// isAddrInUse reports whether err means the port is taken. Winsock returns WSAEADDRINUSE, which
// syscall.EADDRINUSE does not match on Windows.
func isAddrInUse(err error) bool {
	return errors.Is(err, syscall.EADDRINUSE) || errors.Is(err, windows.WSAEADDRINUSE)
}
```

Add `server/cmd/prdash/addrinuse_other.go`:

```go
//go:build !windows

package main

import (
	"errors"
	"syscall"
)

func isAddrInUse(err error) bool { return errors.Is(err, syscall.EADDRINUSE) }
```

In `run.go`, replace line 86 `if errors.Is(err, syscall.EADDRINUSE) {` with `if isAddrInUse(err) {`.
Then remove the `syscall` import from `run.go` if nothing else uses it (`go build` tells you).
`golang.org/x/sys` is already a direct dependency, so `go.mod` does not change.

Test, in `server/cmd/prdash/main_test.go` (runs on every OS):

```go
func TestRunReportsABusyPort(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	_, err = net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err == nil || !isAddrInUse(err) {
		t.Fatalf("isAddrInUse(%v) = false, want true", err)
	}
}
```

Run: `cd server && go test -race -run TestRunReportsABusyPort ./cmd/prdash`. Expected: `ok`.
On Windows CI, before the fix the test does not compile (no `isAddrInUse`), so check that the test
file fails on `main` by temporarily using `errors.Is(err, syscall.EADDRINUSE)` in it: it fails on
`windows-latest` and passes on Ubuntu.

Acceptance: on Windows, `prdash.exe` started twice with different data dirs and the same port
prints `port 4317 is busy; stop the program using it or pass --port`.
Docs: [security.md](../features/security.md) or [app-shell.md](../features/app-shell.md), whichever
documents the start-up errors, gets one sentence.
Rollback: revert; behaviour returns to the long Winsock message.
VERSION `2.7.4`, CHANGELOG `### Fixed`.

## 8. Step 4: make the `start.cmd` hash match `start.sh`

Branch: `fix/PRD-XX-align-start-cmd-source-hash`
Commit: `fix: exclude generated web files from the start.cmd source hash`

In `scripts/start.cmd`, in the PowerShell one-liner on the `for /f` line (`start.cmd:40`), change
the path filter and prune the big directories before listing. Replace the first part

```text
$f=@('web','server','api') | ForEach-Object { Get-ChildItem $_ -Recurse -File } | Where-Object { $p=$_.FullName.Substring($n).Replace('\','/'); $p -notmatch '(^|/)(node_modules|\.next)/' -and $p -notmatch '^web/(out/|next-env\.d\.ts$|tsconfig\.tsbuildinfo$)' -and $p -notmatch '^server/web/' }
```

with

```text
$f=@('web','server','api') | ForEach-Object { Get-ChildItem $_ -Recurse -File -Force } | Where-Object { $p=$_.FullName.Substring($n).Replace('\','/'); $p -notmatch '(^|/)(node_modules|\.next)/' -and $p -notmatch '^web/(out/|public/icons/)' -and $p -notmatch '^server/web/' -and $p -notmatch '(^|/)(next-env\.d\.ts|manifest\.webmanifest)$' -and $p -notmatch '\.tsbuildinfo$' }
```

This mirrors `start.sh:45-49`: same exclusions, the same set. Keep the file CRLF (step 1 does it
for you; edit with an editor that preserves CRLF, or run `git add --renormalize` after).
`-Force` is added because `start.sh` uses `find`, which lists dotfiles, so both scripts then hash
hidden files.

Speed: `Get-ChildItem -Recurse` still walks `node_modules`. If the step takes more than 10
seconds on a warm cache, replace the walk with `git ls-files -- web server api` (the repo is a git
checkout in every supported flow) and keep the same exclusions. Measure on Windows with
`Measure-Command { .\scripts\start.cmd --no-browser }` the second time it runs, and record it in the PR.

Test: extend `scripts/start.test.mjs`:

```js
test('start.cmd hash excludes the same generated files as start.sh', () => {
  const cmd = readFileSync(join(here, 'start.cmd'), 'utf8');
  for (const part of ['public/icons/', 'manifest\\.webmanifest', 'tsbuildinfo', 'next-env']) {
    assert.ok(cmd.includes(part), `start.cmd hash does not mention ${part}`);
  }
});
```

Acceptance (Windows, manual, section 16, item 10): run `scripts\start.cmd --no-browser`, stop it with
Ctrl+C, run it again: the second run prints `==> sources unchanged, skipping build` with no
rebuild in between. Before the fix it builds twice.
Docs: [app-shell.md](../features/app-shell.md) states the hash exclusions are identical in both scripts.
Rollback: revert; worst case is a repeat build.
VERSION `2.7.5`, CHANGELOG `### Fixed`.

## 9. Step 5: ACL check on non-profile data dirs

Branch: `fix/PRD-XX-accept-inherited-acl-entries`
Commit: `fix: explain or accept inherited ACL entries on the data dir`

Do this step after step 2 shows what `windows-latest` does. Decide with this table:

| Observed in CI and by hand | Action |
| --- | --- |
| Default `~\.prdashboards` passes, `D:\prdash` fails | Keep the check strict. Improve the error (below) and document it. |
| Default fails because of `CREATOR OWNER` or another harmless SID | Add that SID to the allowed list in `acl_windows.go`. |
| Default fails because of `Users` or `Authenticated Users` | Do not allow them. Replace the check with "set a private DACL ourselves" (below). |

Option A, error text only. In `acl.go`, `aclError` already prints the `icacls` command. Add the
SIDs in readable form with `windows.LookupAccount` in `acl_windows.go` before calling `aclError`,
so the message names `BUILTIN\Users` rather than `S-1-5-32-545`. Keep `strangers` pure and tested
in `acl_test.go`.

Option B, set the DACL on creation. After `os.MkdirAll` in `prepareDataDir` (`datadir.go:33`),
on Windows only when the directory was created by this run, call a new
`protectDir(dir string) error` in `acl_windows.go` that builds a DACL with the user, SYSTEM and
Administrators and no inheritance, using `windows.SetNamedSecurityInfo` with
`DACL_SECURITY_INFORMATION | PROTECTED_DACL_SECURITY_INFORMATION`. This mirrors what
`aclError` tells users to run by hand. Add the no-op `protectDir` to `acl_other.go`. Do not touch
an existing directory: a user who made it deliberately keeps their choice, and the check still
refuses an open one.

Prefer A unless the table points to B. B is more code in a security-sensitive path and needs the
security doc rewritten.

Tests: table cases in `acl_test.go` for any SID added; on Windows an extra case in
`acl_windows_test.go` that creates a dir under `t.TempDir()`, strips inheritance with `icacls`,
grants only the three principals, and expects `checkPathACL` to pass (already there), plus a case
that grants `Users:(OI)(CI)R` and expects the readable-name error.

Acceptance: `prdash.exe --data-dir D:\prdash` either starts or prints an error that names the
accounts and the exact `icacls` fix, and the fix command from the message makes it start.
Docs: [security.md](../features/security.md) (the Windows ACL paragraph, around line 146).
Rollback: revert. Users on a shared drive run the `icacls` command from the error.
VERSION `2.7.6`, CHANGELOG `### Fixed`.

## 10. Step 6: retry the atomic rename on Windows

Branch: `fix/PRD-XX-retry-atomic-rename-on-windows`
Commit: `fix: retry the atomic file rename when Windows holds the target open`

Keep the helper in `auth` to avoid a new package. In `server/internal/auth/atomic.go` replace `err = os.Rename(name, path)` with `err = RenameFile(name, path)`
and add:

```go
//go:build windows

// rename_windows.go
func RenameFile(from, to string) error {
	var err error
	for i := 0; i < 5; i++ {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			return err
		}
		time.Sleep(time.Duration(i+1) * 20 * time.Millisecond)
	}
	return err
}
```

```go
//go:build !windows

// rename_other.go
func RenameFile(from, to string) error { return os.Rename(from, to) }
```

`secrets/file.go:258` needs the same helper. `secrets/file.go` already imports `auth`, so it calls
`auth.RenameFile`. Each new file needs `package auth`, the imports `errors`, `os`, `time` and
`golang.org/x/sys/windows` (Windows file only), and the build tag as its first line.

Test (Windows only, `rename_windows_test.go`): open the target with `os.Open`, start a goroutine
that closes it after 50 ms, call `WriteFileAtomic`, expect nil. Without the retry the call returns
an access error. Skip this step if step 2 and the manual run never show the failure and the team
prefers fewer lines; record that decision in the PR that closes the plan.

Acceptance: the Windows test passes; Linux and macOS tests unchanged.
Docs: [storage.md](../features/storage.md), one sentence under the atomic write rule.
Rollback: revert.
VERSION `2.7.7`, CHANGELOG `### Fixed`.

## 11. Step 7: `--version` flag and a shorter Windows shutdown

Branch: `feat/PRD-XX-add-version-flag-and-quick-windows-shutdown`
Commit: `feat: add --version and shut down within 4 seconds on Windows`

In `main.go`, `options` gets `showVersion bool`; in `parseFlags` after `noBrowser`:

```go
	fs.BoolVar(&o.showVersion, "version", false, "print the version and exit")
```

and in `main()` right after `parseFlags` succeeds:

```go
	if opts.showVersion {
		fmt.Println(version)
		return
	}
```

Shutdown budget: in `run.go` replace the `10*time.Second` at line 226 with `shutdownTimeout()`,
defined as

```go
// shutdownTimeout is how long Shutdown may take. Windows kills a console process about 5 seconds
// after the console window is closed, so stay under that there.
func shutdownTimeout() time.Duration {
	if runtime.GOOS == "windows" {
		return 4 * time.Second
	}
	return 10 * time.Second
}
```

(import `runtime`). Existing `run` tests that depend on 10 seconds must still pass; check with
`go test -race ./cmd/prdash`.

Tests: `TestParseFlagsVersion` in `main_test.go` (flag sets `showVersion`);
`TestShutdownTimeout` is not worth a test. Build and run:

```sh
cd server && go build -ldflags "-X main.version=9.9.9" -o /tmp/prdash ./cmd/prdash && /tmp/prdash --version
```

Expected output: `9.9.9`. Without the ldflag: `dev`.

Acceptance: `prdash.exe --version` prints the version on Windows; closing the console window
leaves no `data.db-wal` residue after the next start (checklist item 9).
Docs: [app-shell.md](../features/app-shell.md) flags list.
Rollback: revert.
VERSION `2.8.0` (a new flag is a feature), CHANGELOG `### Added`.

## 12. Step 8: `start.cmd` smoke test in CI

Branch: `ci/PRD-XX-smoke-test-start-cmd-on-windows`
Commit: `ci: smoke test start.cmd on windows-latest`

Add `scripts/windows-smoke.ps1`:

```powershell
# Starts scripts\start.cmd with --no-browser, waits for the launch URL, checks that a second start
# finds the first, then stops the process tree.
$ErrorActionPreference = 'Stop'
$data = Join-Path $env:RUNNER_TEMP 'prdash-smoke'
$out = Join-Path $env:RUNNER_TEMP 'smoke.out.txt'
$err = Join-Path $env:RUNNER_TEMP 'smoke.err.txt'
$p = Start-Process -FilePath 'cmd.exe' `
  -ArgumentList '/c', "scripts\start.cmd --no-browser --data-dir `"$data`"" `
  -RedirectStandardOutput $out -RedirectStandardError $err -PassThru -NoNewWindow
$url = $null
for ($i = 0; $i -lt 300 -and -not $url; $i++) {
  Start-Sleep -Seconds 1
  if (Test-Path $err) {
    $m = Select-String -Path $err -Pattern 'Open (http://127\.0\.0\.1:\d+/auth/launch#t=\S+)' | Select-Object -First 1
    if ($m) { $url = $m.Matches[0].Groups[1].Value }
  }
  if ($p.HasExited) { break }
}
if (-not $url) {
  Get-Content $out, $err -ErrorAction SilentlyContinue
  throw 'prdash did not print its launch URL'
}
Write-Host "launch URL found"
$root = ($url -split '/auth/launch')[0] + '/'
$r = Invoke-WebRequest -Uri $root -UseBasicParsing -MaximumRedirection 0 -SkipHttpErrorCheck
Write-Host "GET / -> $($r.StatusCode)"
if ($r.StatusCode -ge 500) { throw 'server error on /' }
& cmd.exe /c "bin\prdash.exe --no-browser --data-dir `"$data`"" 2>&1 | Tee-Object -Variable second
if ($LASTEXITCODE -ne 0) { throw 'second start did not find the running instance' }
if (-not ($second -match 'Open http://127\.0\.0\.1:\d+/auth/launch')) { throw 'second start did not print the URL' }
taskkill /PID $p.Id /T /F | Out-Null
```

Notes for the engineer: `-SkipHttpErrorCheck` needs PowerShell 7; the runner's `pwsh` is 7, so
run the script with `shell: pwsh`. The `GET /` status is not asserted beyond "not 5xx" because the
middleware may answer 401 or 403 to a bare request; look at the first CI log and tighten to the
real value in the same PR.

Add the job to `ci.yml`:

```yaml
  windows-smoke:
    runs-on: windows-latest
    timeout-minutes: 20
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: ${{ env.GO_VERSION }}
          cache-dependency-path: server/go.sum
      - uses: pnpm/action-setup@v4
        with:
          version: 10.28.0
      - uses: actions/setup-node@v4
        with:
          node-version-file: .nvmrc
          cache: pnpm
      - name: Start prdash through start.cmd
        shell: pwsh
        run: ./scripts/windows-smoke.ps1
```

Open risk (3.11): on a runner Credential Manager may not accept writes. If the log shows
`keychain unavailable, using the encrypted file` followed by `no keychain is available and stdin is
not a terminal`, the process exits. Then either (a) set the test to expect that exact message and
assert exit code 1, which still proves start.cmd, the build, the embedded UI and the data dir
checks, or (b) add a hidden env var read only in a test build. Choose (a); do not add
environment-dependent production paths.

Test of the script itself: none beyond CI. `scripts/start.test.mjs` gets
`assert.ok(existsSync(join(here, 'windows-smoke.ps1')))` only if a test already lists scripts.

Acceptance: `windows-smoke` green on the PR, with the log showing `==> go build` and the launch
URL. Also run it twice in a row (push an empty commit) to prove the second run is fast only if the
cache persists; that is not asserted.
Docs: [app-shell.md](../features/app-shell.md) test list.
Rollback: delete the job and the script.
VERSION `2.8.1`, CHANGELOG `### Changed`.

## 13. Step 9: release workflow

Branch: `ci/PRD-XX-add-windows-release-workflow`
Commit: `ci: build and publish Windows binaries when a version tag is pushed`

Prerequisite: steps 2, 7 and 8 merged. Release procedure that this implements: merge a PR that
bumps `VERSION` to `X.Y.Z`; push the tag `vX.Y.Z` on the merge commit; the workflow does the rest.

Create `.github/workflows/release.yml`:

```yaml
name: Release

on:
  push:
    tags: ['v*']

permissions:
  contents: write

env:
  GO_VERSION: '1.27.4'

jobs:
  windows:
    runs-on: ubuntu-latest
    timeout-minutes: 30
    steps:
      - uses: actions/checkout@v4

      - name: Tag matches VERSION
        run: |
          version=$(tr -d '\r\n' < VERSION)
          if [ "v$version" != "$GITHUB_REF_NAME" ]; then
            echo "Tag $GITHUB_REF_NAME does not match VERSION $version" >&2
            exit 1
          fi
          echo "VERSION=$version" >> "$GITHUB_ENV"

      - uses: actions/setup-go@v5
        with:
          go-version: ${{ env.GO_VERSION }}
          cache-dependency-path: server/go.sum
      - uses: pnpm/action-setup@v4
        with:
          version: 10.28.0
      - uses: actions/setup-node@v4
        with:
          node-version-file: .nvmrc
          cache: pnpm

      - run: pnpm install --frozen-lockfile
      - run: pnpm -C web build
      - name: Embed the web build
        run: |
          find server/web -mindepth 1 -maxdepth 1 ! -name .gitkeep -exec rm -rf {} +
          cp -R web/out/. server/web/

      - name: Test
        working-directory: server
        run: go test ./...

      - name: Build
        env:
          CGO_ENABLED: '0'
          GOOS: windows
        run: |
          mkdir -p dist
          for arch in amd64 arm64; do
            dir="prdash_${VERSION}_windows_${arch}"
            mkdir -p "dist/$dir"
            GOARCH=$arch go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
              -o "dist/$dir/prdash.exe" ./server/cmd/prdash
            cp LICENSE README.md "dist/$dir/"
            (cd dist && zip -qr "$dir.zip" "$dir")
            rm -rf "dist/$dir"
          done
          (cd dist && sha256sum *.zip > SHA256SUMS.txt && cat SHA256SUMS.txt)

      - name: Publish the release
        env:
          GH_TOKEN: ${{ github.token }}
        run: |
          gh release create "$GITHUB_REF_NAME" dist/*.zip dist/SHA256SUMS.txt \
            --title "$GITHUB_REF_NAME" \
            --notes-file <(awk -v v="$VERSION" '$0 ~ "^## \\[" v "\\]" {p=1; next} /^## \[/ {p=0} p' CHANGELOG.md)
```

Notes:

- The build runs `go build ./server/cmd/prdash` from the repo root, which works because of
  `go.work` at the root. If it does not in CI, use `working-directory: server` and
  `./cmd/prdash`, with `../dist` as the output path.
- Drop the `arm64` entry from the loop if no one will test it (open question 5). Keep `-s -w`
  only if stack traces are not needed; it removes symbols and shrinks the file. Remove it if you
  prefer readable crash reports.
- `-trimpath` keeps local paths out of the binary. The version string reaches `main.version`
  through `-X main.version=...`, the same flag `start.cmd` uses.
- The release uses `gh`, which is preinstalled on the runner, so no third-party action is added.
- The `awk` line copies the CHANGELOG section for this version into the release notes. If the
  section is empty the release has empty notes; check once by hand.
- No test runs `-race` here, because the cross-build runs on Ubuntu and `go-windows` in CI already
  ran on the same commit before the PR merged.

Verify before the first real tag (a dry run on a throwaway tag in a fork, or on a branch with
`workflow_dispatch` temporarily added and a `--draft` flag on `gh release create`):

```sh
git tag v2.8.2-rc.1 && git push origin v2.8.2-rc.1
```

That tag fails the "Tag matches VERSION" check on purpose, which proves the guard. A pre-release
version cannot test the full path, because `start.cmd` and `start.sh` accept only plain
`MAJOR.MINOR.PATCH`. So do the full dry run in a fork, with a real version number in `VERSION`.
Delete the test release and tag afterwards: `gh release delete vX.Y.Z --cleanup-tag --yes`.

Expected final output of the "Build" step:

```text
<64 hex>  prdash_2.8.2_windows_amd64.zip
<64 hex>  prdash_2.8.2_windows_arm64.zip
```

Acceptance: pushing `v2.8.2` creates a release with two zips and `SHA256SUMS.txt`; downloading the
amd64 zip on Windows, unpacking it and running `prdash.exe --version` prints `2.8.2`; the checklist
in section 16 passes with that binary.
Docs: [app-shell.md](../features/app-shell.md) gets a "Releases" paragraph; `CHANGELOG.md` and
`VERSION` as always. Add a "Cutting a release" short section to the README (step 10).
Rollback: delete the workflow file. A bad release: `gh release delete vX.Y.Z --cleanup-tag --yes`
and push a fixed patch version. Never move a published tag.
VERSION `2.8.2`, CHANGELOG `### Added`.

## 14. Step 10: user docs

Branch: `docs/PRD-XX-document-windows-download`
Commit: `docs: describe the Windows download and the SmartScreen prompt`

Add to `README.md` a "Windows" section with this text, adjusted to the repo's tone:

```markdown
## Windows

Download `prdash_<version>_windows_amd64.zip` from the Releases page, unpack it and double-click
`prdash.exe`. A console window opens, the dashboard opens in your browser, and closing the window
stops it.

Check the download: `Get-FileHash .\prdash_<version>_windows_amd64.zip -Algorithm SHA256` must
print the value in `SHA256SUMS.txt`.

Windows may show "Windows protected your PC" because the file is not signed. Choose More info,
then Run anyway. If you do not trust the download, build it from source with `scripts\start.cmd`.
```

Also add to `docs/TECH_SPEC.md` the release step in section 14 (versioning), and update the
[architecture.md](../architecture.md) line that links this plan to say "Built" status only if the
plan moves into a feature doc. Acceptance: `node scripts/check-docs.mjs` passes.
Rollback: revert. VERSION `2.8.3`, CHANGELOG `### Added`.

## 15. Step 11: code signing (optional, after the first release)

Options:

| Option | Cost | Setup | Result | Fit |
| --- | --- | --- | --- | --- |
| None | 0 | 0 | SmartScreen warns, reputation builds slowly per file hash | Fine for a handful of known users |
| SignPath Foundation | Free for qualifying open-source projects | Apply, add their GitHub Action, an approval policy | Real publisher name on the certificate | Good if the repo is public and OSI-licensed |
| Azure Trusted Signing (Microsoft's managed service, since renamed Artifact Signing) | Small monthly fee, check current price | Azure subscription, identity validation, a service principal, a GitHub Action | Short-lived certificates, SmartScreen trust tied to the validated publisher | Good for a company with Azure; check current country and entity eligibility before starting |
| Bought OV or EV certificate | Several hundred USD a year, hardware token or HSM | Key must live in an HSM or cloud signer, which is awkward in CI | Signed; an EV certificate no longer bypasses SmartScreen on its own | Last choice |

Decision: ship step 9 unsigned, with the SmartScreen note from step 10 and the checksums. Revisit
signing when one of these happens: more than about five users, a user cannot run the file because
of company policy, or a security review asks for it. Then use SignPath Foundation if the repo is
public and open source, otherwise Azure Trusted Signing. Do not buy a certificate.

If signing is added later it is its own PR: add a `sign` job between "Build" and "Publish" that
signs `prdash.exe` before zipping, and put the secrets in the repository environment `release`
with required reviewers. Never put signing material in the repo. Verify with
`Get-AuthenticodeSignature .\prdash.exe` (Status `Valid`).

SmartScreen note for users: an unsigned download from the internet has the Mark of the Web, so
Windows shows "Windows protected your PC" on the first run. "More info" then "Run anyway" starts it
and is remembered for that file. The warning is about reputation, not about a scan result. Browsers
may also warn on download; the checksum is the user's check.

## 16. Manual Windows verification checklist

Run on a clean Windows 11 account (or a VM) with no Go, Node or pnpm installed, using the release
zip (not a source build). Tick each item in the release PR or ticket.

1. Download the zip and compare `Get-FileHash <zip> -Algorithm SHA256` with `SHA256SUMS.txt`.
   Expected: equal.
2. Unpack to `C:\Users\<you>\Downloads\prdash`. Run `.\prdash.exe --version`. Expected: the
   release version, for example `2.8.2`.
3. Double-click `prdash.exe`. Expected: SmartScreen prompt (unsigned), then a console window, then
   the default browser opens `http://127.0.0.1:4317/auth/launch#t=...` and lands on the dashboard.
4. In the console: expect the log line `listening` with the same version. If no keychain is
   usable, expect the passphrase prompt; type a passphrase twice and continue.
5. Open Credential Manager > Windows Credentials. Expected: an entry for service `prdashboards`
   after connecting a token. Delete it, restart, and expect the app to ask again, not crash.
6. Connect GitHub with a token and Jira with OAuth. Expected: the PR list loads. This needs port
   4317; if it is busy, expect `port 4317 is busy; stop the program using it or pass --port`
   (step 3). Check that by starting a second copy with `--data-dir %TEMP%\other`.
7. Start it a second time with the same data dir. Expected: no second server; the browser opens on
   the running one (`openRunning`, `run.go:241`).
8. Run `icacls "%USERPROFILE%\.prdashboards"`. Expected: only your account, SYSTEM and
   Administrators. Run it with `--data-dir D:\prdash` (or another drive) and expect either a
   start or the error that names the `icacls` fix (step 5).
9. Press Ctrl+C in the console. Expected: `stopped` in the log and the window closes within a
   few seconds. Start again, then close the console window with the X. Start once more. Expected:
   no database error, and `data.db-wal` is small or gone.
10. Run `scripts\start.cmd` from a source checkout made with `core.autocrlf=false`. Expected:
    works, and the second run prints `sources unchanged, skipping build`.
11. Put the data dir under a path with a space and an accented letter
    (`--data-dir "%USERPROFILE%\Données PR"`). Expected: starts and persists data across a restart.
12. Windows on Arm (if the arm64 zip is published): repeat items 2 to 4 with the arm64 zip.
13. Antivirus: with Defender on, run the app for 10 minutes with a token connected. Expected: no
    quarantine, no "access denied" in the log (3.7).

## 17. Risks

| Risk | Likelihood | Impact | Mitigation |
| --- | --- | --- | --- |
| Windows tests fail for reasons nobody planned for | High | CI stays red, step 2 grows | `continue-on-error` while triaging, fix per test, keep Windows skips rare and explained |
| SmartScreen or Defender flags the unsigned exe | Medium | Users cannot or will not run it | Checksums, README note, build-from-source fallback, signing in step 11 |
| Wincred unavailable (service accounts, some CI) | Medium | Passphrase prompt, or `ErrNoTerminal` when not in a console | The encrypted-file fallback exists; smoke test asserts the real behaviour (step 8) |
| ACL check refuses a valid data dir | Medium | App will not start | Step 5 decides; the message already prints the fix |
| `go test -race` needs gcc on the runner | Low | Job fails to build | MinGW is on `windows-latest`; if it changes, run `go test` without `-race` on Windows only |
| Windows kills the process before shutdown ends | Medium | WAL not checkpointed | 4 second budget (step 7); SQLite recovers from the WAL anyway |
| Release workflow publishes a bad build | Low | Users get a broken zip | Tag-equals-VERSION guard, `go test` in the workflow, delete the release and tag fast, fix forward |
| Tag pushed without the bump merged | Low | Wrong binary version | The guard in step 9 fails the run |
| arm64 build is never tested | Medium | A broken file is shipped | Drop arm64 until someone has a device, or label it "untested" in the notes |
| `start.cmd` CRLF change breaks the shell test | Low | CI red | Test in step 1 reads bytes and the regex has no line anchors |

## 18. Open questions

1. Who needs the Windows build, and how many people? This decides whether Phase 2 is worth it
   (section 1).
2. Is the repository public with an OSI license? It decides whether SignPath Foundation is open to
   us (step 11). `LICENSE` exists; its terms were not checked for this plan.
3. Should `windows-latest` be a required check on `main`? Recommended yes after step 2 is stable.
4. Does the smoke test accept the passphrase fallback result, or do we want a real wincred run on
   the runner? Step 8 chooses to accept the exit with `ErrNoTerminal` if wincred is unavailable.
5. Do we ship arm64? It costs one loop iteration and no test device.
6. Should releases also carry Linux and macOS binaries? Out of scope here, but the workflow loop
   is the place to add them.
7. Keep `-s -w` in the release build? It makes the file smaller and removes symbol names from
   crash output.
8. Should the zip also ship a `README.txt` with the SmartScreen text, for users who never open the
   repo page?

## 19. Order checklist

- [x] 1. `.gitattributes` and CRLF for `start.cmd`
- [x] 2. `go-windows` CI job, triage, store path test
- [x] 3. `isAddrInUse` for WSAEADDRINUSE
- [x] 4. `start.cmd` hash parity with `start.sh`
- [x] 5. ACL decision and fix
- [x] 6. Rename retry (optional)
- [x] 7. `--version` and 4 second Windows shutdown
- [x] 8. `windows-smoke` job
- [x] 9. `release.yml`
- [x] 10. README and TECH_SPEC
- [ ] 11. Signing (optional, later)

## 20. Built differently from the plan

Steps 1 to 10 shipped together as 2.11.0 instead of one pull request and one version each. Differences:

- Step 1: git keeps `start.cmd` with LF in the index and CRLF in the working tree (`i/lf w/crlf`), not `i/crlf`,
  because `text eol=crlf` normalizes on add. The test reads the working tree.
- Step 2: `go-windows` has no `continue-on-error` (Windows CI could not be run while writing it); add it only while triaging
  a first red run, and remove it before merge.
- Step 4: the hash walk is the plan's `Get-ChildItem -Recurse -File -Force` with the same exclusions as `start.sh`. It still
  walks `node_modules` before filtering; switch to `git ls-files` if it measures slow on Windows.
- Step 5: Option A only. The check stays strict and the error names the accounts; no SID is allowed and no DACL is set.
  Revisit with the CI log of `acl_windows_test.go`.
- Step 6: the helper is `fsutil.Rename` in a new package, not `auth.RenameFile`, because `auth` imports `secrets`.
- Step 8: the script starts `start.cmd` like HomeBase (`--port 4317 --no-browser`, stdin redirected) and also checks
  `--version`. The keychain-less runner outcome is accepted (option a).
- Step 9: `windows/amd64` only (no untested arm64) and no `-s -w`, so crash reports keep symbols. The release notes come
  from `CHANGELOG.md` and the run fails when the entry is empty.
- Steps 3, 7 and 10 follow the plan.
