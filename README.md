# PR Dashboards

A local dashboard that lists every open pull request assigned to you or opened by you across GitHub, shows review
and CI status, links each pull request to its Jira tickets, and merges and moves those tickets in
one action. Status sync rules keep tickets in the right Jira status while their pull requests move
through review.

It runs on your own machine only. The app listens on `127.0.0.1`, and your GitHub and Jira
tokens stay in an encrypted file only you can read, sealed with a key in your OS keychain.

- Requirements: [docs/PRD.md](docs/PRD.md)
- Design: [docs/TECH_SPEC.md](docs/TECH_SPEC.md) and [docs/architecture.md](docs/architecture.md)
- One doc per feature: [docs/features/](docs/features/README.md)

## Contents

- [Requirements](#requirements)
- [Run the app](#run-the-app)
- [Windows](#windows)
- [Install the desktop app](#install-the-desktop-app)
- [First-time setup](#first-time-setup)
- [User manual](#user-manual)
- [Troubleshooting](#troubleshooting)
- [Development](#development)

## Requirements

| Tool | Version | Notes |
| --- | --- | --- |
| Go | 1.26 or newer | Go downloads the 1.27.5 toolchain set in `server/go.mod` on its own |
| Node.js | 22 or newer | Only needed to build the UI, not to run it |
| pnpm | 10 | `corepack enable` installs it |
| Browser | A current Chrome, Edge, Firefox or Safari | |

The start scripts check these and stop with a clear message when one is missing.

## Run the app

Clone the repo, then run the start script for your system from anywhere:

| System | Command |
| --- | --- |
| macOS | Double-click `scripts/start.command` in Finder, or run `scripts/start.sh` in Terminal |
| Linux | `scripts/start.sh` |
| Windows | Double-click `scripts\start.cmd`, or run it from a terminal |

The script:

1. Checks Go, Node and pnpm.
2. Builds the UI and the `bin/prdash` binary, but only when the sources changed since the last
   build.
3. Starts the app and opens your browser on a one-time sign-in link.

The terminal window is the app. Keep it open while you use the dashboard, and press Ctrl+C to stop
it. Running the script again while the app is already running just opens a new browser tab on it.

The scripts never run `git pull` or switch branches. To update, pull the changes yourself and run
the script again.

### Options

Extra arguments are passed to the app:

```sh
scripts/start.sh --no-browser            # print the sign-in link instead of opening the browser
scripts/start.sh --data-dir ~/prdash-dev # keep data somewhere other than ~/.prdashboards
scripts/start.sh --port 4400             # another port (GitHub and Jira sign-in need 4317)
```

### Start it from HomeBase

[HomeBase](https://github.com/ATP-MiNTo/Homebase) can update and start the app in one click. Clone
the repo into HomeBase's apps folder and approve it there. HomeBase reads
[homebase.json](homebase.json), runs the start script with `--port 4317 --no-browser` and opens
`http://127.0.0.1:4317` (not a `*.localhost` address, because the GitHub and Jira sign-in callbacks
need port 4317).

"Open" in HomeBase signs the browser in: HomeBase asks the running app for a one-time sign-in
link (`POST /homebase/open`, signed with the per-run hub token, only answered for HomeBase) and
opens it. This needs a HomeBase version that supports the `open` field of `homebase.json`. The app
does not print its sign-in link when HomeBase starts it, so it stays out of HomeBase's log. The
start script route still works as before: run `scripts/start.sh` (or `scripts\start.cmd`) while
the app is running and it opens a signed-in tab on the running app and exits. Sessions in the
dashboard's browser stay valid across restarts from HomeBase (they last at most 14 days).

## Windows

Download `prdash_<version>_windows_amd64.zip` from the Releases page, unpack it and double-click
`prdash.exe`. A console window opens, the dashboard opens in your browser, and closing the window
stops it. `prdash.exe --version` prints the version.

Check the download: `Get-FileHash .\prdash_<version>_windows_amd64.zip -Algorithm SHA256` must
print the value in `SHA256SUMS.txt`.

Windows may show "Windows protected your PC" because the file is not signed. Choose More info,
then Run anyway. If you do not trust the download, build it from source with `scripts\start.cmd`.

If the app refuses a data directory on another drive (`--data-dir D:\prdash`) because it grants
access to other accounts, run the `icacls` command from the message, or keep the default
`%USERPROFILE%\.prdashboards`.

### Install it as an app

After the first start, use your browser's "Install app" (Chrome and Edge show it in the address
bar) to get a dock or taskbar icon. The installed app opens the dashboard in its own window. The
server still has to be running, so start it with the script first. If it is not running, the
window says so.

## Install the desktop app

The desktop app is the same dashboard in its own window, with its own server inside and in-app
updates. Download the installer for your system from the
[Releases page](https://github.com/ATP-MiNTo/PRDashboards/releases/latest). It needs your system's
keychain (Windows Credential Manager, macOS Keychain, or a Secret Service such as GNOME Keyring or
KWallet on Linux). It stores its data in `~/.prdashboards`, the same place as `scripts/start.sh`,
so the two share your sign-ins and settings. Only one copy runs at a time: if the app says it is
already running from `scripts/start.sh` or HomeBase, close that copy first.

The installers are not signed with a paid certificate, so each system warns once.

- **Windows.** Run `PR-Dashboards_<version>_x64-setup.exe`. It installs for your account only (no
  administrator rights) and installs the WebView2 runtime if it is missing. SmartScreen may show
  "Windows protected your PC": choose More info, then Run anyway. Uninstall it from Settings, Apps.
  An `.msi` is there for managed installs.
- **macOS** (Apple silicon, macOS 11 or later). Open `PR-Dashboards_<version>_aarch64.dmg` and drag
  PR Dashboards to Applications. Gatekeeper says it cannot verify the developer: right-click the
  app, choose Open, then Open again (or System Settings, Privacy & Security, Open Anyway). If macOS
  says the app is damaged, remove the download flag and open it again:
  `xattr -dr com.apple.quarantine "/Applications/PR Dashboards.app"`.
- **Linux** (x86_64). On Debian or Ubuntu, `sudo apt install ./PR-Dashboards_<version>_amd64.deb`
  installs the `pr-dashboards` command and a menu entry. The `.AppImage` needs no install: make it
  executable (`chmod +x`) and run it. Only the AppImage updates itself; update the `.deb` by
  installing the new one.

Updates: the app checks GitHub Releases every 24 hours and shows an "Update available" button in the
header. "Update and restart" downloads the new version, checks its signature and restarts. Settings
has "Check now" and a pause. Releases from before the signing key was set up, and copies run by
HomeBase, are never installed from inside the app.

### With HomeBase

HomeBase 0.14 or later starts the installed app instead of `scripts/start.sh` when it finds it
(`homebase.json` names the installed paths). HomeBase never updates the app: install the new
installer yourself, or update outside HomeBase, where the app installs updates itself.

## First-time setup

You need a GitHub App and an Atlassian OAuth app. This is a one-time step.

### 1. Create the GitHub App

A GitHub App can be installed on only the repositories you choose, so an organization admin can
approve it without handing out the full `repo` scope. The dashboard shows the pull requests of the
repositories the App is installed on.

1. Go to GitHub, **Settings**, **Developer settings**, **GitHub Apps**, **New GitHub App**. If an
   organization owner creates it under the organization, use the organization's **Settings**,
   **Developer settings**, **GitHub Apps** instead.
2. **Homepage URL**: `http://127.0.0.1:4317`
3. **Callback URL**: `http://127.0.0.1:4317/oauth/github/callback`
4. Tick **Expire user authorization tokens**. Leave **Request user authorization (OAuth) during
   installation** unticked.
5. **Webhook**: untick **Active**.
6. **Repository permissions**: Pull requests **Read and write**, Contents **Read and write** (to
   merge and delete the branch), Checks **Read-only**, Commit statuses **Read-only**, Metadata
   **Read-only** (mandatory). No organization or account permissions.
7. **Where can this GitHub App be installed?** Choose **Any account** if the App is owned by your
   personal account and must be installed on an organization. Choose **Only on this account** if an
   organization owner creates it in the organization.
8. Create it, then generate a client secret. Keep the client ID and the secret, and note the
   **slug** from the App's public link, `https://github.com/apps/<slug>`.
9. Install it. An organization owner opens `https://github.com/apps/<slug>/installations/new`,
   picks the organization, chooses **Only select repositories** and picks them. Or you request the
   installation and the owner approves it. To add a repository later, the owner edits the
   installation.

### 2. Create the Atlassian OAuth 2.0 (3LO) app

1. Go to the [Atlassian developer console](https://developer.atlassian.com/console/myapps/) and
   create an **OAuth 2.0 integration**.
2. Under **Permissions**, add the **Jira API** with the scopes `read:jira-work`, `write:jira-work`
   and `read:jira-user`.
3. Under **Authorization**, set the callback URL to
   `http://127.0.0.1:4317/oauth/atlassian/callback`.
4. Under **Settings**, copy the client ID and secret.

### 3. Enter the credentials and sign in

1. Start the app. In the browser, open `http://127.0.0.1:4317/setup/`. The page also shows the
   exact callback URLs to register.
2. Paste the GitHub client ID, secret and slug, save, then click **Connect GitHub** and approve.
   The slug is optional. With it, the page shows an **Install on repositories** link.
3. Paste the Atlassian client ID and secret, save, then click **Connect Jira** and approve.
4. If your Atlassian account has several Jira sites, pick one in **Connected accounts**.

The dashboard fills in within a minute.

**No GitHub App?** On the same page you can paste a personal access token instead. A classic token
needs the `repo` and `read:org` scopes. A fine-grained token works too and can be limited to
selected repositories. It only sees the repositories it was granted, and the app shows a warning
for it.

**A pull request is missing.** The repository is probably not part of the App's installation. Ask
the organization owner to add it under the installation's **Repository access**.

**GitHub says "Reconnect".** GitHub App tokens are refreshed automatically. If GitHub refuses a
refresh (for example after six months without use, or after the secret was regenerated), click
**Reconnect GitHub** in **Connected accounts**.

**Organizations that require SAML SSO.** If an organization needs SAML SSO, its pull requests
don't appear. Instead, a banner says "access blocked, authorize org",
with a link to authorize. The rest of the list still loads.

### Where your data lives

- Tokens and client secrets are in the encrypted file `~/.prdashboards/vault.enc`. The key that
  opens it is in the OS keychain (macOS Keychain, Windows Credential Manager, or the Secret
  Service on Linux). The file is readable only by you, and the app refuses to start if other
  users can read it. Keep the keychain entry and the file together: the file cannot be opened
  without its key.
- With no keychain, the app keeps them in the encrypted file `secrets.enc` instead and asks for a
  passphrase in the terminal at each start.
- Settings, rules and the activity log are in `~/.prdashboards/data.db`. That folder is readable
  only by you, and the app refuses to start if other users can write to it.

## User manual

### The dashboard

Each row is one open pull request assigned to you or opened by you. The columns, from left to right:

| Column | What it shows |
| --- | --- |
| Repo/PR | Repository, title (links to GitHub), head and target branch, draft and conflict flags |
| Ticket | Linked Jira tickets with key, status and title, and where each link came from |
| Last commit | Time of the latest commit. Hover for the exact time |
| Review | Approved, changes requested or review pending |
| CI | The overall CI state, then every check with its own status and a link to its run |
| Method | Merge method for this pull request: squash, merge commit or rebase |
| Merge | The Merge button, or the reason the pull request can't be merged yet |

Above the table:

- **Stat strip**: counts for open, ready, blocked, draft and stale pull requests.
- **Filter chips**: narrow the table to one of those groups.
- **Top bar**: when GitHub and Jira were last synced and when the next sync is due. **Sync**
  refreshes now.
- **Theme**: Light, Dark or Auto. Auto is light from 07:00 to 19:00 and dark otherwise.

The app checks GitHub every minute and Jira every 5 minutes while it runs. You can change both in
Settings.

### Stacked pull requests

A pull request whose target branch is another open pull request's branch is grouped under it with
a connector line. It can't be merged until its base is merged, and its Merge column says
"Merge after #N".

### Jira tickets

The app links a pull request to tickets in this order:

1. Keys in the branch name, for example `feat/INP-123-add-login-form`.
2. Keys in the pull request title.
3. Tickets you pick yourself.

In the Ticket cell:

- **×** unlinks a ticket from this pull request. The app remembers that.
- The picker lists your open Jira tickets. Use it to add a ticket, or to link one when the branch
  and title have none.
- A ticket can be linked to several pull requests, for example a backend, frontend and proxy
  change.

If Jira can't be reached, the cell says so and offers **Retry lookup**. The rest of the row still
works.

### Merging

Click **Merge** on a row to open the merge panel under it:

1. Every linked ticket is listed with the Jira status it will move to. A status sync rule picks
   it, otherwise it says "Don't move". Change any of them with the dropdown.
2. If a transition needs extra fields, such as a resolution, fill them in.
3. Tick each ticket to confirm it. Merge stays disabled until every ticket is confirmed.
4. Check the merge method and the delete-branch option, then click the button. Its label says
   what will happen, for example "Merge & move to Done" or "Merge & update 3 tickets".

The app checks everything again on the server just before it merges:

- The branch hasn't changed since the page loaded.
- GitHub reports the pull request as mergeable.
- The required reviews are there.
- A stacked pull request's base is merged.

If anything changed, the merge stops and the row refreshes. Branch protection is always respected.

If the merge works but a ticket move fails, the merge stays done. The failed ticket shows
**Retry**, and it also stays in **Settings**, **Activity** until you retry or dismiss it.

A pull request with no ticket can be merged after an extra confirmation.

### Merge method

The Method column shows the method for each pull request and where it came from:

- A branch rule for that repo, for example `main` uses merge commit. The first matching rule wins.
- Otherwise the repo default.
- For a repo the app has just seen, the global "default for new repos". The app also opens that
  repo's settings so you can review them.

If the repo doesn't allow that method, the app picks an allowed one and shows a warning. You can
pick a different method for one merge from the dropdown. Methods the repo doesn't allow are greyed
out.

### Status sync rules

Rules move tickets as their pull requests change, not only at merge. Set them in **Settings**,
**Status sync rules**. A rule reads "When *trigger* then move to *status*", with optional filters.

Triggers:

- A review is submitted, approved, or has changes requested
- A review is requested
- The pull request is marked ready for review
- The latest commit is older than N hours
- CI fails or passes
- The pull request is merged

Filters: repository, target branch (exact name or a pattern such as `release/*`), Jira project,
issue type and current status.

How rules behave:

- Rules are checked top to bottom, and the first one that matches wins. Drag a rule, or use its
  up and down buttons, to reorder.
- A rule fires once when its trigger becomes true. If you move a ticket back by hand in Jira, the
  app won't move it again until something new happens on the pull request.
- Things that happened while the app was closed are caught up at the next start.
- Before saving, **Preview** lists the tickets the rule would move now. Choose "Don't move existing
  tickets" to apply it only to new changes.
- If a transition needs extra fields, the app doesn't send it. It lists the ticket as "needs input"
  in **Activity** instead.

### Tickets with several pull requests

When one ticket is linked to several pull requests, each rule has a mode:

- **All** (default): the ticket moves only when every linked pull request meets the rule.
- **Any**: the first pull request that meets the rule moves the ticket.

Example: TIC-546 has BE #12, FE #34 and proxy #56, with the rule "when approved, move to Ready to
Merge".

- With All, the ticket moves only after the third approval. Until then its cell shows "Waiting on
  2 of 3 PRs: FE #34, proxy #56".
- With Any, the ticket moves as soon as BE #12 is approved.

To set the mode, open **Settings**, **Multi-PR tickets**:

- Left-click a rule's chip, or press Enter on it, for **All**.
- Right-click it, or press Shift+Enter, for **Any**.

Changing a mode never moves tickets by itself.

### Settings

The burger button at the top left opens the Settings sidebar on the left (it is open by default on wide
screens, remembers whether you folded it, and folds itself after 30 seconds without the pointer on it).
It has these sections:

- **Connected accounts**: GitHub and Jira status, connect, reconnect, disconnect, and the Jira site
  to use.
- **Repositories**: every repo the dashboard has seen, each with its default method and branch
  rules. Also the default for new repos and "Delete branch after merge".
- **Status sync rules** and **Multi-PR tickets**: see above.
- **Polling**: how often GitHub and Jira are checked.
- **Theme**: Light, Dark or Auto.
- **Activity**: every merge and ticket move, failed moves to retry or dismiss, and "needs input"
  items.
- **Sessions**: **Sign out all browsers**.

## Troubleshooting

| What you see | What to do |
| --- | --- |
| "port 4317 is busy" | Another program uses the port. Stop it, or pass `--port` (sign-in needs 4317) |
| The browser shows "Open the app with scripts/start.sh" | Your session ended. In HomeBase use Open, which signs you in again (it needs a HomeBase version with the `open` field; with an older one this page is what you get). Otherwise run the start script again; it opens a fresh sign-in link, also when HomeBase started the app |
| "The launch link expired or was already used" | Launch links last 2 minutes and work once. Run the start script again |
| "access blocked, authorize org" banner | Click Authorize and approve the app for that organization. If the organization blocks this kind of token (policy), use a token type it allows |
| "This token can't write to owner/repo: it needs the GitHub permission pull_requests: write ..." | Approving, requesting changes and marking a pull request ready need Pull requests: Read and write on that repository. A fine-grained token (and a GitHub App installation) belongs to one owner, a user or an organization, so for a repository of another owner, even a public one, adding the permission is not enough: connect a token from that owner |
| "This token can't merge in owner/repo: it needs the GitHub permission contents: write ..." | Edit the token (or the GitHub App's permissions): Contents must be Read and write to merge and delete branches, with Pull requests Read and write, and the repository must belong to the token's owner |
| Merge and Ready are greyed out with "Read-only here: your token's account can't write to owner/repo" | Your GitHub account only has read or triage access to that repository, so GitHub would refuse the write. Ask for write access, or leave the merge to someone who has it. Approving and requesting changes stay available. The role is the account's, not the token's: a token without Pull requests: Read and write still gets the message above when you click |
| A stacked pull request merges and the app waits a few seconds | GitHub merges stacked pull requests only through its asynchronous merge API, and the app polls it for up to 90 seconds. Merging a pull request also merges the ones below it. "GitHub is still merging" means the wait ended first: refresh in a moment |
| "Added to the merge queue" | The repository uses a merge queue. The pull request is not merged yet and no ticket is moved; the app moves the tickets once the pull request has merged |
| "GitHub did not merge: ..." | GitHub accepted the merge and then refused it, usually because a branch protection rule or a required check was not met. The text is GitHub's reason |
| A pull request is missing | The repository is not part of the GitHub App's installation. Ask the organization owner to add it to the installation's repositories |
| GitHub shows "Reconnect GitHub" | GitHub refused to refresh the sign-in. Click Reconnect GitHub in Connected accounts |
| Jira shows "Reconnect" | The Jira sign-in expired. Click Reconnect |
| GitHub shows "rate limited" | The app waits for GitHub's limit to reset and slows its polling. The last data stays visible |
| "stdin is not a terminal" at start | There is no keychain, so the app needs a passphrase. Start it from a terminal |
| "data dir ... is writable by group or others" | Run `chmod 700 ~/.prdashboards` |

## Development

```sh
pnpm install                    # once, from the repo root
pnpm gen                        # regenerate Go and TS code from api/openapi.yaml
go test -race ./server/...      # server tests
pnpm -C web test                # UI tests
pnpm coverage-check             # 90% coverage gate for rules, linking, stacks and merge
pnpm docs-check                 # feature docs, links and index
pnpm e2e                        # Playwright against fake GitHub and Jira servers
pnpm desktop:build              # the desktop app for this system (needs Rust, see below)
```

The desktop shell is in `desktop/src-tauri` (Rust and Tauri 2). Run `pnpm desktop:dev` to try it, or
`cargo test` there for its unit tests. On Linux it needs `libwebkit2gtk-4.1-dev`, `libgtk-3-dev`,
`libayatana-appindicator3-dev`, `librsvg2-dev`, `libssl-dev` and `patchelf`.

[CLAUDE.md](CLAUDE.md) lists every command and the project rules. Each feature has its own doc in
[docs/features/](docs/features/README.md), and a change to a feature updates that doc in the same
pull request.

### Cutting a release

Merge a pull request that bumps `VERSION` to `X.Y.Z` and adds its `CHANGELOG.md` entry, then push
the tag `vX.Y.Z` on the merge commit. The Release workflow checks that the tag equals `VERSION`,
builds the Windows zip and `SHA256SUMS.txt`, creates the GitHub Release (a draft) with the changelog
entry as notes, builds the desktop installers on Windows, macOS and Linux, uploads them, writes
`latest.json` for the in-app updater and publishes the release. Never move a published tag: fix forward with a new patch version.

### Setting up update signing

The in-app update only installs files signed with the owner's key. Do this once, before the first
release that should update itself:

1. Generate a key pair: `pnpm tauri signer generate -w ~/.tauri/prdash.key` (choose a password).
   Keep the private key file and the password safe. If you lose them, installed apps can never
   update again.
2. In the repository settings, Secrets and variables, Actions, add the secrets
   `TAURI_SIGNING_PRIVATE_KEY` (the content of `~/.tauri/prdash.key`) and
   `TAURI_SIGNING_PRIVATE_KEY_PASSWORD`.
3. Paste the public key (`~/.tauri/prdash.key.pub`) in place of `REPLACE_WITH_TAURI_SIGNER_PUBLIC_KEY`
   in `desktop/src-tauri/tauri.updater.conf.json` and commit it. The release fails if the secret is
   set and the placeholder is still there.

Without the secret a release still publishes the installers, but not `latest.json`, so no
installed app offers it as an update.

## License

[MIT](LICENSE)
