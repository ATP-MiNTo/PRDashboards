# Security middleware

Status: Built. PRD: [PRD.md](../PRD.md). Spec: [TECH_SPEC.md](../TECH_SPEC.md) sections 8.1 to 8.5. Related: [github-tokens.md](github-tokens.md), [review-actions.md](review-actions.md), [app-shell.md](app-shell.md), [storage.md](storage.md), [auth.md](auth.md).

## Purpose

Treats the browser as a remote client. Every request passes one middleware chain before it reaches
a handler, and every response carries the same security headers. Launch tokens and session cookies
are how the browser proves it was started by the person who ran the binary.

Differences from the spec:

- Sessions are persisted in SQLite (hashed ids) behind an in-memory cache, and
  `POST /api/sessions/revoke-all` ends them all ([storage.md](storage.md)).
- The cookie signing key is the secrets item `session.key` (32 random bytes). An older
  `<data-dir>/session.key` file is imported once and deleted.
- Two routes are reachable without a session: the static pages and `GET /oauth/{provider}/callback`
  (cookie-less by design, see [auth.md](auth.md)). `GET /oauth/{provider}/start` is protected.
- The session cookie has no `Secure` flag. The app is served over plain `http` on loopback, and a
  `Secure` cookie is not sent back on `http://127.0.0.1`. `HttpOnly` and `SameSite=Strict` stay.
- `GET /events` (server-sent events, [poller.md](poller.md)) is guarded like `/api/*`: the same chain runs, so it needs a session. It sets `Cache-Control: no-store` and the hub sets a write deadline per write.

## Data model

- `prd_session` cookie: `base64url(sessionID) + "." + base64url(HMAC-SHA256(key, sessionID))`.
  Session id is 32 random bytes. `HttpOnly`, `SameSite=Strict`, `Path=/`, `Max-Age` is the sliding lifetime of 30 days, cut to the time left of the absolute lifetime.
- Session record (SQLite `sessions` table, cached in memory): key is `sha256(sessionID)`, value is
  `created`, `lastIssued`, `expires`. The cookie is sent again when `lastIssued` is older than 24 h, and `expires` slides to
  30 days from the last issue, never past `created` + 14 days. A session is rejected and deleted 14 days after its creation however often it is used
  (`auth.MaxSessionAge`). `Load` drops rows older than that and clamps the others.
- CSRF token: `base64url(HMAC-SHA256(key, "csrf:" + sessionID))`. Returned by `GET /api/session`,
  sent back as `X-PRD-CSRF` on every non-GET request.
- Launch token: 32 random bytes, base64url. Valid for 2 minutes, single use. The newest token is
  in `<data-dir>/launch.token` (mode 0600, written through a temporary file and a rename) as JSON
  `{"port":N,"token":"..."}`.
- Problem body: `{type, title, status, code, detail?}` with content type
  `application/problem+json`.

