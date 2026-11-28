-- Private notes on pull requests, kept on the server so every browser sees them. A note is deleted
-- when its pull request is merged or closed, or when the pull request row is deleted. Times are Unix seconds.
CREATE TABLE pr_notes (
    pr_id      TEXT PRIMARY KEY REFERENCES prs (id) ON DELETE CASCADE,
    body       TEXT NOT NULL CHECK (length(body) BETWEEN 1 AND 2000),
    updated_at INTEGER NOT NULL
) STRICT;
