package store_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/store"
)

func TestNotesStoreReplaceAndDelete(t *testing.T) {
	s, path, clock := open(t)
	ctx := context.Background()
	if err := s.SaveRefresh(ctx, baseRefresh(clock.Now())); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Notes(ctx); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v %v", got, err)
	}
	if err := s.SetNote(ctx, "P1", "  first  "); err != nil {
		t.Fatal(err)
	}
	if err := s.SetNote(ctx, "P2", "other"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetNote(ctx, "P1", "second"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Notes(ctx)
	if err != nil || !reflect.DeepEqual(got, map[string]string{"P1": "second", "P2": "other"}) {
		t.Fatalf("%v %v", got, err)
	}
	if err := s.SetNote(ctx, "P1", " \n\t "); err != nil {
		t.Fatal(err)
	}
	if n := count(t, path, `SELECT count(*) FROM pr_notes WHERE pr_id = 'P1'`); n != 0 {
		t.Fatalf("not deleted: %d", n)
	}
	if err := s.SetNote(ctx, "NOPE", "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown pr: %v", err)
	}
	if err := s.SetNote(ctx, "NOPE", ""); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown pr, empty text: %v", err)
	}
	if err := s.SetNote(ctx, "P1", strings.Repeat("x", 2001)); err == nil {
		t.Fatal("the table check accepted 2001 characters")
	}
}

func TestNotesOfClosedPullRequestsAreDroppedByTheRefresh(t *testing.T) {
	s, path, clock := open(t)
	ctx := context.Background()
	if err := s.SaveRefresh(ctx, baseRefresh(clock.Now())); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"P1", "P2"} {
		if err := s.SetNote(ctx, id, "note "+id); err != nil {
			t.Fatal(err)
		}
	}
	clock.Advance(time.Minute)
	r := baseRefresh(clock.Now())
	r.PRs = r.PRs[1:]
	r.Resolved = []store.Resolution{{ID: "P1", State: "merged"}}
	if err := s.SaveRefresh(ctx, r); err != nil {
		t.Fatal(err)
	}
	if n := count(t, path, `SELECT count(*) FROM pr_notes`); n != 1 {
		t.Fatalf("rows %d", n)
	}
	got, err := s.Notes(ctx)
	if err != nil || !reflect.DeepEqual(got, map[string]string{"P2": "note P2"}) {
		t.Fatalf("%v %v", got, err)
	}
}

func TestNotesReadsOpenPullRequestsOnly(t *testing.T) {
	s, path, clock := open(t)
	ctx := context.Background()
	if err := s.SaveRefresh(ctx, baseRefresh(clock.Now())); err != nil {
		t.Fatal(err)
	}
	if err := s.SetNote(ctx, "P1", "kept"); err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB(t, path).Exec(`UPDATE prs SET state = 'closed' WHERE id = 'P1'`); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Notes(ctx); err != nil || len(got) != 0 {
		t.Fatalf("%v %v", got, err)
	}
}

func TestImportNotesAddsOnlyMissingNotesOfOpenPullRequests(t *testing.T) {
	s, _, clock := open(t)
	ctx := context.Background()
	if err := s.SaveRefresh(ctx, baseRefresh(clock.Now())); err != nil {
		t.Fatal(err)
	}
	if err := s.SetNote(ctx, "P1", "server"); err != nil {
		t.Fatal(err)
	}
	if err := s.ImportNotes(ctx, map[string]string{"P1": "browser", "P2": " from browser ", "GONE": "x", "P3": "  "}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Notes(ctx)
	if err != nil || !reflect.DeepEqual(got, map[string]string{"P1": "server", "P2": "from browser"}) {
		t.Fatalf("%v %v", got, err)
	}
	if err := s.ImportNotes(ctx, nil); err != nil {
		t.Fatal(err)
	}
}

func TestSetNoteRefusesAPullRequestThatIsNotOpen(t *testing.T) {
	s, path, clock := open(t)
	ctx := context.Background()
	if err := s.SaveRefresh(ctx, baseRefresh(clock.Now())); err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB(t, path).Exec(`UPDATE prs SET state = 'merged' WHERE id = 'P1'`); err != nil {
		t.Fatal(err)
	}
	if err := s.SetNote(ctx, "P1", "late"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("merged pr: %v", err)
	}
	if n := count(t, path, `SELECT count(*) FROM pr_notes`); n != 0 {
		t.Fatalf("rows %d", n)
	}
}

func TestDeletingAPullRequestRowDeletesItsNote(t *testing.T) {
	s, path, clock := open(t)
	ctx := context.Background()
	if err := s.SaveRefresh(ctx, baseRefresh(clock.Now())); err != nil {
		t.Fatal(err)
	}
	if err := s.SetNote(ctx, "P2", "bye"); err != nil {
		t.Fatal(err)
	}
	conn, err := rawDB(t, path).Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, `DELETE FROM prs WHERE id = 'P2'`); err != nil {
		t.Fatal(err)
	}
	if n := count(t, path, `SELECT count(*) FROM pr_notes`); n != 0 {
		t.Fatalf("note left behind: %d", n)
	}
}
