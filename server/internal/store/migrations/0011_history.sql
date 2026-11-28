-- Merged pull requests kept forever on the server, written only by the server (a dashboard merge, the
-- poller seeing a merge, or the one-time import). No foreign key to prs: imported rows have no prs row and
-- old prs rows are pruned. Times are Unix seconds.
CREATE TABLE pr_history (
    pr_id       TEXT PRIMARY KEY,
    repo        TEXT NOT NULL,
    number      INTEGER NOT NULL,
    title       TEXT NOT NULL,
    author      TEXT,
    merged_at   INTEGER NOT NULL,
    additions   INTEGER,
    deletions   INTEGER,
    roles       TEXT NOT NULL CHECK (json_valid(roles)),
    source      TEXT NOT NULL CHECK (source IN ('dashboard', 'github', 'import')),
    recorded_at INTEGER NOT NULL
) STRICT;
CREATE INDEX pr_history_merged_at ON pr_history (merged_at);

CREATE TABLE pr_history_tickets (
    pr_id      TEXT NOT NULL REFERENCES pr_history (pr_id) ON DELETE CASCADE,
    ticket_key TEXT NOT NULL,
    status     TEXT,
    outcome    TEXT NOT NULL CHECK (outcome IN ('moved', 'left', 'failed')),
    PRIMARY KEY (pr_id, ticket_key)
) STRICT;
CREATE INDEX pr_history_tickets_key ON pr_history_tickets (ticket_key);
