package poller_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/api/gen"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/auth"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/events"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/github"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/store"
)

func (r *rig) history() store.HistoryPage {
	r.t.Helper()
	page, err := r.store.History(context.Background(), r.clock.Now().Add(-3*365*24*time.Hour), r.clock.Now().Add(24*time.Hour))
	if err != nil {
		r.t.Fatal(err)
	}
	return page
}

func TestResolvedMergedPRBecomesAHistoryRowFromTheSnapshotWithoutExtraCalls(t *testing.T) {
	a := pr("PR_a", 1, "acme/web", "feat/INP-1", "main", "Add login INP-2")
	a.Author, a.Additions, a.Deletions, a.Roles = "ana", 20, 5, []string{github.RoleAuthored}
	b := pr("PR_b", 2, "acme/web", "feat/b", "main", "b")
	r := newRig(t, a, b)
	r.sync()
	r.merge("PR_a")
	r.clock.Advance(time.Minute)
	openBefore, _ := r.gh.calls()
	searchesBefore := len(r.jira.searchLog())
	r.sync()
	open, merged := r.gh.calls()
	if open != openBefore+1 || merged != 1 {
		t.Fatalf("github calls open %d merged %d", open, merged)
	}
	if len(r.jira.searchLog()) > searchesBefore+1 {
		t.Fatalf("jira searches %v", r.jira.searchLog())
	}
	page := r.history()
	if len(page.Items) != 1 {
		t.Fatalf("%+v", page)
	}
	h := page.Items[0]
	if h.PRID != "PR_a" || h.Repo != "acme/web" || h.Number != 1 || h.Title != "Add login INP-2" || *h.Author != "ana" ||
		*h.Additions != 20 || *h.Deletions != 5 || h.Source != "github" || !slices.Equal(h.Roles, []string{"authored"}) ||
		h.MergedAt != r.clock.Now().Add(-time.Minute).Unix() {
		t.Fatalf("%+v", h)
	}
	if len(h.Tickets) != 2 || h.Tickets[0].Key != "INP-1" || *h.Tickets[0].Status != "In Review" || h.Tickets[0].Outcome != "left" ||
		*h.Tickets[1].Status != "To Do" {
		t.Fatalf("%+v", h.Tickets)
	}
	// A later refresh does not record it again, and the unchanged PR_b is no history.
	r.clock.Advance(time.Minute)
	r.sync()
	if len(r.history().Items) != 1 {
		t.Fatal("recorded twice")
	}
}

func TestRuleMoveOfAMergedPRMarksItsHistoryTicketMoved(t *testing.T) {
	a := pr("PR_a", 1, "acme/web", "feat/INP-1", "main", "a")
	r := newRig(t, a)
	r.putRules(syncRule("done", "merged", "Done", "all"))
	r.allowTransitions("INP-1")
	r.sync()
	r.merge("PR_a")
	r.clock.Advance(time.Minute)
	r.sync()
	page := r.history()
	if len(page.Items) != 1 || len(page.Items[0].Tickets) != 1 {
		t.Fatalf("%+v", page)
	}
	if tk := page.Items[0].Tickets[0]; tk.Outcome != "moved" || *tk.Status != "Done" {
		t.Fatalf("%+v", tk)
	}
}

