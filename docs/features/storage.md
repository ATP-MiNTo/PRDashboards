# Storage and secrets

Status: Built. PRD: [PRD.md](../PRD.md). Spec: [TECH_SPEC.md](../TECH_SPEC.md) sections 6.1 and 6.2. Related: [auth.md](auth.md), [github-tokens.md](github-tokens.md), [security.md](security.md), [app-shell.md](app-shell.md).

## Purpose

Keeps everything the app remembers: secrets (tokens, OAuth client credentials, the cookie signing
key) in an encrypted vault file whose key is in the OS keychain (or a passphrase-protected file), and everything else in one SQLite file. Milestone 2
adds the secrets store, the database with all tables of TECH_SPEC 6.2, persisted sessions, global
settings and "sign out all browsers".

Differences from the spec:

- No writer goroutine. The single writer is a connection pool limited to one connection (see
  Rules). The effect is the same: one write at a time.
- Without a keychain and without a terminal the binary exits with a message instead of "starting
  locked", because a locked app can do nothing useful.
- `settings`, `sessions`, `oauth_states`, `schema_migrations` and, since the poller, `repos`,
  `repo_branch_rules`, `prs`, `ticket_links` and `snapshot` have code on them
  ([poller.md](poller.md), [ticket-linking.md](ticket-linking.md)). The other tables are created
  now and used by later milestones.

## Data model

Secrets, kept in `vault.enc` (or the same names in `secrets.enc`):

| Item | Content |
| --- | --- |
| `session.key` | 32 random bytes, HMAC key of the session cookie and CSRF token |
| `github.oauth.client`, `atlassian.oauth.client` | JSON `{clientId, clientSecret}`, and `appSlug` (GitHub App URL name, optional) for GitHub |
| `github.tokens` | JSON array, at most 10 entries, primary first: `{id, name, token, method (app, pat, or legacy oauth), fineGrained, login, warning, refreshToken, expiresAt, needsReconnect}`. Without `expiresAt` the token does not expire. See [github-tokens.md](github-tokens.md) |
| `github.token` | Legacy, before several tokens: one object without `id` and `name`. The first read of the list (and the start) moves it into `github.tokens` and deletes it |
| `atlassian.token` | JSON `{accessToken, refreshToken, expiresAt, sites, needsReconnect}` |

Keychain, service `prdashboards`: one item, `vault.key`, 32 random bytes (base64 as every keychain
value). Nothing else is stored there. The reason is a size limit: go-keyring on macOS fails with
`data passed to Set was too big` when its `security -i` command exceeds 4096 bytes, which is
about 3000 characters of value, and the Atlassian token (access JWT, refresh token, sites) is
larger. `Keychain.Set` itself refuses values over 2048 base64 characters with `ErrTooLarge`.

`vault.enc`: header `PRDV`, version, 12-byte nonce, then the AES-256-GCM ciphertext of the same
JSON map, sealed with the raw `vault.key`, no KDF. The header is the additional data. A fresh
nonce on every write. The magic differs from `secrets.enc`, so neither file opens as the other.

`secrets.enc`: header `PRDS`, version, KDF time, memory (KiB) and threads, 16-byte salt, 12-byte
nonce, then the AES-256-GCM ciphertext of a JSON map. The whole header is the additional data.
Argon2id with time 3, 64 MiB, 4 threads, 32-byte key. A fresh salt and nonce on every write.

