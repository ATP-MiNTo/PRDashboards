# History view

Status: Built. PRD: [PRD.md](../PRD.md). Spec: [TECH_SPEC.md](../TECH_SPEC.md) section 11. Related: [merge-and-transition.md](merge-and-transition.md), [poller.md](poller.md), [status-sync-rules.md](status-sync-rules.md), [storage.md](storage.md), [security.md](security.md), [header.md](header.md), [command-table.md](command-table.md), [search.md](search.md).

## Purpose

The "Merged pull requests" view of the design. The history circle in the header swaps the stat strip, the toolbar and the list for one glass surface that lists every pull request of mine (assigned to me or opened by me) that merged, newest first: avatar, title (a link to GitHub), "repo #number · author", what became of each Jira ticket ("INP-104 moved to Done", "INP-105 left in In Review"), the size of the change (+added, -removed) and a "Merged 5m ago" badge. It replaces the earlier "Recent merges" section and the per-step list under it. This feature is not in the PRD or the spec.

History lives on the server and is kept forever: no retention, no pruning and no Clear button. Only the server writes it, from three sources:

- `dashboard`: a merge made from this dashboard, with the outcome of each ticket step.
- `github`: the poller sees an open pull request resolved as merged (a merge made on GitHub, or a merge GitHub queued and completed). It is built from the previous snapshot, with no extra GitHub call.
- `import`: the one-time "Import past year", which reads merged pull requests from GitHub.

The first writer of a pull request wins: a dashboard row with its ticket outcomes is not overwritten when the poller sees the same pull request later. A merge GitHub only queued writes no row until it is merged. Because of that, History no longer shows queued merges, the "Branch not deleted" mark or the message of a failed step; the activity log keeps those ([status-sync-rules.md](status-sync-rules.md)).

On top of the list: a date range, the size tabs, the Show switch and the header search, a summary strip of five tiles that collapses to a sticky compact bar, and an export menu with two CSV files.

## Data model

SQLite, [migration 0011](../../server/internal/store/migrations/0011_history.sql), both tables `STRICT`:

- `pr_history`: `pr_id` (GitHub node id, primary key), `repo` (nameWithOwner), `number`, `title`, `author` (null for a deleted account), `merged_at` (Unix seconds, indexed), `additions`, `deletions` (nullable), `roles` (JSON array of the roles the snapshot has: `assigned`, `authored` and `reviewer`, checked with `json_valid`; imported rows only have the first two), `source` (`dashboard`, `github` or `import`) and `recorded_at`. No foreign key to `prs`: imported rows have no `prs` row and old `prs` rows are pruned.
- `pr_history_tickets`: `pr_id` (cascade delete), `ticket_key`, `status` (null when unknown), `outcome` (`moved`, `left` or `failed`). Primary key `(pr_id, ticket_key)`, index on the key.
- Setting `history.import`: the last import status as JSON, so `GET /api/history/import` still answers after a restart.

The URL of a pull request is not stored; the web rebuilds it with `githubPrUrl`. Titles are stored and shown and never logged. There is no encryption at rest and no hash chain.

API ([api/openapi.yaml](../../api/openapi.yaml)): `GET /api/history?from&to` (Unix seconds, `to` after `from`, at most 10 years) returns `HistoryPage {items, truncated}`; `HistoryItem {prId, repo, number, title, author, mergedAt, additions, deletions, roles, source, tickets[{key, status, outcome, retryId}]}`. `POST /api/history/import` with an optional `{since: YYYY-MM-DD}` (default today minus 365 days, within the last 5 years, not in the future) returns 202 with `HistoryImport {state (idle, running, done or failed), since, windowsDone, windowsTotal, imported, finishedAt, error}`. `GET /api/history/import` returns the status. There is no API to create or edit an entry. The SSE event `history-import` carries the same status.

Browser storage: `prd-history-range` (the preset, or the custom first and last day), read and written with `readStored` and `writeStored`.

## Code map

Server:

- [server/internal/store/history.go](../../server/internal/store/history.go): `insertHistory` (one `json_each` statement per table, `ON CONFLICT DO NOTHING`), `RecordHistory`, `setHistoryStatuses`, `History` (two queries, at most `MaxHistory` = 5000 rows and a `Truncated` flag; `retryId` from a left join on `pending_retries`), `HistoryImportState` and `SaveHistoryImportState`.
- [merges.go](../../server/internal/store/merges.go): `Merged.History` is inserted by `RecordMerge`; `FinishRetry` sets the ticket to `moved` with the retry's target status. [refresh.go](../../server/internal/store/refresh.go): `Refresh.History` is inserted by `SaveRefresh`. [syncrules.go](../../server/internal/store/syncrules.go): `SyncWrite.Moved` updates the ticket statuses of recent merged pull requests.
- [server/internal/merge/flow.go](../../server/internal/merge/flow.go): `historyOf` builds the row from the fetched pull request, `Linked.Roles` and the snapshot statuses.
- [server/internal/poller/refresh.go](../../server/internal/poller/refresh.go): `historyOf` for resolved merged pull requests. [import.go](../../server/internal/poller/import.go): the import job. [sync.go](../../server/internal/poller/sync.go): `fire` fills `Moved`.
- [server/internal/github/import_prs.graphql](../../server/internal/github/import_prs.graphql) and [search.go](../../server/internal/github/search.go): `MergedBetween`.
- [server/internal/api/handlers_history.go](../../server/internal/api/handlers_history.go): the three handlers.
- [server/internal/fake/](../../server/internal/fake): past merged fixtures and the lean query, behind the `e2e` tag.

Web:

- [web/src/lib/history.ts](../../web/src/lib/history.ts): `historyRow`, `ticketText`, `matchesHistory`, `mergedWhen`, the date presets (`rangeOf`, `parseRange`), `filterRows`, `historySizeCounts`, `summary`, `applyTile`, `csvCell`, `prsCsv` and `ticketsCsv`. [download.ts](../../web/src/lib/download.ts): the Blob download.
- [web/src/api/queries.ts](../../web/src/api/queries.ts): `useHistory`, `useHistoryImport`, `useStartHistoryImport`; `useSnapshotEvents` invalidates `history` on the `activity` and `history-import` events.
- [web/src/components/History/](../../web/src/components/History): `HistoryView.tsx`, `Tiles.tsx`, `useOutOfView.ts` (the sentinel for the collapse) and the CSS module.
- [CommandTable.tsx](../../web/src/components/CommandTable/CommandTable.tsx): the `history` state, the swap and the title. [Header.tsx](../../web/src/components/Header/Header.tsx) and [HistoryButton.tsx](../../web/src/components/Header/HistoryButton.tsx): the circle ([header.md](header.md)).

## Key flows