| Status | Code | Raised by |
| --- | --- | --- |
| 421 | `misdirected_host` | Host not `127.0.0.1:<port>` or `localhost:<port>` |
| 405 | `cors_not_allowed` | any `OPTIONS` request |
| 403 | `cross_site` | `Sec-Fetch-Site` present and not `same-origin` on `/api/*`; also absent on `GET /api/session`, which returns the CSRF token |
| 403 | `bad_origin` | non-GET `/api/*` with an `Origin` outside the allowlist |
| 429 | `rate_limited` | token bucket empty (`Retry-After` in seconds) |
| 401 | `unauthenticated` | no valid session cookie on `/api/*` |
| 403 | `bad_csrf` | `X-PRD-CSRF` missing or wrong on a non-GET |
| 415 | `unsupported_media_type` | write with a body whose type is not `application/json` |
| 413 | `body_too_large` | body over 64 KiB |
| 400 | `invalid_request` | a `GET` or `HEAD` that carries a body |
| 400 | `invalid_body` | not one JSON value, or fails the OpenAPI schema (unknown fields included) |
| 400 | `invalid_request` | a GET that fails the OpenAPI schema |
| 404 | `not_found` | unknown `/api/*` path, after authentication |
| 500 | `internal_error` | handler error or panic, details only in the log |
| 401 | `invalid_launch_token` | `POST /api/session` with an unknown, expired or spent token |
| 400 | `invalid_oauth_state` | `POST /api/oauth/complete` with an unknown, spent, expired or foreign state |
| 502 | `oauth_exchange_failed`, `upstream_error` | provider rejected the code, or could not be reached |
| 422 | `invalid_token`, `insufficient_scopes`, `unknown_site` | PAT rejected or short of scopes, site not reachable with the account |
| 403 | `org_blocked` | PAT validation hit an SSO-enforcing organization |
| 409 | `token_limit`, `token_duplicate`, `token_name_taken` | adding or renaming a GitHub token: 10 are connected, the same token string is stored, or another token has the name ([github-tokens.md](github-tokens.md)) |
| 409 | `not_connected`, `provider_not_configured` | account operation without a connection, or without client credentials |
| 409 | `not_open`, `head_moved`, `not_draft`, `own_pull_request` | review action refused from fresh GitHub data ([review-actions.md](review-actions.md)) |
| 422 | `body_required`, `review_rejected` | request changes without a text, or GitHub refused the review |
| 409 | `homebase_disabled` | `PUT /api/notifications` or `GET /api/notifications/receivers` while HomeBase notifications are off ([homebase-notifications.md](homebase-notifications.md)) |
| 422 | `invalid_routes` | the notification routes fail the shape check after the schema |
| 502 | `homebase_unreachable` | the HomeBase hub did not answer the receivers request; the detail is fixed text, never the hub's |
| 403 | `missing_permission` | the token lacks a GitHub permission on the repository (a review needs `pull_requests: write`); the detail names the token and the repository and says a fine-grained token works for one owner only |

## Code map

Server:

- [server/internal/api/mw/problem.go](../../server/internal/api/mw/problem.go): problem writer, problem codes, `Protected` (includes `/oauth/{provider}/start`, excludes the callback), `Chain`.
- [server/internal/api/mw/guards.go](../../server/internal/api/mw/guards.go): `HostAllowlist`, `NoCORS`, `SameOrigin` (Sec-Fetch-Site and Origin).
- [server/internal/api/mw/ratelimit.go](../../server/internal/api/mw/ratelimit.go): token buckets, 30 writes per minute per session, 120 rule previews per minute per session and 10 failed launches per minute for session creation, with idle buckets swept.
- [server/internal/api/mw/session.go](../../server/internal/api/mw/session.go): `Identify`, `RequireSession`, `RequireCSRF`.
- [server/internal/api/mw/body.go](../../server/internal/api/mw/body.go): content type, size, single JSON value, OpenAPI request validation (`kin-openapi`, with the spec embedded by the generator).
- [server/internal/api/mw/headers.go](../../server/internal/api/mw/headers.go): `CSP`, `LoadScriptHashes`, `SecurityHeaders`.
- [server/internal/api/handlers_homebase.go](../../server/internal/api/handlers_homebase.go): `POST /homebase/open`, mounted in `New` on the mux only when `Config.HomeBaseToken` is set; the token is the HMAC key and is never logged, stored or returned.
- [server/internal/api/mw/observe.go](../../server/internal/api/mw/observe.go): `AccessLog` and `Recover`.
- [server/internal/api/server.go](../../server/internal/api/server.go): `New` assembles the chain, and the `CreateSession` and `GetSession` handlers.
- [server/internal/auth/launch.go](../../server/internal/auth/launch.go): `Launcher` (issue, rotate, consume, remove, `ReadLaunchFile`).
- [server/internal/auth/session.go](../../server/internal/auth/session.go): `Sessions` (write-through cache over the store, `Load`, `RevokeAll`, `ExpiredCookie`), cookie and CSRF helpers, `LoadOrCreateKey`.
- [server/internal/logging/redact.go](../../server/internal/logging/redact.go): redacting `slog` handler.
- [api/openapi.yaml](../../api/openapi.yaml): contract. Generated Go code is in `server/internal/api/gen`, TS types in `web/src/api/schema.d.ts`.

