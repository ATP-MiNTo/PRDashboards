package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// MaxHistory is the most rows one History read returns.
const MaxHistory = 5000

// History sources and ticket outcomes.
const (
	SourceDashboard = "dashboard"
	SourceGitHub    = "github"
	SourceImport    = "import"

	OutcomeMoved  = "moved"
	OutcomeLeft   = "left"
	OutcomeFailed = "failed"
)

// HistoryTicket is what became of one ticket of a merged pull request. Status is nil when unknown.
type HistoryTicket struct {
	Key     string  `json:"key"`
	Status  *string `json:"status"`
	Outcome string  `json:"outcome"`
}

// HistoryRow is a merged pull request to record.
type HistoryRow struct {
	PRID      string          `json:"id"`
	Repo      string          `json:"repo"`
	Number    int             `json:"number"`
	Title     string          `json:"title"`
	Author    *string         `json:"author"`
	MergedAt  int64           `json:"mergedAt"`
	Additions *int            `json:"additions"`
	Deletions *int            `json:"deletions"`
	Roles     []string        `json:"roles"`
	Source    string          `json:"source"`
	Tickets   []HistoryTicket `json:"tickets"`
}

// HistoryEntryTicket is a ticket of a stored row. RetryID is the pending retry of a failed move.
type HistoryEntryTicket struct {
	Key     string
	Status  *string
	Outcome string
	RetryID *int64
}

// HistoryEntry is a stored row.
type HistoryEntry struct {
	HistoryRow
	Tickets []HistoryEntryTicket
}

// HistoryPage is the rows of one range. Truncated is set when more than MaxHistory rows matched.
type HistoryPage struct {
	Items     []HistoryEntry
	Truncated bool
}

// TicketStatus is a ticket and the status a rule moved it to.
type TicketStatus struct {
	Ticket string `json:"ticket"`
	Status string `json:"status"`
}