SQLite (`<data-dir>/data.db`, [migration 0001](../../server/internal/store/migrations/0001_init.sql); [migration 0002](../../server/internal/store/migrations/0002_merge.sql) adds the `idempotency` table, `pending_retries.pr_id` and `to_status`, and `activity.summary`, see [merge-and-transition.md](merge-and-transition.md); [migration 0004](../../server/internal/store/migrations/0004_approvals.sql) adds `repos.approvals_required` (1 to 10, default 1), see [review-actions.md](review-actions.md); [migration 0005](../../server/internal/store/migrations/0005_repo_prefs.sql) adds `repos.method_inherit` (the repository follows the default method; new repositories start with it) and `repos.delete_branch` (`default`, `yes` or `no`), see [merge-method.md](merge-method.md) and [settings.md](settings.md); [migration 0007](../../server/internal/store/migrations/0007_approvals_zero.sql) rebuilds `repos` (SQLite cannot change a CHECK or a DEFAULT in place) so `approvals_required` is 0 to 10 with a default of 0, and turns the stored 1, which was only ever the default, into 0. Foreign keys are on inside the migration transaction, so it defers them to the commit (`PRAGMA defer_foreign_keys`) for the references from `prs`, and puts the `repo_branch_rules` rows, which the `DROP` would cascade away, back from a temporary copy; [migration 0006](../../server/internal/store/migrations/0006_rule_mode_default.sql) lets `sync_rules.mode` be `default` (a rule that follows `multiPrTickets`) by rebuilding `sync_rules` and `rule_firings` with their rows, see [status-sync-rules.md](status-sync-rules.md); [migration 0009](../../server/internal/store/migrations/0009_prune_index.sql) adds the index `prs_state_merged (state, merged_at)` used by `SyncState` and the pruning; [migration 0010](../../server/internal/store/migrations/0010_pr_notes.sql) adds `pr_notes` (private notes on pull requests, deleted when the pull request is merged or closed), see [notes.md](notes.md); [migration 0011](../../server/internal/store/migrations/0011_history.sql) adds `pr_history` and `pr_history_tickets` (merged pull requests, kept forever, written only by the server), see [history.md](history.md); [migration 0012](../../server/internal/store/migrations/0012_indexes.sql) adds the indexes `pending_retries_pr_ticket (pr_id, ticket_key)` for the retry lookup of the history read, `rule_firings_fired_at (fired_at)` and `prs_state_seen (state, last_seen_at)` for the pruning in the refresh transaction):
`schema_migrations`, `settings`, `repos`, `repo_branch_rules`, `prs`, `ticket_links`, `sync_rules`,
`rule_firings`, `activity`, `pending_retries`, `snapshot`, `pr_notes`, `pr_history`, `pr_history_tickets`, `sessions` (hashed id, created, last
issued, expires) and `oauth_states` (hashed state, provider, session key, expiry; [migration 0008](../../server/internal/store/migrations/0008_drop_oauth_verifier.sql) dropped the verifier column).
All tables are `STRICT`. Times are Unix seconds.

Retention: when `Refresh.Prune` is set, `SaveRefresh` ends its transaction with three set-based deletes (`prune`, `store.Retention`, 90 days). The poller sets it on the first refresh after a start and then at most once a day (`poller.PruneEvery`, by the injected clock, counted from the last successful prune), not on every refresh. It drops merged pull requests (by `merged_at`) and closed ones (by `last_seen_at`, the last time they were seen open) older than that, and their `ticket_links` with them (`ON DELETE CASCADE`), except those with a ticket that still has an open pull request, which a mode All rule needs. It drops `activity` rows older than 90 days, and `rule_firings` older than 90 days whose ticket no pull request links to any more (a firing of a linked ticket is what stops the rule from firing again, so it stays). A test reads `EXPLAIN QUERY PLAN` of the `SyncState` merged query and checks that it searches `prs` through the state index. The prune never touches `pr_history` or `pr_history_tickets`, which are kept forever.

Settings (`GET/PUT /api/settings`, schema `Settings` in [api/openapi.yaml](../../api/openapi.yaml)):
`polling {githubSec, jiraSec}` (each a multiple of 15 from 30 to 3600; the five values older versions offered are still valid), `theme`,
`defaultMethodForNewRepos`, `deleteBranchAfterMerge`, `multiPrTickets` (`all` or `any`, default `all`, also for installs that never wrote it), `jiraSiteId` (nullable), `excludedStatuses`
(array of up to 50 status names, default `["Done"]`, also for installs that never wrote it). Stored as typed JSON
values per key in one transaction. The key `history.import` holds the status of the last history import as JSON ([history.md](history.md)); it is not part of `Settings`. The key `notifications.routes` holds the HomeBase notification routes as JSON (`{"main": string|null, "types": {"pr.merged": {"mode", "to"}, ...}}`); it is not part of `Settings` either, has no migration (a missing key is the default: no main, every type in mode `main`), is read once at start and replaced by `PUT /api/notifications` ([homebase-notifications.md](homebase-notifications.md)). The hub token is never stored. The key `update.paused_at_version` holds the app version at which the automatic update checks were paused, as a plain string; the key is absent when not paused. It is not part of `Settings`, is read once at start (a stored version that differs from the running one is deleted, so the pause ends with the next installed update) and written by `PUT /api/update/pause` ([updates.md](updates.md)).

## Code map

Server:

- [server/internal/secrets/secrets.go](../../server/internal/secrets/secrets.go): `Store`, `ErrNotFound`, item name constants, `Memory`.
- [server/internal/secrets/keychain.go](../../server/internal/secrets/keychain.go): `Keychain` over go-keyring, `Probe`, `ErrTooLarge`. Values are base64 so binary keys survive every backend. `kr` is the seam tests replace to model the macOS size limit.
- [server/internal/fsutil/rename.go](../../server/internal/fsutil/rename.go): `Rename`, with the Windows retry in `rename_windows.go`. It lives in its own package because `auth` imports `secrets`, so `secrets` cannot import `auth`.
- [server/internal/secrets/file.go](../../server/internal/secrets/file.go): `File` with a codec (passphrase plus Argon2id, or raw key), `OpenFile`, `OpenVault`, the batch `setMany`, `writeAtomic`, and the errors `ErrWrongPassphrase`, `ErrNotSecretsFile`, `ErrWrongVaultKey`, `ErrNotVaultFile`.
- [server/internal/secrets/vault.go](../../server/internal/secrets/vault.go): `openKeychainVault` (key from the keychain, create or open `vault.enc`) and `migrateLegacy`.
- [server/internal/secrets/open.go](../../server/internal/secrets/open.go): `Open` (choose the backend), `VaultFileName`, `VaultKeyName`, `Prompter`, `TerminalPrompter`, `ErrNoTerminal`.
- [server/internal/store/store.go](../../server/internal/store/store.go): `Open`, `Write` (the one write transaction), `Close`.
- [server/internal/store/migrate.go](../../server/internal/store/migrate.go): embedded numbered migrations, applied in order, each in a transaction.
- [server/internal/store/repos.go](../../server/internal/store/repos.go) and [merges.go](../../server/internal/store/merges.go): repo settings, `RecordMerge` and the retry, activity and idempotency queries.
- [server/internal/store/refresh.go](../../server/internal/store/refresh.go): `SaveRefresh` (one transaction for repos, PRs, links, resolutions and the snapshot), snapshot load and save, user links.
- [server/internal/store/notes.go](../../server/internal/store/notes.go): `Notes`, `SetNote`, `ImportNotes` ([notes.md](notes.md)).
- [server/internal/store/settings.go](../../server/internal/store/settings.go): `Settings`, defaults, `GetSettings`, `PutSettings`, and `NotificationRoutes` and `SaveNotificationRoutes` (raw JSON of the key `notifications.routes`), and `UpdatePausedVersion` and `SaveUpdatePausedVersion` (the key `update.paused_at_version`; an empty version deletes it).
- [server/internal/store/sessions.go](../../server/internal/store/sessions.go): session rows and `oauth_states` (`InsertOAuthState`, `ConsumeOAuthState`).
- [server/internal/auth/session.go](../../server/internal/auth/session.go): `Sessions` (write-through cache), `Load`, `RevokeAll`, `LoadOrCreateKey`.
- [server/internal/api/handlers_settings.go](../../server/internal/api/handlers_settings.go): `GetSettings`, `PutSettings`, `RevokeAllSessions`.
- [server/cmd/prdash/run.go](../../server/cmd/prdash/run.go) and [datadir.go](../../server/cmd/prdash/datadir.go): wiring and `checkPrivateFiles`.

## Key flows

1. Start: `prepareDataDir`, lock, `checkPrivateFiles` (refuses a `session.key`, `secrets.enc`,
   `vault.enc` or `data.db` that group or others can access, with the `chmod 600 <path>` to run), then
   `secrets.Open`.
2. `secrets.Open`: probe the keychain (set, get and delete a probe item). On success read
   `vault.key` (one Get). Missing and no `vault.enc`: create 32 random bytes and store them. Missing
   but `vault.enc` exists: fail with `ErrVaultKeyMissing`, the file is left alone. A key that is not
   32 bytes, a wrong key or a damaged vault fail too, and the vault is never recreated over an
   unreadable file. Then open or create `vault.enc` with the key and migrate (below); the backend
   is `keychain`. Else, with `secrets.enc` present ask for the passphrase (3 attempts), without it ask twice and create
   it (minimum 8 characters). No terminal: `ErrNoTerminal`, the binary prints how to run it from a
   terminal and exits 1.
   Migration, once: for each of the five item names, one Get from the keychain. Items the vault
   lacks are copied into it with one vault write. Only after that write succeeds are the keychain
   copies deleted (an item already in the vault just has its keychain copy deleted). A failed
   delete is logged as a warning and does not stop the start. The log names the items, never
   values.
3. `store.Open` creates `data.db` with mode 0600, opens the writer and the reader pool and runs
   pending migrations.
4. `LoadOrCreateKey`: use the `session.key` item. When a legacy `<data-dir>/session.key` file
   exists and the item does not, import it, then delete the file. When both exist the stored key
   wins and the file is deleted.
5. `Sessions.Load` reads unexpired sessions into the cache, skipping those created more than 14 days ago. `Create`, the sliding re-issue and
   `Delete` write through to SQLite. A failed write is logged and the cache stays authoritative
   for the running process.
