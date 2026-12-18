# Architecture

Cross-cutting rules and the feature index. Details of each part live in
[TECH_SPEC.md](TECH_SPEC.md), and each feature gets its own doc in [features/](features/README.md)
when it is built.

## Components

```mermaid
flowchart LR
  subgraph Browser
    UI[Next.js static UI<br/>TanStack Query]
  end
  subgraph prdash[prdash binary on 127.0.0.1:4317]
    MW[Security middleware<br/>Host, Origin, session, CSRF, limits]
    API[API handlers<br/>generated from openapi.yaml]
    SSE[SSE hub]
    POLL[Poller<br/>single flight]
    RULES[Rules engine<br/>pure]
    LINK[Linking + stacks<br/>pure]
    MERGE[Merge orchestrator]
    STORE[(SQLite<br/>~/.prdashboards/data.db)]
    SEC[(OS keychain<br/>or encrypted file)]
    GH[GitHub client]
    JR[Jira client]
    NG[netguard<br/>host allowlist]
    HB[homebase<br/>hub client, queue]
  end
  GHAPI[(api.github.com)]
  JAPI[(api.atlassian.com)]
  HUB[(HomeBase hub<br/>127.0.0.1, optional)]

  UI -- same-origin fetch + cookie --> MW --> API
  UI -- EventSource --> MW --> SSE
  API --> MERGE
  API --> STORE
  POLL --> GH
  POLL --> JR
  POLL --> LINK --> RULES
  RULES --> MERGE
  MERGE --> GH
  MERGE --> JR
  POLL --> STORE
  POLL --> SSE
  GH --> NG --> GHAPI
  JR --> NG --> JAPI
  POLL -. events .-> HB
  MERGE -. events .-> HB
  HB --> NG --> HUB
  GH -. token .- SEC
  JR -. token .- SEC
```

The browser never holds a GitHub or Jira token and never calls either service directly. It never holds the HomeBase hub token either and never calls the hub.

## Refresh flow

```mermaid
sequenceDiagram
  participant T as Ticker or Sync
  participant P as Poller
  participant G as GitHub
  participant J as Jira
  participant S as Store
  participant R as Rules engine
  participant H as SSE hub
  participant B as Browser

  T->>P: refresh (joins running one if any)
  P->>G: three GraphQL searches in parallel, assigned, authored and review requested, each paginated (one query per 50 PRs)
  P->>G: three merged PR searches (only if PRs left the open list)
  P->>P: link tickets, detect stacks (in memory)
  Note over P: after a merge or review (TriggerAfterAction): GitHub only outside backoff, Jira only for the acted keys
  P->>J: JQL key in (...) per 100 keys (Jira interval)
  P->>S: upsert repos, prs, links (one transaction)
  P->>R: evaluate rules (pure, time passed in)
  R-->>P: firings
  P->>J: transitions for firing tickets only
  P->>S: activity + rule_firings (one transaction)
  P->>H: snapshot version N (only when the snapshot changed)
  H-->>B: event: snapshot N
  P->>H: sync-status (always, with the sync times and API usage)
  B->>P: GET /api/snapshot (If-None-Match)
```

## Merge flow

```mermaid
sequenceDiagram
  participant B as Browser
  participant A as API
  participant M as Merge orchestrator
  participant G as GitHub
  participant J as Jira
  participant S as Store

  B->>A: POST /api/prs/{id}/merge (CSRF, Idempotency-Key, expectedHeadSha, tickets)
  A->>A: middleware checks, schema validation
  A->>M: merge request
  M->>G: re-fetch PR by node id
  M->>M: check head SHA, mergeable, stack base, transitions valid
  M->>G: PUT merge (method, sha)
  opt delete branch
    M->>G: DELETE ref (same repo, not a base of another open PR)
  end
  par up to 4 tickets at a time
    M->>J: POST transition (fields)
  end
  M->>S: activity, pending_retries, rule_firings (one transaction)
  M-->>B: per-step results
```

## Cross-cutting rules

### Calls and performance

- No N+1 calls. The PR list is three paginated GraphQL searches per connected GitHub token (at most 10), assigned to me, opened by me and review requested from me, run in parallel for one token and merged by PR id across the tokens ([features/github-tokens.md](features/github-tokens.md)). Tickets are one JQL per 100 keys.
  Transitions are fetched only for the tickets being moved. The only single-PR call is the re-check
  before a merge.
- One refresh at a time. Browser tabs read the snapshot and never trigger outside calls on their
  own. A refresh that changes nothing keeps the snapshot version and sends no snapshot event. A refresh
  that follows a merge or a review respects the GitHub backoff and asks Jira only for the tickets it
  moved; the person's Sync overrides the backoff.
- At most 4 parallel outbound requests per provider. Back off on `403`, `429` and `503`.
- Stack detection, linking and rule evaluation are O(n) passes with maps, never nested scans over
  all PRs.

### Storage

- One writer (a single-connection pool). Multi-row changes run in one transaction. No per-row loops against the
  database.
- Notes on pull requests are kept in SQLite (`pr_notes`), outside the snapshot, and are deleted by the refresh that sees
  the pull request merged or closed ([features/notes.md](features/notes.md)). Writing a note makes no outside call.