Web:

- [web/src/api/client.ts](../../web/src/api/client.ts): typed fetch client, always `credentials: 'same-origin'`, sends `X-PRD-CSRF` on non-GET.
- [web/scripts/csp-hashes.mjs](../../web/scripts/csp-hashes.mjs): writes `csp.json` with the hashes of inline scripts after the build, and fails the build on inline styles.

## Key flows

1. Every request: `AccessLog` > `Recover` > `SecurityHeaders` > `HostAllowlist` > `NoCORS` >
   `SameOrigin` > `Identify` > `RateLimit` > `RequireSession` > `RequireCSRF` > `Validate` > router.
   `SecurityHeaders` runs before any check, so rejections carry the headers too.
2. `Identify` reads `prd_session`, verifies the HMAC in constant time and looks the id hash up. A
   valid session goes into the request context and the cookie is sent again when older than 24 h.
   It never rejects.
3. `RateLimit` applies to non-GET `/api/*`. The key is the session, or one shared bucket without a
   session. `POST /api/session` uses its own bucket of 10, which only failed launches spend: the
   middleware refuses while the bucket is empty and the handler spends a token when `Consume`
   rejects the token (`mw.ChargeLaunchFailure`). Successful launches cost nothing. The two rule
   preview endpoints (`POST /api/rules/preview` and `/api/rules/previews`) are read-only
   computations over cached data with no outside call, so they do not spend the write bucket of 30
   per minute: they have a separate bucket of 120 per minute per session, and still pass Host,
   Sec-Fetch-Site, Origin, session, CSRF, body size and schema checks. A bucket idle for a full
   minute (a full bucket again) is dropped, swept at most once a minute while requests arrive, so
   the maps do not grow with sessions that went away.
4. `Validate` rejects a `GET` or `HEAD` with a body (`400 invalid_request`), reads write bodies and the
   body it hands to the schema check through a 64 KiB `MaxBytesReader`, requires a single JSON value, then runs
   `openapi3filter.ValidateRequest`. Paths missing from the spec pass to the router, which answers
   `404 not_found`. A write without a body skips the content type and JSON checks, and the schema
   still rejects it when the body is required.
5. Launch: `Launcher.Consume` compares the presented token with the live tokens in constant time,
   spends it and issues a new one. `CreateSession` then calls `Sessions.Create` and sets the cookie.
6. Startup refuses to run when the data dir is group- or world-writable, or when `session.key`,
   `secrets.enc`, `vault.enc` or `data.db` is accessible to group or others, and the lock is taken before the
   port is bound (see [app-shell.md](app-shell.md)).
7. `POST /api/sessions/revoke-all` clears the cache, deletes every session row and answers `204`
   with an expired cookie.

8. `POST /homebase/open` is the one non-browser endpoint. It exists only when the hub variables are valid (`HOMEBASE_HUB_TOKEN` of at least 32 base64url characters, and a hub address `hubFromEnv` accepted), otherwise it is an unknown path. It is not on the `Protected` surface, so the session, CSRF, `SameOrigin`, rate limit and schema steps do not apply, and its handler does its own checks in this order: `HostAllowlist` and `NoCORS` of the chain (a wrong Host is `421`, `OPTIONS` is `405`), method `POST` only (`405` with `Allow`), `403 not_a_browser_endpoint` for any `Origin` or `Sec-Fetch-Site` header (a browser sends one on every cross-site or same-site `POST`), content type `application/json` (`415`), a body of at most 1 KiB (`413`), the HMAC-SHA256 signature of `<timestamp>.<raw body>` keyed with the hub token, compared with `hmac.Equal`, and a timestamp within 5 minutes either way (`401 homebase_unauthenticated`, no detail), a JSON object body (`400`), and a bucket of 5 links refilled one per 12 seconds (`429`, spent only by signed requests). It returns `Cache-Control: no-store`. See [auth.md](auth.md) for the link.

