# PR Dashboards

A local dashboard for every open pull request assigned to me, opened by me or waiting on my review across GitHub, linked to Jira
tickets, with merge and Jira status sync. Background: [docs/PRD.md](docs/PRD.md),
[docs/TECH_SPEC.md](docs/TECH_SPEC.md) and [docs/architecture.md](docs/architecture.md).

## Repo map

- `api/openapi.yaml` - API contract. Go and TS types are generated from it, never edited by hand.
- `server/` - Go module. `cmd/prdash` (main), `internal/{api,auth,secrets,store,github,jira,homebase,linking,stacks,rules,merge,poller,events,netguard,fake,fsutil}`.
- `web/` - Next.js static export (React, TypeScript, TanStack Query), embedded into the binary.
- `desktop/` - the Tauri 2 desktop shell (`src-tauri/`, Rust, package `prdash-desktop`). It runs `prdash --desktop` as a sidecar and shows the page in a window.
- `e2e/` - Playwright specs for boundary flows only.
- `scripts/` - `start.sh`, `start.command`, `start.cmd` and check scripts.
- `docs/` - PRD, tech spec, architecture and one doc per feature in `docs/features/`.

## Feature docs

- `docs/features/<feature>.md` is the source of truth for each feature, and `docs/architecture.md`
  for cross-cutting rules and the feature index.
- Read the feature docs a task touches before starting, and follow them.
- A change to a feature's behaviour, data, flows, files or tests updates its doc in the same PR.
- A new feature adds a doc from the template in `docs/features/README.md` and updates the index.
- When code and doc disagree, fix the one that is wrong in the same PR.

## Commands

```sh
scripts/start.sh [--port N] [--data-dir DIR] [--no-browser]   # build if needed, run, open the browser
pnpm install                    # once, from the repo root (workspace: web)
pnpm gen                        # regenerate Go and TS code from api/openapi.yaml
go test -race ./server/...      # server tests (go.work at the root; or run `go test -race ./...` in server/)
golangci-lint run               # lint, from server/
pnpm coverage-check             # 90% gate for rules, linking, stacks, merge once they exist
pnpm -C web typecheck           # also: lint, format:check, test, build (build writes the manifest, icons, out/csp.json and out/sw.js)
pnpm docs-check                 # feature docs, links, index
pnpm version-check              # VERSION and CHANGELOG; add `--base origin/main` to compare
pnpm test:scripts               # tests of the check scripts
pnpm e2e                        # build the e2e binary (fake GitHub and Atlassian) and run Playwright
pnpm desktop:sidecar            # build the Go sidecar into desktop/src-tauri/binaries (--target <triple>)
pnpm desktop:dev                # sidecar, then the shell in dev mode
pnpm desktop:build              # sidecar, then the bundles for this system (pnpm tauri build --bundles deb ...)
( cd desktop/src-tauri && cargo fmt --check && cargo clippy --all-targets -- -D warnings && cargo test )   # shell checks (Linux needs WebKitGTK dev packages)
```

`pnpm e2e` builds the web export and `bin/prdash-e2e` (`-tags e2e`), starts it with `--fake` and runs
the Playwright specs in `e2e/` with Chromium from `PW_CHROMIUM_PATH` (else
`/opt/pw-browsers/chromium`; CI installs its own).

## Security

- The browser is a remote client. Every request passes Host, Sec-Fetch-Site, Origin, session,
  CSRF, body size and schema checks. No CORS. Bind `127.0.0.1` only.
- Tokens and client secrets only in the keychain or the encrypted fallback. Never in SQLite, logs
  or API responses, never sent to the browser. The HomeBase hub token (`HOMEBASE_HUB_TOKEN`) lives in memory only.
- `POST /homebase/open` is the only non-browser endpoint: present only with a valid hub token, HMAC-signed, refused when `Origin` or `Sec-Fetch-Site` is present, never logged with a token.
- Every write re-checks state on the server against fresh data (head SHA, mergeable, transitions).
- No generic proxy endpoint. Outbound calls only through `netguard`.
- No `dangerouslySetInnerHTML`. Build links from validated parts.
- Test fakes only behind the `e2e` build tag.
- The desktop shell makes exactly one kind of outbound call, the updater check and download from this repository's GitHub Releases, and installs only signed artifacts. The page has no Tauri IPC: no capabilities, no `withGlobalTauri`, no plugin command for it. The window loads only `http://127.0.0.1:<port>`; other links open in the system browser.

## Calls and storage

- No N+1 calls: three paginated GraphQL searches for PRs (assigned, authored and review requested) per connected GitHub token (at most 10), one JQL per 100 ticket keys, transitions
  only for tickets being moved.
- One refresh at a time. Browser tabs never trigger outside calls on their own.
- One SQLite writer. Multi-row changes in one transaction. No per-row loops against the database.

## Package boundaries

`rules`, `linking`, `stacks` and the merge method resolver are pure: no network, no database, no
clock. Only `github`, `jira`, `auth` and `homebase` make outbound calls (all through `netguard`; `homebase` only to the HomeBase hub on one loopback address). Only `store` touches SQLite. The Rust shell (`desktop/`) is the one place outside these Go packages that makes an outbound call, and only the update check ([docs/features/desktop-app.md](docs/features/desktop-app.md)).

## Testing

- Go table tests for pure packages, 90% line coverage gate. Provider clients against recorded
  fixtures with `httptest`. All Go tests with `-race`. No test calls real GitHub or Jira.
- Vitest + Testing Library for key UI.
- Playwright only for flows that cross into GitHub or Jira (OAuth, SSO blocks, rate limits, merge
  and transition, head moved), against the `e2e` build with fake servers.

## Versioning

Every merged change bumps `VERSION` and adds a dated entry to `CHANGELOG.md`. No "Unreleased"
section. `desktop/src-tauri/tauri.conf.json`, `Cargo.toml` and `Cargo.lock` carry the same version (`pnpm version-check` fails otherwise).

## Commits and pull requests

- Conventional Commits (`feat:`, `fix:`, `docs:`, `test:`, `chore:`, `refactor:`).
- Branch names: `type/PRD-<n>-title-in-kebab-case`.
- PR body: ticket line, then `# Overview`, `# Change`, and a `Note:` line.