- Tokens and client secrets live only in the encrypted vault (its key in the OS keychain) or the passphrase-protected fallback. Never in SQLite,
  logs or API responses.

### Security

- Bind to `127.0.0.1` only. Treat the browser as a remote client: every request passes the
  middleware chain in TECH_SPEC 8.4.
- No CORS. No generic proxy endpoint. The API exposes named operations only.
- Every write re-checks state on the server against fresh data. The client's view is never trusted
  as proof that an action is allowed.
- Outbound calls go only through `netguard`. The hub address of HomeBase is the one plain `http` exception, loopback only and opened at start (`Guard.AllowHub`).
- `POST /homebase/open` is the one endpoint that is not for the browser: it exists only when the HomeBase hub variables are valid, is signed with the hub token (HMAC-SHA256, 5 minute window), refuses requests with `Origin` or `Sec-Fetch-Site`, keeps the Host allowlist and is rate limited. It is not in `api/openapi.yaml` ([features/auth.md](features/auth.md), [features/security.md](features/security.md)).
- Test fakes exist only in the `e2e` build.

### Package boundaries

- `rules`, `linking`, `stacks` and the merge method resolver are pure: no network, no database, no
  clock. Time is passed in.
- Only `github`, `jira`, `auth` and `homebase` make outbound calls, all through `netguard`. `homebase` talks to one loopback address, the HomeBase notification hub, and only when HomeBase started the app with one ([features/homebase-notifications.md](features/homebase-notifications.md)). Only `store` touches SQLite. The `update` package makes no outside call at all: the desktop shell does, and tells the app over the sidecar's stdout and stdin ([features/updates.md](features/updates.md)). The Rust shell (`desktop/`) makes exactly one kind of outbound call, the signed update check and download from this repository's GitHub Releases, and gives the page no Tauri IPC ([features/desktop-app.md](features/desktop-app.md)).
- The web app talks only to `/api/*` and `/events` on its own origin. One `EventSource` serves all the tabs of a browser: a tab elected with a Web Lock reads `/events` and rebroadcasts the events to the others ([command-table.md](features/command-table.md)).
- `api/openapi.yaml` is the contract. Go and TS types are generated from it and never edited by
  hand.

### Frontend

- Cards subscribe to their own PR, so one change re-renders one card.
- Links are built from validated parts, never taken from API data as is.
- No `dangerouslySetInnerHTML`. No third-party scripts, fonts or CDNs at runtime.

## Feature index

| Feature | Doc | Status |
| --- | --- | --- |
| App shell, launch and session | [features/app-shell.md](features/app-shell.md) | Built |
| Security middleware | [features/security.md](features/security.md) | Built |
| Storage and secrets | [features/storage.md](features/storage.md) | Built |
| GitHub and Jira auth | [features/auth.md](features/auth.md) | Built |
| Several GitHub tokens | [features/github-tokens.md](features/github-tokens.md) | Built |
| Poller and snapshot | [features/poller.md](features/poller.md) | Built |
| Command Table | [features/command-table.md](features/command-table.md) | Built |
| Toolbar, show by role, hidden pull requests, pager and footer | [features/toolbar-pager-footer.md](features/toolbar-pager-footer.md) | Built |
| Ticket linking | [features/ticket-linking.md](features/ticket-linking.md) | Built |
| Stacked PRs | [features/stacked-prs.md](features/stacked-prs.md) | Built |
| Merge method | [features/merge-method.md](features/merge-method.md) | Built |
| Merge and transition | [features/merge-and-transition.md](features/merge-and-transition.md) | Built |
| Review actions and approvals | [features/review-actions.md](features/review-actions.md) | Built |
| Status sync rules and Multi-PR tickets | [features/status-sync-rules.md](features/status-sync-rules.md) | Built |
| Header, floating pills | [features/header.md](features/header.md) | Built |
| Search | [features/search.md](features/search.md) | Built |
| Toasts | [features/toast.md](features/toast.md) | Built |
| Notes on pull requests | [features/notes.md](features/notes.md) | Built |
| History view (kept on the server) | [features/history.md](features/history.md) | Built |
| Dialog, popup menu and tooltip | [features/dialog-and-popover.md](features/dialog-and-popover.md) | Built |
| Sidebar shell | [features/sidebar-shell.md](features/sidebar-shell.md) | Built |
| Settings | [features/settings.md](features/settings.md) | Built |
| HomeBase notifications | [features/homebase-notifications.md](features/homebase-notifications.md) | Built |
| Theme | [features/theme.md](features/theme.md) | Built |
| Installable app (PWA) | [features/installable-app.md](features/installable-app.md) | Built |
| In-app updates and the desktop mode | [features/updates.md](features/updates.md) | Built |
| Desktop app (Tauri shell) | [features/desktop-app.md](features/desktop-app.md) | Partial |

Each doc is added, from the template in [features/README.md](features/README.md), in the PR that
builds the feature. Every feature of v1 is built.

Plans live in `plans/`, for example [plans/windows-exe-build.md](plans/windows-exe-build.md)
(built, except code signing).
