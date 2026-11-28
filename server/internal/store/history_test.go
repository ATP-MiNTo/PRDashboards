package store_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/store"
)

func sp(s string) *string { return &s }
func ip(i int) *int       { return &i }

func hrow(id string, at time.Time, source string, tickets ...store.HistoryTicket) store.HistoryRow {
	return store.HistoryRow{
		PRID: id, Repo: "acme/web", Number: 7, Title: "Fix " + id, Author: sp("ana"), MergedAt: at.Unix(),
		Additions: ip(3), Deletions: ip(1), Roles: []string{"authored"}, Source: source, Tickets: tickets,
	}
}

func TestHistoryInsertOnceFirstWriterWins(t *testing.T) {
	s, path, clock := open(t)
	ctx := context.Background()
	at := clock.Now().Add(-time.Hour)
	first := hrow("P1", at, store.SourceDashboard, store.HistoryTicket{Key: "INP-1", Status: sp("Done"), Outcome: store.OutcomeMoved})
	n, err := s.RecordHistory(ctx, []store.HistoryRow{first})
	if err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	second := hrow("P1", at, store.SourceGitHub,
		store.HistoryTicket{Key: "INP-1", Status: sp("In Review"), Outcome: store.OutcomeLeft},
		store.HistoryTicket{Key: "INP-2", Outcome: store.OutcomeLeft})
	other := hrow("P2", at, store.SourceImport)
	other.Author, other.Additions = nil, nil
	n, err = s.RecordHistory(ctx, []store.HistoryRow{second, other})
	if err != nil || n != 1 {
		t.Fatalf("second: %d %v", n, err)
	}
	if c := count(t, path, `SELECT count(*) FROM pr_history_tickets`); c != 1 {
		t.Fatalf("tickets of a recorded PR were changed: %d", c)
	}
	page, err := s.History(ctx, at.Add(-time.Hour), at.Add(time.Hour))
	if err != nil || len(page.Items) != 2 || page.Truncated {
		t.Fatalf("%+v %v", page, err)
	}
	got := page.Items[0]
	if got.PRID != "P1" || got.Source != "dashboard" || len(got.Tickets) != 1 || *got.Tickets[0].Status != "Done" || got.Tickets[0].RetryID != nil {
		t.Fatalf("%+v", got)
	}
	if o := page.Items[1]; o.Author != nil || o.Additions != nil || len(o.Tickets) != 0 {
		t.Fatalf("%+v", o)
	}
}