## Outside calls

None from the middleware. The desktop shell makes one kind of call, the signed update check ([desktop-app.md](desktop-app.md), [updates.md](updates.md)).

## Rules and invariants

- The desktop shell ([desktop-app.md](desktop-app.md)) adds no route and no way in for the page. The window loads only the app's own origin; any other http or https address goes to the system browser (a sign-in may follow the provider's https pages until it is back on the origin), and other schemes are refused. `target=_blank` links open in the system browser and never in a new window. The page has no Tauri IPC (no capabilities, no `withGlobalTauri`). The only call the shell makes is the update check and download from this repository's GitHub Releases, and nothing is installed unless the signature matches the public key built into the app. The shell keeps the HomeBase hub token in memory and gives it to the sidecar only.
- No `Access-Control-*` header is ever sent. `OPTIONS` is always `405`.
- `POST /homebase/open` is the only route outside the session and CSRF checks that does more than redirect or serve a static file. It answers only a request signed with the per-run hub token, refuses browser requests, and never puts a launch token in a log; under `HOMEBASE=1` the launch URL is also kept out of stderr.
- The Host allowlist and the Origin allowlist come from the bound port and are exactly
  `127.0.0.1:<port>` and `localhost:<port>`.
- Every request schema in `api/openapi.yaml` sets `additionalProperties: false`. A test fails
  otherwise, because the generated strict handler does not reject unknown fields itself.
- History is written only by the server (a merge, the poller, the import); no API creates or edits an entry. Titles are stored and shown and never logged. The CSV export is built in the browser: a cell that begins with `=`, `+`, `-`, `@`, a tab or a carriage return gets a single-quote prefix, and quotes, commas and newlines are escaped as RFC 4180 ([history.md](history.md)). The download is a Blob, so the CSP is unchanged.
- Tokens, cookies, CSRF values, codes and states never reach logs. The redacting handler drops
  attributes named `authorization`, `cookie`, `set-cookie`, `x-prd-csrf`, `token`, `launch_token`,
  `session`, `code`, `state`, `secret` and `password` (case-insensitive), and, under any other key, in the message, in string values and in the text of errors (and of the panic value), replaces GitHub tokens (`ghp_`, `gho_`, `ghu_`, `ghs_`, `ghr_`, `github_pat_`), JWT-shaped strings (`eyJ...` three dot-separated base64url segments) and any run of exactly 43
  base64url characters. 64-character hex digests and SHAs are kept. The request log has method, path without the query,
  status and duration only. Bodies are never logged. The launch URL is printed to stderr with
  `--no-browser` and is never passed to `slog`.
- Launch tokens are compared with `subtle.ConstantTimeCompare` against every live token, without
  an early exit. Sessions and CSRF tokens are compared with `hmac.Equal`.
- The CSP is exactly the one in TECH_SPEC 8.5. Script hashes come from `csp.json` in the embedded
  web build, and a missing or malformed file leaves `script-src 'self'`. Entries that are not
  `'sha256-...'` sources are dropped. `csp.json` is never served.
- `Cache-Control: no-store` is set on `/api/*` and `/events`.
- Static pages must not use inline styles or inline event handlers. `style-src 'self'` blocks them,
  and `csp-hashes.mjs` fails the web build when it finds a `<style>` block or a `style` attribute.