// insertHistory records rows in one statement for the rows and one for their tickets. A row that
// exists keeps its data and its tickets (the first writer wins). It returns how many rows are new.
func insertHistory(ctx context.Context, tx *sql.Tx, now time.Time, rows []HistoryRow) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	for i := range rows {
		if rows[i].Roles == nil {
			rows[i].Roles = []string{}
		}
		if rows[i].Tickets == nil {
			rows[i].Tickets = []HistoryTicket{}
		}
	}
	payload := marshal(rows)
	res, err := tx.QueryContext(ctx,
		`INSERT INTO pr_history (pr_id, repo, number, title, author, merged_at, additions, deletions, roles, source, recorded_at)
		 SELECT json_extract(value, '$.id'), json_extract(value, '$.repo'), json_extract(value, '$.number'),
		        json_extract(value, '$.title'), json_extract(value, '$.author'), json_extract(value, '$.mergedAt'),
		        json_extract(value, '$.additions'), json_extract(value, '$.deletions'), json_extract(value, '$.roles'),
		        json_extract(value, '$.source'), ?
		 FROM json_each(?) WHERE true ORDER BY key
		 ON CONFLICT (pr_id) DO NOTHING RETURNING pr_id`, unix(now), payload)
	if err != nil {
		return 0, err
	}
	var fresh []string
	for res.Next() {
		var id string
		if err := res.Scan(&id); err != nil {
			_ = res.Close()
			return 0, err
		}
		fresh = append(fresh, id)
	}
	if err := errors.Join(res.Err(), res.Close()); err != nil {
		return 0, err
	}
	if len(fresh) == 0 {
		return 0, nil
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO pr_history_tickets (pr_id, ticket_key, status, outcome)
		 SELECT json_extract(r.value, '$.id'), json_extract(t.value, '$.key'), json_extract(t.value, '$.status'),
		        json_extract(t.value, '$.outcome')
		 FROM json_each(?) r, json_each(r.value, '$.tickets') t
		 WHERE json_extract(r.value, '$.id') IN (SELECT value FROM json_each(?))
		 ORDER BY r.key, t.key
		 ON CONFLICT (pr_id, ticket_key) DO NOTHING`, payload, marshal(fresh))
	return len(fresh), err
}

// RecordHistory records merged pull requests in one transaction and returns how many were new.
func (s *Store) RecordHistory(ctx context.Context, rows []HistoryRow) (int, error) {
	n := 0
	err := s.Write(ctx, func(tx *sql.Tx) error {
		var err error
		n, err = insertHistory(ctx, tx, s.clock(), rows)
		return err
	})
	return n, err
}

// setHistoryStatuses applies the statuses a rule moved tickets to, to the history tickets of the
// pull requests merged at or after since.
func setHistoryStatuses(ctx context.Context, tx *sql.Tx, moves []TicketStatus, since time.Time) error {
	if len(moves) == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx,
		`UPDATE pr_history_tickets SET status = j.status, outcome = 'moved'
		 FROM (SELECT json_extract(value, '$.ticket') AS ticket, json_extract(value, '$.status') AS status FROM json_each(?)) j
		 WHERE pr_history_tickets.ticket_key = j.ticket
		   AND pr_history_tickets.pr_id IN (SELECT pr_id FROM pr_history WHERE merged_at >= ?)`,
		marshal(moves), unix(since))
	return err
}

// History returns the rows merged in [from, to), newest first, at most MaxHistory, with their
// tickets read by one second query.
func (s *Store) History(ctx context.Context, from, to time.Time) (HistoryPage, error) {
	page := HistoryPage{Items: []HistoryEntry{}}
	rows, err := s.r.QueryContext(ctx,
		`SELECT pr_id, repo, number, title, author, merged_at, additions, deletions, roles, source
		 FROM pr_history WHERE merged_at >= ? AND merged_at < ? ORDER BY merged_at DESC, pr_id LIMIT ?`,
		unix(from), unix(to), MaxHistory+1)
	if err != nil {
		return page, err
	}
	at := map[string]int{}
	for rows.Next() {
		var e HistoryEntry
		var roles string
		if err := rows.Scan(&e.PRID, &e.Repo, &e.Number, &e.Title, &e.Author, &e.MergedAt, &e.Additions, &e.Deletions, &roles, &e.Source); err != nil {
			_ = rows.Close()
			return page, err
		}
		if err := json.Unmarshal([]byte(roles), &e.Roles); err != nil {
			_ = rows.Close()
			return page, err
		}
		e.Tickets = []HistoryEntryTicket{}
		page.Items = append(page.Items, e)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return page, err
	}
	if len(page.Items) > MaxHistory {
		page.Items, page.Truncated = page.Items[:MaxHistory], true
	}
	if len(page.Items) == 0 {
		return page, nil
	}
	ids := make([]string, len(page.Items))
	for i, e := range page.Items {
		ids[i], at[e.PRID] = e.PRID, i
	}
	rows, err = s.r.QueryContext(ctx,
		`SELECT t.pr_id, t.ticket_key, t.status, t.outcome,
		        (SELECT max(r.id) FROM pending_retries r WHERE r.pr_id = t.pr_id AND r.ticket_key = t.ticket_key)
		 FROM pr_history_tickets t WHERE t.pr_id IN (SELECT value FROM json_each(?)) ORDER BY t.pr_id, t.ticket_key`,
		marshal(ids))
	if err != nil {
		return page, err
	}
	for rows.Next() {
		var id string
		var t HistoryEntryTicket
		if err := rows.Scan(&id, &t.Key, &t.Status, &t.Outcome, &t.RetryID); err != nil {
			_ = rows.Close()
			return page, err
		}
		i := at[id]
		page.Items[i].Tickets = append(page.Items[i].Tickets, t)
	}
	return page, errors.Join(rows.Err(), rows.Close())
}

const keyHistoryImport = "history.import"

// HistoryImportState returns the stored status of the last finished import, or nil.
func (s *Store) HistoryImportState(ctx context.Context) ([]byte, error) {
	var v string
	err := s.r.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, keyHistoryImport).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return []byte(v), err
}

// SaveHistoryImportState stores the status of a finished import as JSON.
func (s *Store) SaveHistoryImportState(ctx context.Context, raw []byte) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`,
			keyHistoryImport, string(raw))
		return err
	})
}
