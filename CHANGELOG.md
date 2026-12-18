# Changelog

All notable changes to PR Dashboards are listed here, newest first.

Versioning: [semver](https://semver.org/). The version lives in the `VERSION` file at the repo
root and stayed `0.x` until v1 was complete. Every merged change bumps `VERSION` and adds a dated
entry for that version. There is no "Unreleased" section.

## [2.12.1] - 2026-12-18

### Fixed

- A merge, review or retry that finished while the dashboard was already refreshing could leave its Jira ticket showing the old
  status until the next scheduled refresh. The refresh now looks those tickets up again before it reports done, and does
  nothing extra when no ticket was added late.
- A review is no longer sent twice when GitHub answers a "submit review" request with a temporary 503. Rate limit answers are
  still repeated for it, and searches and merges are still repeated on a 503 as before.

### Changed

- The database gets three indexes (retries of a pull request's tickets, old rule firings, closed pull requests), so the History
  view and the cleanup of old data stay fast with a long history.

## [2.12.0] - 2026-12-17

### Added

- The desktop app with in-app updates. `prdash --desktop` runs the server as the sidecar of a desktop shell: no browser, one
  JSON line on stdout when it is ready (`{"type":"ready","url":...}`), the shell's lines on stdin, a graceful stop when stdin
  closes, and exit code 75 with `{"type":"running"}` when another copy is running. It never asks for a passphrase on stdin,
  so it needs the OS keychain.
- The update state, schedule and API in the app: `GET /api/update`, `POST /api/update/check`, `POST /api/update/install` and
  `PUT /api/update/pause`, and the `update` event on `/events`. A check runs 10 seconds after start and then every 24 hours
  unless paused; a pause lasts until the next version is installed. An install waits while a merge, a transition or a refresh
  is running.
- The desktop shell, in `desktop/`: a Tauri 2 app for Windows (NSIS and MSI), macOS (DMG) and Linux (deb and AppImage) that runs the
  server as its sidecar and shows the dashboard in its own window. The page gets no Tauri IPC. Links to GitHub and Jira open in the
  system browser, and a sign-in may follow the provider's pages in the window. One copy runs at a time, closing the window quits
  the app and the sidecar is always stopped with it. It checks for updates and installs them with signature checks against a public
  key built into the app (under HomeBase it never installs). `homebase.json` gets a `desktop` block so HomeBase 0.14 or later
  starts the installed app.
- Release: the tag workflow creates a draft release with the Windows zip, builds the desktop installers on all three systems,
  uploads the updater archives and signatures when `TAURI_SIGNING_PRIVATE_KEY` is set, writes `latest.json` and publishes. CI
  builds the shell and the three bundles (`rust` and `desktop` jobs). `pnpm desktop:sidecar`, `desktop:dev` and `desktop:build`.
- `pnpm version-check` also fails when the desktop shell's version (`tauri.conf.json`, `Cargo.toml`, `Cargo.lock`) differs from `VERSION`.
- In the desktop app: an "Update available" button in the header, an Updates section in Settings (version, status, last
  check, Check now, pause and resume) and an update dialog with the notes of every version since yours, "Update and restart",
  "Pause auto-update" and "Later". Docs: [docs/features/updates.md](docs/features/updates.md).

### Fixed

- In desktop mode a line from the shell over 1 MiB is discarded with a warning and reading goes on, instead of shutting the app down.

## [2.11.0] - 2026-12-17

### Added

- A Windows release. Pushing the tag `vX.Y.Z` builds `prdash_<version>_windows_amd64.zip` (with `LICENSE` and `README.md`)
  and `SHA256SUMS.txt` and publishes them as a GitHub Release, with the changelog entry as its notes. The workflow fails
  when the tag does not equal `VERSION`. The binary is not signed; the README has a Windows section with the checksum
  check and the SmartScreen prompt. Docs: [docs/features/app-shell.md](docs/features/app-shell.md).
- `prdash --version` prints the version and exits.
- CI runs the Go tests on Windows (`go-windows`) and smoke tests `scripts\start.cmd` there (`windows-smoke`, using
  `scripts/windows-smoke.ps1`).

### Changed

- On Windows, shutdown waits at most 4 seconds instead of 10, because Windows ends a console process about 5 seconds
  after its window is closed. Other systems keep 10 seconds.
- The Windows refusal for a data dir or secret file that other accounts can open now names them, for example
  `BUILTIN\Users`, next to the `icacls` fix. The check itself is unchanged.
- The Go toolchain is 1.27.5, which fixes the `net/http`, `encoding/json` and `mime/multipart` advisories that
  `govulncheck` reported for 1.27.4.

### Fixed

- A busy port on Windows now shows `port N is busy; ...` instead of the raw Winsock error.
- `scripts\start.cmd` is checked out with CRLF line endings on every system (new `.gitattributes`), because cmd.exe can
  misread a batch file with bare LF.
- `scripts\start.cmd` hashes the same files as `scripts/start.sh` (it counted the generated icons, manifest and
  `*.tsbuildinfo`), so a second run no longer rebuilds for nothing.
- `scripts\start.cmd` reads `VERSION` with one PowerShell call instead of `findstr /x` and `set /p`, so it accepts an LF-only
  file (`VERSION` is `eol=lf`) as well as CRLF, and the Windows smoke test no longer stops at "VERSION must look like 1.2.3".
- Writing `launch.token`, the session key and the secrets files retries the rename on Windows when an antivirus scan or
  another process holds the file open for a moment (new `internal/fsutil`).
- The content types of the files the export serves (`.js`, `.css`, `.html`, `.json`, `.png`, `.ico`, `.txt`, `.woff`
  and the ones pinned before) no longer depend on the platform: on Windows Go read the registry and served `/sw.js` as
  `application/javascript`.
- `scripts\start.cmd` no longer needs `Get-FileHash` or `Select-String` and clears `PSModulePath`, so it works when
  started from PowerShell 7.
- The Windows smoke test uses a data dir under the user profile, which prdash accepts, instead of the shared temp dir.

## [2.10.0] - 2026-12-10

### Added

- A sign-in link for HomeBase. When HomeBase starts the app, it can now ask `POST /homebase/open` for a one-time
  launch link and open the browser already signed in, instead of landing on the "Open the app with scripts/start.sh"
  page. The request is signed with `HOMEBASE_HUB_TOKEN` (HMAC-SHA256 over the timestamp and the body, five minutes of
  clock skew), must come from a program rather than a browser, and is limited to a few links per minute. The route
  exists only when the hub variables are set; `homebase.json` names it in its `open` field. The launch link is kept out
  of the output when `HOMEBASE=1`. Docs: [docs/features/auth.md](docs/features/auth.md) and
  [docs/features/security.md](docs/features/security.md).

### Fixed

- The start scripts no longer stop at `pnpm install` when HomeBase starts them without a terminal; pnpm is told not to
  ask before it purges `node_modules`.
- `VERSION` is back in line with the changelog (it still said 2.8.0 after 2.9.0 was merged).

## [2.9.0] - 2026-12-09

### Added

- Notifications through the HomeBase hub. When HomeBase starts the app with `HOMEBASE_HUB_URL` and `HOMEBASE_HUB_TOKEN`
  (plain `http` on loopback), the app tells other apps on the computer when a pull request merges (`pr.merged`), a
  Jira ticket is moved by the merge panel, a retry or a status sync rule (`ticket.moved`), a new pull request appears
  (`pr.new`) and a check turns failing (`ci.failed`). The first snapshot, a reconnect and a partial GitHub read send
  nothing, a merge made here is sent once even though the poller sees it later, and more than 10 messages of a type
  in one refresh become 10 and one "and N more". Sending is queued (256 messages, one worker), never blocks a refresh,
  a merge or a transition, and honours the hub's `Retry-After` once. Without the variables nothing changes.
- A Notifications block in Settings, shown only when the hub is on: a main destination and, per message type, Main,
  Custom (the apps that take that type) or Off, saved at once. The apps come from the server, which keeps the hub's
  list for 30 seconds; the page never calls the hub and never polls.
- `GET` and `PUT /api/notifications` and `GET /api/notifications/receivers`, stored under the settings key
  `notifications.routes`. The hub token stays in memory: it is never stored, logged or sent to the browser.
- The `homebase` package and the `HomeBase` provider of `netguard`, which opens exactly the one loopback address of
  the hub and nothing else. Docs: [docs/features/homebase-notifications.md](docs/features/homebase-notifications.md).
  
## [2.8.0] - 2026-12-07

### Added

- `homebase.json`, so HomeBase can list, update and start the app. It runs the start script with
  `--port 4317 --no-browser` and opens `http://127.0.0.1:4317` directly, because the GitHub and
  Jira callbacks need that port. The README says how to sign the browser in when HomeBase opens
  it without a session. No code changed.

## [2.7.1] - 2026-11-29

### Added

- A plan for shipping prdash as a Windows .exe: [docs/plans/windows-exe-build.md](docs/plans/windows-exe-build.md) lists
  the Windows readiness findings, the steps (one small PR each), the release workflow, the code signing decision and
  a manual verification checklist. Docs only; no code changed.

## [2.7.0] - 2026-11-28

### Added

- A month calendar for the History range. The Range control is one button that shows the range ("30 days" or
  "1 Nov 2026 – 28 Nov 2026") and opens one popover with the ready-made ranges and a calendar. The first click sets
  the first day and the second the last (swapped when reversed), which applies the custom range and closes the
  popover; the span is previewed between the two clicks. Future days and spans over 10 years are disabled, Escape
  closes it and keeps the range, and the grid works with the arrow keys and PageUp and PageDown.
- History can be sorted: Recently merged (the default), Title, Repository and Size of change, with the reverse button.
- Every summary tile, in the list and in History, explains what its number counts on hover and on keyboard focus,
  and the text is also its accessible description.
- Every section of the filter bar has a hint on its name that lists all of its options.

### Changed

- Size is now one pill that cycles All, ≤100, ≤2000, ≤5000 and 5000+ lines changed, with the count of the current
  step. Right-click, Escape or Backspace goes back to All. The old Small, Medium and Large tabs are gone, and a saved
  choice from them reads as All.
- The filter bar is two lines per section (the name, then the controls) with thin dividers: Size, Sort, Show and
  Hidden PRs in the list, and the same bar in History with Size, Sort, Show and Range, below the summary tiles. The
  hints of the Show and Hidden PRs switches moved onto the section names. History has no Hidden PRs section, because a
  merged pull request is never hidden. The top row of History keeps only the import and export buttons.
- The two date fields and the range select of History are gone.

## [2.6.0] - 2026-11-28

### Added

- History is now kept on the server, forever, in two new tables (migration 0011). Every pull request of mine that
  merges is recorded: a merge from the dashboard (with what became of each Jira ticket), a merge the poller sees
  (including merges made on GitHub, with no extra GitHub call), and the new one-time import. Only the server writes
  it, and there is no way to edit an entry.
- New endpoints `GET /api/history`, `POST /api/history/import` and `GET /api/history/import`, and the SSE event
  `history-import`. The import reads merged pull requests month by month (two searches per month, split when a month
  reports the 1000-result cap) and the Jira statuses in one lookup per 100 keys.
- The History view has a date range (Today, 7, 30 and 90 days, This year, Last 12 months, All time or custom dates),
  size tabs, the Show switch, five summary tiles (Total PRs, Requested, Mine, Tickets, Moves failed) that collapse to a bar under the header on scroll, and an Export
  menu with a PRs CSV and a Tickets CSV built in the browser (cells that could run as formulas are quoted).
- An "Import past year" button, with progress ("Importing 4 of 12 months") and a toast when it finishes.

### Changed

- History no longer empties on reload. It no longer lists queued merges, a failed delete-branch step or the message
  of a failed step; the activity log keeps those.

## [2.5.0] - 2026-11-28

### Added

- Notes on pull requests are now kept on the server, in the local database, so every browser sees them. New endpoints
  `GET /api/notes`, `PUT /api/prs/{id}/note` and `PUT /api/notes`. A note write makes no GitHub or Jira call and does
  not refresh the snapshot.
- Notes that were kept in the browser are imported once: on the first load the notes for listed pull requests that the
  server has none for are sent in sequential requests of at most 100 notes, and the browser copy is removed after the server accepted them.
- Size tabs above the list (All, Small under 100 lines, Medium 100 to 400, Large over 400) with a count on each. They
  narrow the list and the stat tiles, and the choice is remembered in the browser.

### Changed

- A note is deleted when its pull request is merged or closed. Before, it stayed in the browser until the next change.
- A note that cannot be saved shows a toast and keeps the dialog open with the text.

## [2.4.6] - 2026-11-28

### Changed

- Rule previews are one request (`POST /api/rules/previews`) for all rules, and both preview endpoints have their own
  rate limit of 120 per minute, so editing rules no longer uses up the budget of Merge and Approve.
- A refresh that changes nothing keeps the snapshot version, writes no snapshot and sends no snapshot event. The sync
  times, the API usage and the refresh count reach the browser on the sync status.
- `GET /api/snapshot` serves the stored gzip when the browser accepts it.
- After a merge or a review the refresh skips GitHub while it is in backoff and asks Jira only for the tickets the merge
  moved. The Sync button still overrides the backoff.
- The authored search leaves out pull requests assigned to you, so GitHub no longer returns the same pull request twice.
- The Jira project list is cached for 10 minutes. Expired transitions and idle rate limit buckets are dropped.
- Merged and closed pull requests, activity and spent rule firings older than 90 days are pruned, and a new index
  serves the merged pull request lookup of the status sync rules.

## [2.4.5] - 2026-11-28

### Security

- `GET /api/session` now requires `Sec-Fetch-Site: same-origin`; a request without the header is refused.
- A session ends 14 days after it was created, however often it is used. The cookie lifetime never passes that limit.
- `GET` and `HEAD` requests that carry a body are refused, and every body read is capped at 64 KiB.
- Only failed launch attempts use the session-creation rate limit, so signing in is never blocked by earlier successes.
- Atlassian sign-in uses PKCE (S256) like GitHub. The PKCE verifier is no longer written to the database; it stays in memory and a migration drops the column.
- Logs redact GitHub tokens, JWTs and 43-character tokens inside messages, strings, error texts and panic values.
- Outbound calls ignore the proxy environment variables.
- On Windows, startup refuses a data dir or secret file that other accounts can access.
- Links from Jira are shown only for `https` hosts ending in `.atlassian.net`, and GitHub links only for github.com.
- `scripts/start.sh` and `start.cmd` refuse a `VERSION` that is not `MAJOR.MINOR.PATCH`.
- Updated `postcss` to 8.5.32.

## [2.4.4] - 2026-11-28

### Fixed

- The list no longer scrolls sideways at 390px: a tooltip that is not shown takes no room, and one that is shown stays inside the screen.
- Text in the light theme reaches 4.5:1 contrast: the ticket badge, the CI chip (now "Passing", "Running", "Fails"), the size of a change,
  the STACK chip and the Merge button (a deeper blue).
- A long title takes two lines below 1024px, and a cut title slides to its end when its link has the focus as well as on hover. The full title is its tooltip.
- Toasts: information and success messages are announced from one live region that is always in the page, and pause while the pointer or
  the focus is on them. An error is announced at once, stays until you close it, and has a Dismiss button.
- The empty list says why: GitHub is not connected (with a Connect GitHub button), a search matches nothing (Clear search), or the switches and
  filters hide everything (Reset filters); with no open pull request it says so.
- A refused token or client secret marks its field as invalid and points it at the error.
- The sidebar no longer folds while the focus is inside it, however the focus got there. It folds 30 seconds after the focus leaves and the pointer is away.
- The Settings title of the sidebar is a heading. The compact summary buttons are named with the word they show first.
- Wording: the draft button is "Mark ready", the Repositories block is "Repositories", the menu item is "Request changes".
- Saving a setting, a token or an account refetches only what it changes, and never resets the sync status.

### Changed

- All the tabs of a browser share one connection to the server's event stream (Web Locks and BroadcastChannel); each tab opens its own where they are missing.
- Typing in the search, or an unchanged snapshot, no longer renders the sidebar, the header buttons or the cards that did not change; hiding a card renders only that card.
  The Stale filter checks the clock once an hour. The Accounts, rules, History and merge dialogs load when first used, which takes about 42 KB (10 KB compressed) off the first load.

## [2.4.3] - 2026-11-27

### Added

- Up to 10 named GitHub tokens. A fine-grained token belongs to one owner, so each owner can have its own. The poller runs the
  three searches for every token and uses, for each repository, the token whose account has the highest role there. Merge,
  Approve, Request changes and Ready use that token. The Accounts dialog lists the tokens (add, rename, check, remove), and the
  token badge in the repository list shows the token's name with a hint.
- Merge and Ready are greyed out, with the reason, in a repository where your account can only read.

### Changed

- The permission error names the token and the repository, and says that a fine-grained token works for one owner only.
- The toasts show at the top right, below the header.
- The Blocked tile only has its number in red.
- The legend has one green entry, Mine, instead of Assigned and Opened by me.

## [2.4.2] - 2026-11-27

### Changed

- Pull requests waiting on your review are now listed, in red. A third GitHub search (`review-requested:@me`, still one paginated
  call per page of results, no per-PR calls) gives them the role "Review requested". Assigned and Opened by me share the same green.
- The Show roller has three modes: All (default), Mine (green) and To review (red). The stat tiles and the count follow the mode.
- The Blocked tile and its compact header button have a pastel red tint.
- "Approvals required to merge" can be 0, and 0 is the default. Repositories that were still at the old default of 1 move to 0;
  values from 2 to 10 are kept.
- In the repository dialog, "Delete branch after merge" and "Merge method" open on the default. Click rolls between the choices only;
  right-click, Shift+click or Shift+Enter switches between the default and a choice.
- The accounts dialog no longer has the "Why" column.

### Added

- "Multi-PR tickets move when" in the Repositories setting of the sidebar (All PRs are merged, or First PR is merged). Status sync
  rules can follow it with the new "Default" choice; existing rules keep their own choice.

## [2.4.1] - 2026-11-27

### Fixed

- The Blocked, Draft and Stale tiles are back in the stats strip (with Showing, Ready to merge, Running CI and Stacks), and
  they filter the list.
- The stats now stay visible: once the strip scrolls away, a compact summary slides into the floating header pill.
- The settings sidebar no longer crops its content when a repository name is long, so the merge method select,
  Select all and the per-repository settings buttons stay visible.
- The sidebar folds 30 seconds after the pointer leaves it, even when a clicked button still has the focus. Keyboard focus
  and open dialogs still keep it open.
- The History view has its warm brown tint again, in light and dark.

### Removed

- The Theme block in the sidebar. The sun and moon button in the header is the only theme control; right-click,
  Shift+click, Shift+Enter or the Menu key on it switches to Auto.

## [2.4.0] - 2026-11-27

### Changed

- The web app now matches the approved design: glass cards for pull requests, floating header pills with search, refresh
  and theme buttons, a 320px settings sidebar, stat tiles, the sort, Show and Hidden PRs toolbar, paging, a footer
  and a floating GitHub button, with Inter and Space Grotesk fonts, the design's colours, cursors, hover and press
  states, and animations. The Merge button glows, and a merge plays the launch animation.
- Merging happens in a dialog that also holds the merge method, branch deletion and the Jira move. Review,
  CI and ticket controls follow the design, with a checks popover and a "My tickets" menu.
- Status sync rules, repository settings and accounts open in dialogs. Rules can be reordered by dragging and have
  templates and a preview. Exclude statuses, Multi-PR tickets and Activity moved into the rules dialog, and Sessions
  into the accounts dialog as "Sign out everywhere".
- The status filter chips are replaced by stat tiles that filter (Showing, Ready to merge, Running CI, Stacks).
  Sorting by PR number is replaced by sorting by size of change.
- Polling can be set in 15 second steps from 30 seconds to 1 hour.

### Added

- Approve and Request change on a pull request, and Ready for review on a draft, with the same checks as Merge.
- An approvals-required setting per repository (1 to 10). A merge is refused with "Needs N approvals, has M".
- Rule triggers "No review yet" and "The pull request is waiting for more approvals".
- Search by title, repository, PR number or Jira key, toasts, notes on pull requests (kept in this browser) and a
  History view of the merges made from this tab.
- Each pull request carries its author, update time and size of change, taken from the same two GitHub searches.
- A per repository choice for deleting the branch and for following the default merge method.

## [2.3.1] - 2026-11-26

### Fixed

- Dropdown and multi-select lists no longer close when the page scrolls right after they open. They now
  follow their button and close only when the button leaves the screen. This fixes lists that vanished
  under a slow browser, which made the merge e2e specs time out.

## [2.3.0] - 2026-11-26

### Added

- Every pull request in the snapshot says why it is listed (`roles`: `assigned`, `authored`, or both). The server
  takes it from which of the two existing GitHub searches returned the PR, with no new GitHub call. A snapshot
  stored by an older version loads with both roles.
- A "Show" switch in the toolbar, before "Hidden PRs": Everything, Assigned to me and Opened by me, each with a
  count and a hint that opens on hover and keyboard focus. The choice is kept in this browser.
- Rows are tinted by role: cyan for assigned, pink for opened by you, split in two when both. Stacks keep their
  purple cue. A legend at the right end of the toolbar names the colours.

## [2.2.0] - 2026-11-26

### Added

- A toolbar under the stat strip, next to the status filters: a Sort select (Recently updated, Title,
  Repository, PR number, Ready to merge first) with a button that reverses the direction, and a
  "Hidden PRs" switch. A stack is one unit when sorting: it sorts by its best member and keeps its order.
- A Hide checkbox on every row. The switch cycles Visible, All (hidden rows dimmed) and Hidden (only the
  hidden ones), shows a count, rolls its label when it changes, and has a hint that opens on hover and on
  keyboard focus. Hidden pull requests and the mode are kept in this browser only.
- Paging at the bottom of the table: "Showing X to Y of N", a page size of 10, 15 or 20, and page
  buttons. A stack is never split across pages.
- A footer with a credit line, and a floating GitHub button that moves into the footer when it scrolls into view.

### Changed

- The sidebar is 24rem wide instead of 28rem and the table cells are tighter, so the table no longer scrolls
  sideways at 1280px or 1440px with the sidebar open.
- The page ends at the footer: the extra space under the table is gone.

## [2.1.0] - 2026-11-26

### Changed

- Settings moved from a panel on the right to a left sidebar. On screens 1024px wide or more it is a column
  that is open by default, remembers whether you folded it, and folds itself after 30 seconds without the
  pointer on it. On narrow screens it is an overlay that closes with Escape or a click on the scrim.
- The Settings button is gone from the top bar. A floating burger button at the top left, which stays on
  screen while you scroll, opens and closes the sidebar. After scrolling it becomes a frosted pill that also
  shows the app name.
- The app name in the top bar is followed by the repo and branch icon.

## [2.0.0] - 2026-11-26

### Added

- v2 starts here. The web app builds with Tailwind CSS 3.4 and daisyUI 4.12 so later v2 screens can use
  daisyUI components. Existing screens look the same: Tailwind's preflight and daisyUI's root styles are off.
- The theme setting also sets `data-theme` on the page (`winter` for light, `night` for dark) next to
  `data-mode`.

## [1.3.0] - 2026-11-25

### Added

- Enabled Merge buttons show a coloured aura (`--merge-aura`); disabled ones show none.
## [1.2.2] - 2026-11-25

### Changed

- The Theme section in Settings is a rotating sun/moon toggle plus an "Auto (light from 07:00 to 19:00)"
  checkbox instead of Light, Dark and Auto buttons. The toggle shows the mode in effect, including in Auto,
  and using it is an explicit choice that turns Auto off.

## [1.2.1] - 2026-11-25

### Changed

- "Exclude statuses" is a searchable multi-select with removable chips instead of one button per
  status, so a site with about 90 statuses stays readable.
- Dropdowns scroll after about 280px, keep the active option in view, and lists of more than 12
  options (statuses, projects) have a search box.

### Fixed

- Near-duplicate statuses such as "Re-open", "re open" and "Reopen" are one status: the Jira status
  list shows each once, and the exclude list, the Status filter, the target check and the choice of
  the Jira transition ignore case, spaces and punctuation. "Reopened" stays a different status.

## [1.2.0] - 2026-11-25

### Added

- The top bar has an Account button that opens the connected accounts in a side panel. It shares its
  shell with the Settings panel, and only one of the two is open at a time. The `/accounts/` page stays.
- Repositories in Settings fold away (closed by default) and have a "Save all" button that saves every
  changed and every new repository in one request. Drafts now survive a refresh of the list. New
  `PUT /api/repos` saves several repositories in one transaction.
- Status sync rules pick the status to move to, the current-status filter and the Jira project from
  dropdowns filled with the real Jira statuses and project keys (new `GET /api/jira/options`, one
  cached Jira call, no GitHub call). The form falls back to what the dashboard knows when Jira gives none.
- "Exclude statuses" in the rules section: tickets in those statuses (default Done) are never moved,
  fired or shown as waiting, and have no merge plan.

### Changed

- The theme control moved from the top bar to its own section in Settings, after Sessions. The
  accounts left the Settings panel.
- The two polling intervals sit on one line. Per-repository buttons read "Add rule" and "Save".
- The explanatory texts under Repositories rules and Status sync rules are gone.
- `PUT /api/repos/{id}` is documented as able to look up unseen tickets in Jira when it rebuilds the
  snapshot.

## [1.1.3] - 2026-11-25

### Fixed

- A fine-grained token no longer makes the list show "GitHub reported errors for part of the list:
  FORBIDDEN Resource not accessible by personal access token". GitHub refuses to show check runs to
  such tokens, which is harmless: the pull requests, their overall CI state and the "N checks" link
  are all still there. Merged pull requests are now also resolved as having left the list with these
  tokens.

## [1.1.2] - 2026-11-25

### Fixed

- Merging a pull request of a GitHub stack no longer says the token needs "contents: write". GitHub
  refuses stacked pull requests on its normal merge endpoint; the merge now goes through GitHub's
  asynchronous merge API and waits for the result (up to 90 seconds). Merging a stacked pull request
  also merges the ones below it.
- A merge that GitHub adds to a merge queue says "Added to the merge queue" and moves no ticket until
  it has merged. A merge GitHub fails shows GitHub's reason, and one still running after the wait says
  to refresh in a moment.

## [1.1.1] - 2026-11-25

### Fixed

- Merging with a fine-grained token that lacks a permission no longer says "An organization blocked
  access". The merge now says which GitHub permission the token needs (for example
  "contents: write"), and organization blocks are told apart as SAML SSO or an organization policy.
  A missing permission on a field the merge does not need, such as team review requests, no longer
  blocks the merge or adds a blocked-organization banner.
- GitHub refusals are logged with their status, message and the permissions GitHub accepts.

## [1.1.0] - 2026-11-25

### Changed

- GitHub sign-in uses a GitHub App instead of an OAuth App, so an organization owner can install it
  on selected repositories only, without approving the full `repo` scope. The dashboard shows the
  pull requests of the repositories the App is installed on. User tokens are refreshed
  automatically before they expire, and "Reconnect GitHub" appears if GitHub refuses a refresh.
  Existing OAuth App sign-ins and personal access tokens keep working. The README explains how to
  create and install the App.

### Added

- The GitHub setup card takes an optional App slug and shows an "Install on repositories" link.
- Connected accounts shows how GitHub is connected: GitHub App, OAuth or access token.

## [1.0.3] - 2026-11-25

### Changed

- The dashboard lists the open pull requests you opened as well as the ones assigned to you. GitHub
  never assigns the author of a pull request, so the list was empty for your own pull requests.
  A refresh runs two searches (assigned and opened by you) at the same time and shows a pull
  request found by both once. Merged pull requests are found the same way.

## [1.0.2] - 2026-11-25

### Fixed

- Jira sign-in failing on macOS with "data passed to Set was too big": the Atlassian token is too
  big for the keychain. Tokens and client secrets now live in an encrypted vault file
  (`~/.prdashboards/vault.enc`) whose key is the only item in the keychain. Items an earlier
  version saved in the keychain are moved into the vault on the first start.

## [1.0.1] - 2026-11-25

### Added

- README with requirements, how to run the app, first-time OAuth setup and a user manual.

### Fixed

- Feature docs for the app shell and auth no longer describe the installable app and the settings
  drawer as not built.

## [1.0.0] - 2026-11-24

### Added

- App skeleton: Go server on `127.0.0.1` with the Next.js static export embedded, single-instance
  lock, graceful shutdown and a placeholder page that shows the signed-in state.
- Security middleware: Host, Origin and `Sec-Fetch-Site` checks, no CORS, rate limits, session and
  CSRF checks, body limits with OpenAPI request validation, security headers with a script-hash
  CSP, panic recovery and a redacting log handler.
- Launch tokens and sessions: one-time launch URL, signed `prd_session` cookie with a sliding
  lifetime and a CSRF token (`POST /api/session`, `GET /api/session`).
- OpenAPI contract with generated Go and TypeScript types (`pnpm gen`).
- Start scripts for Linux, macOS and Windows that rebuild only when sources change.
- Storage and secrets: OS keychain with an encrypted-file fallback (AES-256-GCM, Argon2id,
  passphrase asked on the terminal), SQLite with WAL and numbered migrations for every table of
  the spec, a single-writer strategy, persisted sessions, `POST /api/sessions/revoke-all` and
  `GET/PUT /api/settings`. The session signing key moved into the secrets store.
- GitHub and Jira auth: setup of OAuth client credentials, GitHub OAuth with PKCE or a personal
  access token (scope checks, fine-grained warning, SSO block classifier), Atlassian 3LO with
  rotating refresh tokens under a mutex and a Reconnect state, and a Connected accounts panel. The
  OAuth callback is cookie-less and redirects to a static finish page that completes the flow.
- `netguard` outbound allowlist, `backoff` helper and a minimal GitHub client.
- Startup refuses `session.key`, `secrets.enc` and `data.db` that group or others can access. The
  launch file is JSON with the port, so a second start finds an instance on another port. The HTTP
  server has a 30 s `ReadTimeout`.
- End-to-end tests: fake GitHub and Atlassian servers (e2e build tag, `--fake`) and Playwright
  specs for the sign-in flows, run with `pnpm e2e`.
- CI jobs for Go, web, e2e, contract drift and docs, plus docs and version check scripts.
- Poller and snapshot: a single-flight refresh on the GitHub and Jira intervals (doubled while the
  rate limit is low, with backoff), one paginated GraphQL search with per-check CI, a merged search
  only when PRs left the list, one transaction per refresh, a compressed stored snapshot, partial
  results for blocked organizations, `GET /api/snapshot` (ETag), `POST /api/sync` and the
  `GET /events` stream with `snapshot` and `sync-status` events.
- Command Table at `/`: top bar with theme switch (Light, Dark, Auto) and sync status, organization
  banner with an Authorize link, stat strip and filters, and the columns Repo/PR, Ticket, Last
  commit, Review, CI, Method and Merge (read only). The CI column lists every check with its link.
  The accounts panel moved to `/accounts/`.
- Stacked PRs are detected in one pass and drawn as grouped rows with "Merge after #N".
- Jira batching and ticket linking: keys from branch and title kept when the project exists,
  `key in (...)` in chunks of 100, project keys once per refresh, manual links and hidden keys
  (`PUT /api/prs/{id}/tickets`), a searchable picker of assigned tickets
  (`GET /api/tickets/assigned`), cached transitions (`GET /api/tickets/{key}/transitions`) and a
  per-row "Jira unreachable" state with a retry.
- Fake GitHub search and fake Jira for the e2e build, and a Playwright spec for an SSO-blocked
  organization.
- Merge method: a pure resolver (branch rules in order, repo default, fallback when the repo
  disallows a method), `mergeMethod` on every row, repo settings (`GET /api/repos`,
  `GET/PUT /api/repos/{id}`) and the Method column with a shared keyboard-accessible dropdown.
- Stacked PRs are enforced on the server: a child cannot be merged while its base is open.
- Merge and transition: `POST /api/prs/{id}/merge` with fresh checks, an idempotency key (24 hour
  table), merge, branch delete and up to four parallel Jira transitions in one recorded
  transaction, retries (`GET /api/retries`, `POST` and `DELETE /api/retries/{id}`) and the activity
  log (`GET /api/activity`). The merge panel lists every linked ticket with required fields and
  confirmation.
- Settings drawer with accounts, repositories and their branch rules, delete-branch default,
  polling intervals, theme, status sync rules, Multi-PR tickets, sessions and the activity log.
- Fake GitHub and Jira support for merge flows, and Playwright specs for merge with a transition,
  a failed move that is retried and a head that moved.
- Status sync rules: a pure engine with nine triggers, filters, modes All and Any and a
  fingerprint per firing, evaluated after every refresh and after a rules change. At most one
  transition per ticket, transitions fetched only for tickets that fire, a move recorded with its
  activity, firings and retries in one transaction, "needs input" for transitions with required
  fields. `GET/PUT /api/rules` and `POST /api/rules/preview`.
- Settings: an ordered rules editor (add, edit, enable, delete, drag or keyboard reorder, preview
  with "Don't move existing tickets"), the Multi-PR tickets section with its hint and an All/Any
  chip per rule, a "Sign out all browsers" action, and rule moves in the activity list.
- Ticket cells show "Waiting on 2 of 3 PRs: ..." and the merge panel preselects the transition of
  the matching `merged` rule or says "Won't move yet".
- Hardening: GitHub secondary rate limits without headers, source status in the top bar, last good
  data marked with its age on the banner and on every row, and the 1,000 result warning.
- Installable app: web app manifest, generated icons and a service worker that precaches the static
  app, shows an offline page that says to run `scripts/start.sh` and never touches `/api/*`.
- Playwright specs for a rate limit (`403` with a reset time and `429`) and for a ticket with
  three pull requests that moves after the third approval.

## [0.0.1] - 2026-11-24

### Added

- Product requirements, technical specification and architecture docs.
