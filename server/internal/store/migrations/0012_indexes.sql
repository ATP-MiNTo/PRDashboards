-- The history read looks up the newest retry of every ticket of a pull request (History).
CREATE INDEX pending_retries_pr_ticket ON pending_retries (pr_id, ticket_key);
-- The pruning of old rule firings (SaveRefresh) filters them by time.
CREATE INDEX rule_firings_fired_at ON rule_firings (fired_at);
-- The pruning of closed pull requests (SaveRefresh) filters them by state and last seen time.
CREATE INDEX prs_state_seen ON prs (state, last_seen_at);