- `homebase` is the fourth package allowed to make outbound calls, next to `github`, `jira` and `auth`, and it also goes through `netguard`. It talks only to the HomeBase notification hub: `Guard.AllowHub` opens exactly the one `host:port` of `HOMEBASE_HUB_URL` over plain `http`, only when that is loopback (`localhost`, `127.0.0.0/8`, `::1`) with a port, and the rest of loopback stays closed (the provider `HomeBase` has its own 4 request slot). The address and the token are read once in `run`, never elsewhere. The hub token is in memory only: not in SQLite, logs, API responses or the browser, and a hub's error text is never kept or passed on (`homebase.Error` holds a status, a code and `Retry-After`). Hub requests carry no `Origin` or `Sec-Fetch-Site` and are never redirected. The notification routes pass the whole chain above like every other `/api` route ([homebase-notifications.md](homebase-notifications.md)).
- The update routes (`GET /api/update`, `POST /api/update/check`, `POST /api/update/install`, `PUT /api/update/pause`) pass the whole chain like every other `/api` route; [update_api_test.go](../../server/internal/api/update_api_test.go) `TestUpdateRoutesPassTheWholeMiddlewareStack` runs each through no session, cross-site, a wrong host, a missing CSRF value and a foreign Origin. They are not proxies and make no outside call: they only change in-memory state and write one JSON line to the desktop shell ([updates.md](updates.md)). An install is refused while a merge, a transition or a refresh runs, and the text of a refusal is ours. In `--desktop` mode the stdout protocol carries the launch URL with its token only to the parent process (the shell), never to a log or stderr, and stdout carries nothing else; the shell's stdin lines are size-limited (1 MiB), parsed as data, never logged, and the secrets backend never prompts on stdin ([app-shell.md](app-shell.md)).
- Outbound calls ignore `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY`: the `netguard` transport has no proxy, so provider calls and their tokens never go through an environment-configured proxy.
- On Windows, startup also refuses a data dir or secret file whose DACL grants access to anyone but the current user, SYSTEM and Administrators (`checkPathACL` in `server/cmd/prdash/acl_windows.go`; the message names the accounts, resolved with `LookupAccount` to `DOMAIN\name` such as `BUILTIN\Users`, and the `icacls` command to run). The check stays strict: it does not allow `Users`, `Authenticated Users` or `CREATOR OWNER`, and the app never changes the ACL of a directory itself. A data dir under the user profile inherits only the user, SYSTEM and Administrators, so the default `~\.prdashboards` passes; a data dir on another drive (`--data-dir D:\prdash`) can inherit more and is refused with the fix. Other platforms keep the mode checks.
- Links from providers shown in the UI go through `safeLink(raw, kind)`: `github` accepts only `https://github.com`, `jira` only `https` hosts ending in `.atlassian.net`, both without credentials or a port.
- `scripts/start.sh` and `start.cmd` refuse a `VERSION` that is not `MAJOR.MINOR.PATCH` before it reaches the linker flags.
- `go.mod` pins every dependency to an exact version. `oapi-codegen` is a `tool` directive.
- `SameSite=Strict` is why the OAuth callback cannot carry the cookie. It redirects to a static
  page that completes the flow with a protected `POST` ([auth.md](auth.md)). Do not add a session
  requirement to the callback, and do not add any other cookie-less route that takes input.
- `TestProtectedSurface` lists which paths are protected, so a new route has to be classified. It includes `/api/github/pat`, `/api/github/tokens`, `/api/github/tokens/{id}` and `/api/github/tokens/{id}/check`.
- The token routes (`PUT /api/github/pat`, `POST /api/github/tokens`, `PUT` and `DELETE /api/github/tokens/{id}`, `POST /api/github/tokens/{id}/check`) pass the whole chain: [tokens_api_test.go](../../server/internal/api/tokens_api_test.go) `TestTokenRoutesPassTheWholeMiddlewareStack` runs each through the wrong host, cross-site, no or forged session, a missing or wrong CSRF value, a foreign or missing Origin, CORS preflight, a wrong content type, an oversized body, unknown fields and a wrong shape. The `{id}` must match `^[0-9a-f]{8}$` (schema), no body or response carries a token value, and a write to the list takes `tokenMu` ([github-tokens.md](github-tokens.md)).
- The write endpoints `POST /api/prs/{id}/approve`, `/request-changes` and `/ready` pass the whole chain like the merge (session, CSRF, Origin, Sec-Fetch-Site, Host, rate limit, 64 KiB body, schema with `additionalProperties: false` and a hex `expectedHeadSha`), then re-check the pull request on GitHub (open, draft, head SHA, not opened by the viewer) before one write with the token of the pull request's repository through `github` and `netguard`. They are not proxies: each sends one fixed GitHub call built from validated parts ([review-actions.md](review-actions.md)). The browser disabling Merge and Ready for a read-only repository (`SnapshotRepo.viewerPermission`) is a convenience only: the server never trusts it, re-checks on fresh data, and GitHub itself refuses a write the account or token may not do.

