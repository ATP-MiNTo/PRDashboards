# HomeBase notifications

Status: Built. PRD: [PRD.md](../PRD.md). Spec: [TECH_SPEC.md](../TECH_SPEC.md). Related: [settings.md](settings.md), [poller.md](poller.md), [merge-and-transition.md](merge-and-transition.md), [status-sync-rules.md](status-sync-rules.md), [security.md](security.md), [storage.md](storage.md).

## Purpose

When HomeBase runs this app it passes a notification hub address and a token. The app uses them to tell other apps on the computer what happened here: a pull request merged, a Jira ticket moved, a new pull request showed up, a check failed. The person chooses where each kind of message goes in Settings. This feature is not in the PRD or the spec; the hub's side is HomeBase's "notifications protocol", version 1.

It is on only when both `HOMEBASE_HUB_URL` and `HOMEBASE_HUB_TOKEN` are set at start and the address is plain `http` on a loopback host (`127.0.0.1`, `::1` or `localhost`) with a port. Otherwise (one variable missing, another scheme, a remote host, credentials, a query) the app logs one warning that names the reason, never the token, and runs exactly as before: no section in Settings, no call, no queue. The two variables are read once, in `run`, and nowhere else.

The same hub token also signs the sign-in link: when the hub variables are valid the app serves `POST /homebase/open`, which hands HomeBase a one-time launch path so "Open" in HomeBase signs the browser in ([auth.md](auth.md) Key flows 12, [security.md](security.md)). `homebase.json` names it in `open`. The token is read once in `run`, passed to the API as an in-memory key and never logged or returned. With `HOMEBASE=1` the binary prints "prdash: started by HomeBase; open it from HomeBase" instead of the launch URL.

The four message types, with the names the page shows:

| Type | Label | Sent when |
| --- | --- | --- |
| `pr.merged` | Merge | a pull request merged: a merge made here, or one the poller finds merged on GitHub |
| `ticket.moved` | Ticket move | this app moved a Jira ticket: the merge panel, a retry, or a status sync rule |
| `pr.new` | New PR | a pull request is in the new snapshot and was not in the previous one |
| `ci.failed` | CI failed | a pull request that was in both snapshots went from any other CI state to failing |

Choices not fixed by the request (decisions):

- A pull request that appears with CI already failing is announced as `pr.new` only. `ci.failed` means a change on a pull request the person already saw.
- With "Main" the message is skipped only when the last known receivers list shows the main app and it does not accept the type. A main app that is missing from the list, or a list that was never read, still gets the message: the hub decides, and a `hub_type_not_accepted` answer is logged at debug.
- `ticket.moved` also fires for a successful retry of a failed move, because this app made the move.
- Past `10` messages of one type in one call, the rest become one summary ("and N more").

## Data model

- Setting: one key in the `settings` table, `notifications.routes`, JSON `{"main": string|null, "types": {"pr.merged": {"mode": "main"|"custom"|"off", "to": [ids]}, ...}}`. It is not part of `Settings`. The default (never saved) is no main and every type in mode `main`. `to` keeps its ids when the mode changes. Ids match `^[a-z0-9]+(?:[.-][a-z0-9]+)*$`, at most 64 characters, at most 32 per type, no duplicates. An id of an app that is stopped or not approved is accepted and kept: the page flags it.
- API schemas in [api/openapi.yaml](../../api/openapi.yaml): `NotificationsState {enabled, routes}`, `NotificationRoutes`, `NotificationRoute`, `NotificationReceivers {receivers: [{id, name, accepts, running}]}`. Every request schema sets `additionalProperties: false`. The four types are named properties, all required, so an unknown type is a schema error.
- The hub token is never data: it exists only in the memory of the hub client. It is not stored, logged, returned or sent to the browser.

## Code map

Server:

- [server/internal/homebase/endpoint.go](../../server/internal/homebase/endpoint.go): `ParseEndpoint` (both variables, `http`, loopback, port, no credentials, query or fragment).
- [server/internal/homebase/client.go](../../server/internal/homebase/client.go): `Client` (`ListReceivers`, `Send`), `Error` (status, hub code, `Retry-After`; never the hub's text). It never follows a redirect and sends no `Origin` or `Sec-Fetch-Site`.
- [server/internal/homebase/routes.go](../../server/internal/homebase/routes.go): the type constants and labels, `Routes`, `Validate`, `Normalize`, `Recipients` (route resolution, pure).
- [server/internal/homebase/event.go](../../server/internal/homebase/event.go): `Event`, `Message`, title and body cleaning, `Cap` (the per-type limit with a summary). [builders.go](../../server/internal/homebase/builders.go): `MergedEvent`, `MovedEvent`, `PRURL`.
- [server/internal/homebase/receivers.go](../../server/internal/homebase/receivers.go): the 30 second receivers cache with one shared call.
- [server/internal/homebase/service.go](../../server/internal/homebase/service.go): `Service` (routes in memory, `Notify`, the queue and its worker `Run`, `SetRoutes`, `Receivers`).
- [server/internal/netguard/netguard.go](../../server/internal/netguard/netguard.go): provider `HomeBase`, `AllowHub`.
- [server/internal/poller/notify.go](../../server/internal/poller/notify.go): `diffEvents`, `diffable`, `mergedEvents`, `movedEvents`, `Poller.notify`. [merge/flow.go](../../server/internal/merge/flow.go): `notifyMerged`, and the notice in `Retry`.
- [server/internal/store/settings.go](../../server/internal/store/settings.go): `NotificationRoutes`, `SaveNotificationRoutes`.
- [server/internal/api/handlers_notifications.go](../../server/internal/api/handlers_notifications.go): the three handlers. [server/cmd/prdash/run.go](../../server/cmd/prdash/run.go): `hubFromEnv`, `homeBaseOpenKey`, `announce` and the wiring.

Web:

- [web/src/components/Settings/NotificationsSection.tsx](../../web/src/components/Settings/NotificationsSection.tsx): the section. [SettingsContent.tsx](../../web/src/components/Settings/SettingsContent.tsx) renders it only when `GET /api/notifications` says `enabled`.
- [web/src/api/client.ts](../../web/src/api/client.ts) and [queries.ts](../../web/src/api/queries.ts): `getNotifications`, `putNotifications`, `getNotificationReceivers`, `useNotifications`, `useNotificationReceivers`, `useSaveNotifications`.

## Key flows

1. Start: `hubFromEnv` parses the two variables, calls `Guard.AllowHub` with the one `host:port` and builds the `Client`. `Service.Load` reads the routes once. The poller and the merge flow get the `Service` as their `Notifier` only when it is enabled (a nil interface otherwise). `Service.Run` starts beside the poller and stops when the context ends.
2. The poller, in `refresh`, after the snapshot is built and saved: `Poller.notify` collects the merged events of the pull requests this refresh settled as merged (from the previous snapshot, no extra call), the moved events of the rule moves (`SyncWrite.Moved`) and, when GitHub was fetched and `diffable` holds, `diffEvents(previous, new)`. One pass with a map by pull request id finds new pull requests and CI that turned failing. They go to `Notify` in one call.
3. `diffable` needs both snapshots to be a complete GitHub read: source state `ok` in both and no warnings in either. The first snapshot after a fresh install (state `pending`), one after a disconnect or a failed fetch, and one with a partial search are baselines: nothing is sent, so reconnecting never announces every pull request as new. A snapshot restored by `Poller.Load` is a valid previous one. A refresh that kept the version (`unchanged`) has no diff to send.
4. The merge flow, after the merge and its steps: `notifyMerged` sends `pr.merged` and one `ticket.moved` per transition that succeeded, in one call. A merge GitHub only queued sends nothing; the poller sends `pr.merged` when it is merged. `Retry` sends `ticket.moved` when the retry worked.
5. Dedupe: `pr.merged` events carry the key `pr.merged:<pull request id>`. `RecordMerge` does not change the pull request's stored state, so the next refresh still sees it leave the list and resolves it as merged; the key makes that second event a no-op. The `Service` remembers the newest 1024 keys. A restart between the merge and that refresh may send it twice.
6. `Service.Notify`: drops keys already seen, `Cap` keeps 10 per type plus a summary ("and N more", body names the type), then for each event `Recipients` resolves the app ids from the routes in memory (a read of an atomic pointer) and the last known receivers, cleans the title (no control characters, at most 200 characters, never empty) and the body (at most 4000), and puts one message per recipient on a queue of 256. A full queue drops the message and logs one warning with the count. `Notify` never blocks.
7. The worker sends one message at a time. On `429` with `Retry-After` it waits (at most 30 seconds) and tries once more; any other failure is logged at warn with the hub's code (`hub_type_not_accepted` at debug) and dropped, because HomeBase keeps messages for receivers that are not running.
8. Settings: `GET /api/notifications` gives `enabled` and the routes. `PUT /api/notifications` validates (schema, then `Routes.Validate` as `422 invalid_routes`), stores the key and swaps the in-memory routes. `GET /api/notifications/receivers` returns the cached hub list; the page filters it by `accepts`.
9. The page: the section shows "Main destination" (a select of the receivers, "(not running)" for a stopped one, "<id> (unavailable)" for a saved main that is not listed), then one row per type with Main, Custom or Off. Custom lists the apps that accept the type as checkboxes, plus saved ids that are gone, flagged "(unavailable)". With Main, when the main app is listed and does not accept the type, a hint says "<name> doesn't take <label> messages". A change is shown at once and saved as the whole set of routes (`useSaveNotifications`) 500 ms after the last change (`POLL_SAVE_MS`), as one `PUT /api/notifications`. At most one save runs: a change made meanwhile is saved once the running one settles, with the newest routes, and a change that still waits is sent when the section unmounts. The draft is kept until the save that carried the newest routes ends.

## Outside calls

- To the hub only, over loopback, through `netguard` (provider `HomeBase`, its own 4 request slot): one unfiltered `GET /receivers` at most every 30 seconds while someone asks (concurrent requests share one call, and a failure is not cached), and one `POST /messages` per message. No GitHub or Jira call is added, and no database read per event.
- The page asks `GET /api/notifications/receivers` when the section mounts and when its 30 second query goes stale on a new mount; it never polls and has no refetch interval.

## Rules and invariants

- Off by default and when the variables are wrong. With it off nothing is sent or queued, `GET /api/notifications` says `enabled: false` (with the routes), and the two other routes answer `409 homebase_disabled`.
- The token is only in the `Authorization` header of hub requests. The `Error` type keeps the status, the hub's `code` (only if it looks like a code) and `Retry-After`, never the hub's text, so an echoed token cannot reach a log or a response. A failing hub is `502 homebase_unreachable` with fixed words. The redacting log handler also drops any run of 43 base64url characters.
- `netguard.AllowHub` accepts only a loopback host with a port (`localhost`, `127.0.0.0/8`, `::1`) and opens exactly that `host:port` over `http`; the rest of loopback stays closed. The client does not follow redirects. Requests carry no `Origin`, `Sec-Fetch-Site` or cookie.
- Only `homebase` (through `netguard`) calls the hub. The poller and the merge flow know only the small `Notifier` interface; nil means off.
- Messages are never built from unvalidated markup: titles and bodies are plain text, links in `data` are built from the repository name and number (`PRURL`) or the Jira link of the snapshot.
- No N+1 work: the diff is one pass over the two lists with a map, the routes are an in-memory copy loaded once and replaced on `PUT`, and the receivers list is one cached call.
- Sending never blocks a refresh, a merge or a transition, and never fails them.

## Tests

- [server/internal/homebase/routes_test.go](../../server/internal/homebase/routes_test.go): `Validate`, `Recipients` (main, custom, off, dedupe, receivers known or not), `Cap`, title and body cleaning, `ParseEndpoint`, the event builders. [client_test.go](../../server/internal/homebase/client_test.go): bearer header, no browser headers, `202`, `429` with `Retry-After`, problem codes, no leak of what the hub echoes, no redirect. [service_test.go](../../server/internal/homebase/service_test.go): the cache TTL and one shared call, routes load and set, the queue (order, dedupe by key, cap, full queue), retry once on `429`, drop and log by code, stop on cancel.
- [server/internal/netguard/netguard_test.go](../../server/internal/netguard/netguard_test.go): `AllowHub` opens one address only and refuses anything but loopback with a port; its own concurrency slot.
- [server/internal/store/store_test.go](../../server/internal/store/store_test.go) `TestNotificationRoutesRoundTripAndStaySeparateFromSettings`.
- [server/internal/api/notifications_api_test.go](../../server/internal/api/notifications_api_test.go): disabled (`enabled: false`, `409`s, no hub call), round trip with absent ids kept, validation (`400` from the schema), the receivers cache, `502` without the hub's words, the token in no response, log or stored value, and the middleware chain.
- [server/internal/poller/notify_test.go](../../server/internal/poller/notify_test.go): baseline sends nothing, a new pull request and a CI failure send exactly their events once, restored snapshot, reconnect, merged and moved events, no notifier, `diffEvents` and `diffable` tables. [server/internal/merge/notify_test.go](../../server/internal/merge/notify_test.go): the merge, moved tickets, refusals and queued merges, retries, and one message for a merge the poller sees too. [server/cmd/prdash/hub_test.go](../../server/cmd/prdash/hub_test.go): `hubFromEnv`.
- [web/src/components/Settings/NotificationsSection.test.tsx](../../web/src/components/Settings/NotificationsSection.test.tsx): hidden when off, receivers listed once, saving the main, an unavailable main, mode switching, Custom checkboxes, gone apps, the "doesn't take" hint, errors, no polling, a debounced save (two quick changes are one request) and one save at a time.
