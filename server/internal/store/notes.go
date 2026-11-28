package store

import (
	"context"
	"database/sql"
	"strings"
)

// Notes returns the private notes of the open pull requests, by pull request id, with one query.
func (s *Store) Notes(ctx context.Context) (map[string]string, error) {
	rows, err := s.r.QueryContext(ctx,
		`SELECT n.pr_id, n.body FROM pr_notes n JOIN prs ON prs.id = n.pr_id WHERE prs.state = 'open'`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var id, body string
		if err := rows.Scan(&id, &body); err != nil {
			return nil, err
		}
		out[id] = body
	}
	return out, rows.Err()
}

// SetNote stores the trimmed text as the note of a pull request, or deletes the note when the
// trimmed text is empty. It returns ErrNotFound when the pull request is not stored or not open.
func (s *Store) SetNote(ctx context.Context, prID, text string) error {
	text = strings.TrimSpace(text)
	return s.Write(ctx, func(tx *sql.Tx) error {
		var found int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM prs WHERE id = ? AND state = 'open'`, prID).Scan(&found); err != nil {
			return err
		}
		if found == 0 {
			return ErrNotFound
		}
		if text == "" {
			_, err := tx.ExecContext(ctx, `DELETE FROM pr_notes WHERE pr_id = ?`, prID)
			return err
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO pr_notes (pr_id, body, updated_at) VALUES (?, ?, ?)
			 ON CONFLICT (pr_id) DO UPDATE SET body = excluded.body, updated_at = excluded.updated_at`,
			prID, text, unix(s.clock()))
		return err
	})
}

// ImportNotes adds the given notes (pull request id to trimmed text) in one transaction. Pull
// requests that are not stored and open are skipped, and a pull request that already has a note
// keeps it.
func (s *Store) ImportNotes(ctx context.Context, notes map[string]string) error {
	type row struct {
		PR   string `json:"pr"`
		Body string `json:"body"`
	}
	rows := make([]row, 0, len(notes))
	for id, body := range notes {
		if body = strings.TrimSpace(body); body != "" {
			rows = append(rows, row{PR: id, Body: body})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO pr_notes (pr_id, body, updated_at)
			 SELECT json_extract(j.value, '$.pr'), json_extract(j.value, '$.body'), ?
			 FROM json_each(?) j JOIN prs ON prs.id = json_extract(j.value, '$.pr') AND prs.state = 'open'
			 WHERE true ON CONFLICT (pr_id) DO NOTHING`,
			unix(s.clock()), marshal(rows))
		return err
	})
}