func TestHistoryRangeOrderAndTruncation(t *testing.T) {
	s, _, clock := open(t)
	ctx := context.Background()
	base := clock.Now()
	rows := make([]store.HistoryRow, 0, store.MaxHistory+3)
	for i := 0; i < store.MaxHistory+3; i++ {
		rows = append(rows, hrow(fmt.Sprintf("P%05d", i), base.Add(time.Duration(i%10)*time.Second), store.SourceImport))
	}
	if _, err := s.RecordHistory(ctx, rows); err != nil {
		t.Fatal(err)
	}
	page, err := s.History(ctx, base, base.Add(time.Hour))
	if err != nil || !page.Truncated || len(page.Items) != store.MaxHistory {
		t.Fatalf("%d %v %v", len(page.Items), page.Truncated, err)
	}
	if page.Items[0].MergedAt < page.Items[len(page.Items)-1].MergedAt {
		t.Fatal("not newest first")
	}
	// [from, to) excludes the end.
	page, err = s.History(ctx, base, base.Add(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range page.Items {
		if it.MergedAt >= base.Add(5*time.Second).Unix() {
			t.Fatalf("to is inclusive: %d", it.MergedAt)
		}
	}
	if page, _ = s.History(ctx, base.Add(time.Hour), base.Add(2*time.Hour)); len(page.Items) != 0 || page.Items == nil {
		t.Fatalf("%+v", page)
	}
}

func TestHistoryRetryUpdateAndRetryID(t *testing.T) {
	s, _, clock := open(t)
	ctx := context.Background()
	at := clock.Now()
	err := s.RecordMerge(ctx, store.Merged{
		Now: at, PRID: "P1", Key: "k",
		Retries: []store.RetryRow{{PRID: "P1", TicketKey: "INP-1", TransitionID: "31", ToStatus: "Done", LastError: "boom"}},
		History: ptrRow(hrow("P1", at, store.SourceDashboard, store.HistoryTicket{Key: "INP-1", Status: sp("In Review"), Outcome: store.OutcomeFailed})),
		Encode:  func(map[string]int64) ([]byte, error) { return []byte(`{}`), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	page, _ := s.History(ctx, at.Add(-time.Hour), at.Add(time.Hour))
	tk := page.Items[0].Tickets[0]
	if tk.Outcome != "failed" || tk.RetryID == nil {
		t.Fatalf("%+v", tk)
	}
	if err := s.FinishRetry(ctx, *tk.RetryID, at, store.ActivityRow{Kind: "transition", Result: "failed", Error: "again", TriggeredBy: "retry"}); err != nil {
		t.Fatal(err)
	}
	if page, _ = s.History(ctx, at.Add(-time.Hour), at.Add(time.Hour)); page.Items[0].Tickets[0].Outcome != "failed" {
		t.Fatal("a failed retry changed the outcome")
	}
	if err := s.FinishRetry(ctx, *tk.RetryID, at, store.ActivityRow{Kind: "transition", Result: "ok", TriggeredBy: "retry"}); err != nil {
		t.Fatal(err)
	}
	page, _ = s.History(ctx, at.Add(-time.Hour), at.Add(time.Hour))
	if tk = page.Items[0].Tickets[0]; tk.Outcome != "moved" || *tk.Status != "Done" || tk.RetryID != nil {
		t.Fatalf("%+v", tk)
	}
}

func ptrRow(r store.HistoryRow) *store.HistoryRow { return &r }

func TestHistoryRuleMoveUpdatesTicketsInWindow(t *testing.T) {
	s, path, clock := open(t)
	ctx := context.Background()
	now := clock.Now()
	tk := store.HistoryTicket{Key: "INP-1", Status: sp("In Review"), Outcome: store.OutcomeLeft}
	if _, err := s.RecordHistory(ctx, []store.HistoryRow{
		hrow("NEW", now.Add(-24*time.Hour), store.SourceGitHub, tk),
		hrow("OLD", now.Add(-60*24*time.Hour), store.SourceGitHub, tk),
		hrow("OTHER", now.Add(-24*time.Hour), store.SourceGitHub, store.HistoryTicket{Key: "INP-2", Outcome: store.OutcomeLeft}),
	}); err != nil {
		t.Fatal(err)
	}
	err := s.SaveSync(ctx, 1, []byte("x"), now, store.SyncWrite{
		Moved: []store.TicketStatus{{Ticket: "INP-1", Status: "Done"}}, MovedSince: now.Add(-30 * 24 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if c := count(t, path, `SELECT count(*) FROM pr_history_tickets WHERE status = 'Done' AND outcome = 'moved' AND pr_id = 'NEW'`); c != 1 {
		t.Fatalf("NEW not updated: %d", c)
	}
	if c := count(t, path, `SELECT count(*) FROM pr_history_tickets WHERE status = 'Done'`); c != 1 {
		t.Fatalf("updated outside the window or other tickets: %d", c)
	}
}

func TestHistoryImportState(t *testing.T) {
	s, _, _ := open(t)
	ctx := context.Background()
	if raw, err := s.HistoryImportState(ctx); err != nil || raw != nil {
		t.Fatalf("%s %v", raw, err)
	}
	if err := s.SaveHistoryImportState(ctx, []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if raw, err := s.HistoryImportState(ctx); err != nil || string(raw) != `{"a":1}` {
		t.Fatalf("%s %v", raw, err)
	}
	if _, err := s.GetSettings(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryWritesAreSetBased(t *testing.T) {
	s, path, clock := open(t)
	ctx := context.Background()
	rows := make([]store.HistoryRow, 300)
	for i := range rows {
		rows[i] = hrow(fmt.Sprintf("P%d", i), clock.Now(), store.SourceImport, store.HistoryTicket{Key: "INP-1", Outcome: store.OutcomeLeft})
	}
	n, err := s.RecordHistory(ctx, rows)
	if err != nil || n != 300 || count(t, path, `SELECT count(*) FROM pr_history_tickets`) != 300 {
		t.Fatalf("%d %v", n, err)
	}
	if n, err = s.RecordHistory(ctx, nil); err != nil || n != 0 {
		t.Fatalf("%d %v", n, err)
	}
}