## Tests

- [server/internal/api/api_test.go](../../server/internal/api/api_test.go): every check in the chain with a passing and a failing case (Host, OPTIONS, Sec-Fetch-Site, Origin, session, CSRF, content type, body size, invalid and unknown fields, rate limits and `Retry-After`), launch flow, cookie attributes, sliding re-issue, security headers on API, static and error responses, log hygiene, and the `additionalProperties` rule.
- [server/internal/api/homebase_open_test.go](../../server/internal/api/homebase_open_test.go): every check of `POST /homebase/open` with a passing and a failing case, and that neither the hub token, the signature nor the issued token appears in a response or in the log; [hub_test.go](../../server/cmd/prdash/hub_test.go) `TestHomeBaseStartKeepsTheLaunchURLQuietAndServesOpen` and `TestNoHubNoOpenRoute`.
- [server/internal/api/update_api_test.go](../../server/internal/api/update_api_test.go): the update routes through the whole chain; [desktop_test.go](../../server/cmd/prdash/desktop_test.go): stdout carries only protocol lines and the launch token is not in the log.
- [server/internal/api/static_test.go](../../server/internal/api/static_test.go): static serving.
- [server/internal/api/mw/mw_test.go](../../server/internal/api/mw/mw_test.go): chain order, panic recovery, access log, CSP and `csp.json` loading, rate limit rounding, the separate preview bucket, validator pass-through; [ratelimit_internal_test.go](../../server/internal/api/mw/ratelimit_internal_test.go): eviction of idle buckets.
- [server/internal/auth/launch_test.go](../../server/internal/auth/launch_test.go) and [session_test.go](../../server/internal/auth/session_test.go): single use, expiry, previous token, rotation, JSON launch file, forged cookies, key in the secrets store, legacy key import, revoke all.
- [server/internal/logging/redact_test.go](../../server/internal/logging/redact_test.go): redaction of every listed key, groups and `With`, tokens inside text and error values, and the strings that must stay as they are.
- [server/cmd/prdash/main_test.go](../../server/cmd/prdash/main_test.go): data dir modes, private file refusal, lock contention, bind address. [acl_test.go](../../server/cmd/prdash/acl_test.go) tests the DACL decision, and `acl_windows_test.go` (Windows only) the real check, including that the refusal names the other accounts.
- [server/internal/api/mw/mw_test.go](../../server/internal/api/mw/mw_test.go) `TestProtectedSurface` and [oauth_api_test.go](../../server/internal/api/oauth_api_test.go): the cookie-less callback, start protection and the complete step.
- [e2e/github.spec.ts](../../e2e/github.spec.ts): the cross-site callback in a real browser.
- [server/internal/api/review_api_test.go](../../server/internal/api/review_api_test.go) `TestReviewEndpointsAreGuardedLikeTheMerge` (session, CSRF, Origin, Sec-Fetch-Site, Host, content type, size, one JSON value) and [e2e/review.spec.ts](../../e2e/review.spec.ts).
- [server/internal/api/notifications_api_test.go](../../server/internal/api/notifications_api_test.go) `TestHubTokenNeverReachesAResponseOrALog` and `TestNotificationRoutesPassTheWholeMiddlewareStack`; [netguard_test.go](../../server/internal/netguard/netguard_test.go) `TestAllowHub*`.
- [web/src/api/client.test.ts](../../web/src/api/client.test.ts) and [web/scripts/csp-hashes.test.ts](../../web/scripts/csp-hashes.test.ts).