func TestMergedPRMissingFromTheSnapshotIsSkipped(t *testing.T) {
	a := pr("PR_a", 1, "acme/web", "feat/a", "main", "a")
	r := newRig(t, a)
	r.sync()
	// A pull request the store knows as open but the snapshot never had.
	err := r.store.SaveRefresh(context.Background(), store.Refresh{
		Now: r.clock.Now(), DefaultMethod: "merge", Version: 99, Snapshot: []byte("x"),
		Repos: []store.RepoRow{{ID: "R-acme/web", NameWithOwner: "acme/web"}},
		PRs:   []store.PRRow{{ID: "PR_x", RepoID: "R-acme/web", Number: 9, Title: "x", HeadBranch: "h", BaseBranch: "main", HeadSHA: "s"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	r.gh.set(func(f *fakeGitHub) { f.merged = map[string]time.Time{"PR_x": r.clock.Now()} })
	r.clock.Advance(time.Minute)
	r.sync()
	if n := len(r.history().Items); n != 0 {
		t.Fatalf("rows %d", n)
	}
}

func importedPR(id string, n int, merged time.Time, roles ...string) github.PR {
	p := pr(id, n, "acme/web", "feat/INP-1-x", "", "Imported "+id)
	p.Author, p.Additions, p.Deletions, p.Roles, p.MergedAt = "ana", 4, 2, roles, &merged
	return p
}

func (r *rig) waitImport(want string) {
	r.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if st := r.p.HistoryImport(context.Background()); st.State == want {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	r.t.Fatalf("import state %+v, want %s", r.p.HistoryImport(context.Background()), want)
}

func (r *rig) waitImportEvent(want string) []any {
	r.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		evs := r.events.named(events.HistoryImport)
		if n := len(evs); n > 0 {
			if st, ok := evs[n-1].(gen.HistoryImport); ok && string(st.State) == want {
				return evs
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	r.t.Fatalf("no %s history import event, got %d events", want, len(r.events.named(events.HistoryImport)))
	return nil
}

func TestHistoryImportReadsMonthWindowsAndRecordsOnce(t *testing.T) {
	r := newRig(t)
	r.sync() // loads the Jira project list
	now := r.clock.Now().UTC()
	r.gh.set(func(f *fakeGitHub) {
		f.between = func(first, _ time.Time) (github.SearchResult, error) {
			if first.Month() == now.Month() && first.Year() == now.Year() {
				return github.SearchResult{PRs: []github.PR{
					importedPR("I_1", 1, now.Add(-time.Hour), github.RoleAuthored),
					importedPR("I_2", 2, now.Add(-2*time.Hour), github.RoleAssigned, github.RoleAuthored),
				}}, nil
			}
			return github.SearchResult{}, nil
		}
	})
	since := now.AddDate(0, -2, 0).Truncate(24 * time.Hour)
	st := r.p.StartHistoryImport(since)
	if st.State != "running" || st.WindowsTotal != 3 {
		t.Fatalf("%+v", st)
	}
	if again := r.p.StartHistoryImport(since.AddDate(0, -1, 0)); again.WindowsTotal != 3 && again.State != "running" {
		t.Fatalf("a second start while running: %+v", again)
	}
	r.waitImport("done")
	st = r.p.HistoryImport(context.Background())
	if st.WindowsDone != 3 || st.Imported != 2 || st.FinishedAt == nil || st.Error != nil {
		t.Fatalf("%+v", st)
	}
	if got := len(r.gh.windows); got != 3 {
		t.Fatalf("windows %v", r.gh.windows)
	}
	page := r.history()
	if len(page.Items) != 2 || page.Items[0].Source != "import" || len(page.Items[0].Tickets) != 1 ||
		*page.Items[0].Tickets[0].Status != "In Review" || page.Items[0].Tickets[0].Outcome != "left" {
		t.Fatalf("%+v", page)
	}
	// The start and the end are always announced; progress in between is throttled.
	evs := r.waitImportEvent("done")
	if len(evs) < 2 || len(evs) > 5 {
		t.Fatalf("events %d", len(evs))
	}
	// The ticket lookup was one search for all keys (the refresh made its own).
	last := r.jira.searchLog()[len(r.jira.searchLog())-1]
	if !slices.Equal(last, []string{"INP-1"}) {
		t.Fatalf("keys %v", last)
	}
	// The stored status survives a restart.
	r2 := r.newPoller(nil, nil)
	if st2 := r2.HistoryImport(context.Background()); st2.State != "done" || st2.Imported != 2 {
		t.Fatalf("%+v", st2)
	}
	// Running it again adds nothing.
	r.p.StartHistoryImport(since)
	r.waitImport("done")
	if n := len(r.history().Items); n != 2 {
		t.Fatalf("rows %d", n)
	}
}

func TestHistoryImportSplitsACappedWindowDownToDays(t *testing.T) {
	r := newRig(t)
	today := r.clock.Now().UTC().Truncate(24 * time.Hour)
	d := func(n int) string { return today.AddDate(0, 0, n).Format("2006-01-02") }
	r.gh.set(func(f *fakeGitHub) {
		f.between = func(first, last time.Time) (github.SearchResult, error) {
			// Only a single day is small enough.
			return github.SearchResult{Capped: first.Before(last)}, nil
		}
	})
	// Stay inside one month so there is one window.
	since := today
	if today.Day() > 2 {
		since = today.AddDate(0, 0, -2)
	}
	r.p.StartHistoryImport(since)
	r.waitImport("done")
	if len(r.gh.windows) < 3 || r.gh.windows[0] != since.Format("2006-01-02")+".."+d(0) {
		t.Fatalf("windows %v", r.gh.windows)
	}
	for _, w := range r.gh.windows[1:] {
		if w[:10] > w[12:] {
			t.Fatalf("bad window %s", w)
		}
	}
	if st := r.p.HistoryImport(context.Background()); st.WindowsTotal != 1 || st.WindowsDone != 1 {
		t.Fatalf("%+v", st)
	}
}

func TestHistoryImportWaitsAfterARateLimitAndGivesUp(t *testing.T) {
	r := newRig(t)
	calls := 0
	waits := make(chan time.Duration, 10)
	r.gh.set(func(f *fakeGitHub) {
		f.between = func(_, _ time.Time) (github.SearchResult, error) {
			calls++
			if calls == 1 {
				return github.SearchResult{}, &github.RateLimitedError{RetryAfter: 2 * time.Minute}
			}
			return github.SearchResult{}, nil
		}
	})
	p := r.newPoller(nil, func(d time.Duration) <-chan time.Time {
		waits <- d
		c := make(chan time.Time, 1)
		c <- time.Time{}
		return c
	})
	p.StartHistoryImport(r.clock.Now().UTC().Truncate(24 * time.Hour))
	deadline := time.Now().Add(5 * time.Second)
	for p.HistoryImport(context.Background()).State == "running" && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if st := p.HistoryImport(context.Background()); st.State != "done" || calls != 2 {
		t.Fatalf("%+v calls %d", st, calls)
	}
	if d := <-waits; d != 2*time.Minute {
		t.Fatalf("waited %v", d)
	}

	// A wait beyond the limit fails the job with rate_limited and keeps nothing.
	r.gh.set(func(f *fakeGitHub) {
		f.between = func(_, _ time.Time) (github.SearchResult, error) {
			return github.SearchResult{}, &github.RateLimitedError{RetryAfter: time.Hour}
		}
	})
	p.StartHistoryImport(r.clock.Now().UTC().Truncate(24 * time.Hour))
	for p.HistoryImport(context.Background()).State == "running" && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if st := p.HistoryImport(context.Background()); st.State != "failed" || st.Error == nil || *st.Error != "rate_limited" || st.FinishedAt == nil {
		t.Fatalf("%+v", st)
	}
}

func TestHistoryImportFailures(t *testing.T) {
	r := newRig(t)
	r.accounts.set(func(a *fakeAccounts) { a.tokenEr = errors.New("wrapped: " + "x") })
	r.p.StartHistoryImport(r.clock.Now())
	r.waitImport("failed")
	if st := r.p.HistoryImport(context.Background()); *st.Error != "upstream_error" {
		t.Fatalf("%+v", st)
	}
	r.accounts.set(func(a *fakeAccounts) { a.tokenEr = auth.ErrNotConnected })
	r.p.StartHistoryImport(r.clock.Now())
	r.waitImport("failed")
	if st := r.p.HistoryImport(context.Background()); *st.Error != "not_connected" {
		t.Fatalf("%+v", st)
	}
	r.accounts.set(func(a *fakeAccounts) { a.tokenEr = nil })
	r.gh.set(func(f *fakeGitHub) {
		f.between = func(_, _ time.Time) (github.SearchResult, error) {
			return github.SearchResult{Incomplete: true}, nil
		}
	})
	r.p.StartHistoryImport(r.clock.Now())
	r.waitImport("failed")
}

func TestHistoryImportKeepsRowsWithoutJira(t *testing.T) {
	r := newRig(t)
	r.jira.set(func(f *fakeJira) { f.err = errors.New("down") })
	r.gh.set(func(f *fakeGitHub) {
		f.between = func(_, _ time.Time) (github.SearchResult, error) {
			return github.SearchResult{PRs: []github.PR{importedPR("I_1", 1, r.clock.Now().Add(-time.Hour), github.RoleAuthored)}}, nil
		}
	})
	r.p.StartHistoryImport(r.clock.Now().UTC().Truncate(24 * time.Hour))
	r.waitImport("done")
	page := r.history()
	if len(page.Items) != 1 || len(page.Items[0].Tickets) != 1 || page.Items[0].Tickets[0].Status != nil {
		t.Fatalf("%+v", page)
	}
}