1. The history circle toggles the view through `crossfade` (a 0.9s cross-fade with the View Transitions API, off under reduced motion). `useHistory(range)` reads `GET /api/history` for the chosen range (key `['history', from, to]`). The range is computed in the browser's local time zone from the preset (Today, 7 days, 30 days, 90 days, This year, Last 12 months, All time or Custom, with two date inputs, To not before From).
2. Filters: the range, the size tabs (counts from the rows of the range), the Show switch (`SHOW_OPTIONS` with the modes All, Mine and To review of [show.ts](../../web/src/lib/show.ts), shared with normal mode, so `inShow` decides) and the header search. The tiles count what those leave, in this order: Total PRs (clears the tile filter), Requested (rows with the `reviewer` role), Mine (rows assigned to the user or opened by the user), Tickets (distinct keys) and Moves failed (rows with a failed ticket). A tile filters the list to its rows. Rows the import wrote have no `reviewer` role, so Requested and To review only count pull requests the dashboard or the poller saw.
3. When the strip scrolls out of view (an IntersectionObserver on a sentinel, `useScrolled` as the fallback) a compact bar under the header shows the same five numbers; a click does the same as the big tile.
4. Each row's ticket badge says "KEY moved to X", "KEY left in X" or "KEY did not move" (red, with a Retry button when `retryId` is set). Retry calls `POST /api/retries/{id}` (`useRetryTransition`), and the history, snapshot, retries and activity queries are refreshed.
5. A merge from the dashboard: `RecordMerge` writes the row in the same transaction as the activity rows. `useMerge` shows the toast and invalidates `history`.
6. A merge seen by the poller: `resolveLeft` finds the resolution `merged`, `historyOf` builds the row from the previous snapshot (title, roles, lines, tickets with the status after this refresh's rule moves; outcome `moved` when a rule moved it in this refresh, else `left`), and `SaveRefresh` inserts it in its transaction. A resolved pull request missing from the previous snapshot is skipped. A rule move later updates the ticket status of merged pull requests inside the merged-rule window, set-based.
7. Export: the Export button opens a `PopMenu` with "PRs (CSV)" and "Tickets (CSV)". It exports exactly the filtered rows, built in the browser, starting with a UTF-8 byte order mark (so Excel reads non-ASCII titles right; it is added to the file, not to a cell), and downloads through a Blob, `URL.createObjectURL` and an `a[download]`; the URL is revoked after. Files are `prdash-prs-<from>-to-<to>.csv` and `prdash-tickets-<from>-to-<to>.csv`. PR columns: Merged at (local ISO), Repository, Number, Title, Author, Lines added, Lines removed, Role (Assigned, Opened by me and Review requested, joined with " + "), Tickets, Source, URL. Ticket columns: Ticket, Status, Outcome, Pull requests (repo#number list), Last merged at; a ticket in several pull requests is one row.
8. Import past year: the button in the empty state and in the toolbar (while no import has finished) calls `POST /api/history/import`. The job runs on the poller's single flight (`runMu`, shared with refreshes, so never two at once; a second POST while running returns the running status). For every calendar month window and every connected GitHub token two searches run, `is:pr is:merged author:@me merged:A..B` and `assignee:@me`, roles merged by node id. A window that reports the 1000-result cap is split in halves down to one day. Ticket keys come from `linking` (branch, then title). Statuses come from Jira in one JQL per 100 keys, outcome `left`; without Jira the status is null. All rows are inserted in one transaction at the end. Progress is published as `history-import` events, at most every 250 ms, and the button shows "Importing 4 of 12 months", then the toast "Imported N pull requests". The status is saved when the job ends.
9. The empty state says "Nothing merged in this range yet" with the Import button; a search that matches nothing says "Nothing merged matches the search."

## Outside calls

Reading History makes none. The import makes, once and only when started: two paginated GraphQL searches per month window (more when a window is split) with the lean query, and one Jira JQL per 100 ticket keys. It honours backoff and the rate-limit slowdown, waits at most 15 minutes for a reset and tries a window up to 3 times; it fails with `rate_limited`, `not_connected`, `upstream_error` or `cancelled`. Retry posts to the server's own API.

## Rules and invariants

- Only the server writes history. No endpoint creates or edits an entry.
- Every insert is one `json_each` statement; first writer wins; ticket rows are inserted only for a pull request row inserted by that statement. Updates are the retry and the rule move only. No per-row statements.
- History reads use two queries at most and no outside call; at most 5000 rows, then `truncated` is true.
- CSV cells that begin with `=`, `+`, `-`, `@`, a tab or a carriage return get a single-quote prefix; quotes, commas and newlines are escaped as RFC 4180 ([security.md](security.md)).
- Titles are never logged.
- The CSP stays `default-src 'none'`, `connect-src 'self'`; the Blob download is not a fetch. No `style` attribute, no `dangerouslySetInnerHTML`; links through `githubPrUrl` and `safeLink`.
- The import and a refresh never run at once.

## Tests

- Server: [history_test.go](../../server/internal/store/history_test.go) (insert once, first writer wins, retry and rule updates, range read, truncation, statement count), [merge/history_test.go](../../server/internal/merge/history_test.go), [poller/history_test.go](../../server/internal/poller/history_test.go) (merged resolution, import, single flight, rate limit), [n1_test.go](../../server/internal/poller/n1_test.go) (no extra GitHub call), [github/import_test.go](../../server/internal/github/import_test.go) (pagination, cap split, rate limit), [api/history_api_test.go](../../server/internal/api/history_api_test.go) (validation, 202, single job).
- Web: [history.test.ts](../../web/src/lib/history.test.ts) (presets, boundaries, summary, tiles, CSV escaping), [download.test.ts](../../web/src/lib/download.test.ts), [HistoryView.test.tsx](../../web/src/components/History/HistoryView.test.tsx) (filters, tiles, collapse, export menu, import progress), [queries.test.tsx](../../web/src/api/queries.test.tsx), [CommandTable.test.tsx](../../web/src/components/CommandTable/CommandTable.test.tsx).
- E2E: [e2e/history.spec.ts](../../e2e/history.spec.ts) (import the past year, list by range, export CSV; a dashboard merge is in History after a reload), [e2e/merge.spec.ts](../../e2e/merge.spec.ts) (merge flows read the outcome in History, including a retried failed move).
