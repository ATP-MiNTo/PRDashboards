package merge_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/github"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/merge"
)

func TestMergeRecordsHistoryWithTicketOutcomes(t *testing.T) {
	r := newRig(t, "INP-1", "INP-2", "INP-3", "INP-4")
	r.gh.pr.Title, r.gh.pr.Author, r.gh.pr.Additions, r.gh.pr.Deletions = "Fix the thing INP-1", "ana", 12, 3
	r.snapshot.linked[prID] = merge.Linked{
		RepoID: "R1", NameWithOwner: "acme/web", Number: 7, Tickets: []string{"INP-1", "INP-2", "INP-3", "INP-4"},
		Roles:        []string{"assigned", "authored"},
		TicketStatus: map[string]string{"INP-1": "In Review", "INP-2": "In Review", "INP-3": "Backlog"},
	}
	r.jira.moveErr["INP-2"] = errors.New("boom")
	if _, err := r.svc.Merge(context.Background(), request(done("INP-1"), done("INP-2"), merge.Ticket{Key: "INP-3"})); err != nil {
		t.Fatal(err)
	}
	page, err := r.store.History(context.Background(), r.clock.Now().Add(-time.Hour), r.clock.Now().Add(time.Hour))
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("%+v %v", page, err)
	}
	h := page.Items[0]
	if h.PRID != prID || h.Repo != "acme/web" || h.Number != 7 || h.Title != "Fix the thing INP-1" || *h.Author != "ana" ||
		*h.Additions != 12 || *h.Deletions != 3 || h.Source != "dashboard" || len(h.Roles) != 2 || len(h.Tickets) != 4 {
		t.Fatalf("%+v", h)
	}
	type want struct {
		status  string
		outcome string
	}
	for key, w := range map[string]want{
		"INP-1": {"Done", "moved"}, "INP-2": {"In Review", "failed"}, "INP-3": {"Backlog", "left"}, "INP-4": {"", "left"},
	} {
		var got *struct{ s, o string }
		for _, tk := range h.Tickets {
			if tk.Key == key {
				s := ""
				if tk.Status != nil {
					s = *tk.Status
				}
				got = &struct{ s, o string }{s, tk.Outcome}
			}
		}
		if got == nil || got.s != w.status || got.o != w.outcome {
			t.Errorf("%s: %+v, want %+v", key, got, w)
		}
	}
	if h.Tickets[1].RetryID == nil {
		t.Error("a failed move has a retry id")
	}
}

func TestQueuedMergeWritesNoHistory(t *testing.T) {
	r := newRig(t, "INP-1")
	r.gh.mergeErr = github.ErrEnqueued
	if _, err := r.svc.Merge(context.Background(), request(done("INP-1"))); err != nil {
		t.Fatal(err)
	}
	page, err := r.store.History(context.Background(), r.clock.Now().Add(-time.Hour), r.clock.Now().Add(time.Hour))
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("%+v %v", page, err)
	}
}

func TestMergeWithoutAuthorStoresNull(t *testing.T) {
	r := newRig(t)
	if _, err := r.svc.Merge(context.Background(), request()); err != nil {
		t.Fatal(err)
	}
	page, _ := r.store.History(context.Background(), r.clock.Now().Add(-time.Hour), r.clock.Now().Add(time.Hour))
	if len(page.Items) != 1 || page.Items[0].Author != nil || len(page.Items[0].Tickets) != 0 {
		t.Fatalf("%+v", page)
	}
}