6. `POST /api/sessions/revoke-all`: clear the cache, `DELETE FROM sessions`, answer `204` with an
   expired `prd_session` cookie. The next request needs a new launch URL.
7. `PUT /api/settings`: validate against the schema, then write all keys in one transaction.

## Outside calls

None. The keychain is a local call to the OS.

## Rules and invariants

- One writer. `Store.Write` uses a pool with `MaxOpenConns(1)` and `_txlock=immediate`, so a write
  transaction never overlaps another and never upgrades from a read lock. Reads use a second pool
  opened with `query_only(1)`. Multi-row changes happen inside one `Write` call.
- Pragmas on every connection: `journal_mode(WAL)`, `foreign_keys(1)`, `busy_timeout(5000)`.
- Secrets never go to SQLite, logs or API responses. The PKCE verifier of a pending flow is
  never written to SQLite: `auth.OAuth` keeps it in a mutex-guarded map keyed by the hash of the state,
  spent once and swept after 10 minutes, so a restart cancels pending flows.
- Session ids and OAuth states are stored as SHA-256 hashes. `ConsumeOAuthState` is one
  `DELETE ... RETURNING`, so a state works once, and only for its session and provider.
- `vault.enc` and `secrets.enc` are written to a temporary file in the same directory, synced
  (`fsync`) and renamed over the old one, mode 0600. One write per `Set`, `Delete` or batch, rolled
  back in memory when it fails. The rename goes through `fsutil.Rename`, which on Windows retries up to 5 times (20 to 80 ms apart) on `ERROR_ACCESS_DENIED` or `ERROR_SHARING_VIOLATION`, because an antivirus scan, the search indexer or a second `prdash` can hold the target open without delete sharing; elsewhere it is `os.Rename`. `launch.token` and the other files written by `auth.WriteFileAtomic` use it too. A wrong passphrase gives `ErrWrongPassphrase`, a wrong key
  `ErrWrongVaultKey`, and no partial state. Tampering
  with the header fails the GCM check.
- The passphrase is read from the terminal without echo, never from a flag or the environment, and
  never logged.
- Keep migrations append-only. A new migration is a new numbered file.
- `go.mod` pins `go-keyring`, `x/crypto`, `x/term` and `modernc.org/sqlite` to exact versions.

## Tests

- [server/internal/secrets/vault_test.go](../../server/internal/secrets/vault_test.go): a keychain mock with the macOS size limit, a 22 KB token round trip with only `vault.key` in the keychain, migration (and a second start), missing key, wrong key, tampering, foreign files, passphrase and key files not interchangeable, mode, fresh nonce, batch rollback.
- [server/internal/fsutil/rename_test.go](../../server/internal/fsutil/rename_test.go) and `rename_windows_test.go` (Windows only: a held target is waited for). [store_test.go](../../server/internal/store/store_test.go) opens a database under a path with a space and a non-ASCII letter (`TestOpenPathWithSpaceAndNonASCII`).
- [server/internal/secrets/secrets_test.go](../../server/internal/secrets/secrets_test.go): memory and file stores, round trip, wrong passphrase, tampered header and ciphertext, fresh nonce and salt per write, file mode, atomic rewrite, backend choice, passphrase confirmation, no terminal.
- [server/internal/store/store_test.go](../../server/internal/store/store_test.go): migrations from empty and again (nine recorded), pruning and the `SyncState` query plan in [refresh_test.go](../../server/internal/store/refresh_test.go), every table, STRICT and constraints, concurrent writers, reader pool is read-only, settings round trip, the notification routes key (round trip, apart from `Settings`), sessions, `oauth_states` single use and expiry. [repos_test.go](../../server/internal/store/repos_test.go) `TestMigration0007RebuildsReposAndKeepsEverythingAroundIt` builds a version 5 database with rows (repos, branch rules, pull requests), opens it and checks that 1 became 0, 2 to 10 stayed, the other columns, the branch rules and the foreign keys survived, and the new range and default hold.
- [server/internal/auth/persist_test.go](../../server/internal/auth/persist_test.go) and [session_test.go](../../server/internal/auth/session_test.go): persisted sessions across a restart, revoke all, legacy key import.
- [server/internal/api/auth_api_test.go](../../server/internal/api/auth_api_test.go): settings and revoke-all over HTTP.
- [server/cmd/prdash/main_test.go](../../server/cmd/prdash/main_test.go): file mode refusal (including `vault.enc`), legacy key import into the vault, sessions across a restart, file backend with a passphrase, no-terminal exit.
