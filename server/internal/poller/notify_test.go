package poller_test

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/api/gen"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/auth"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/github"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/homebase"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/poller"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/store"
)

type capture struct {
	mu    sync.Mutex
	calls [][]homebase.Event
}

func (c *capture) Notify(ev ...homebase.Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, ev)
}

// take returns the events of every call since the last take, as "type:title-prefix" labels.
func (c *capture) take() []homebase.Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []homebase.Event
	for _, call := range c.calls {
		out = append(out, call...)
	}
	c.calls = nil
	return out
}

func types(ev []homebase.Event) []string {
	out := make([]string, len(ev))
	for i, e := range ev {
		out[i] = e.Type
	}
	return out
}

func notifyRig(t *testing.T, prs ...github.PR) (*rig, *capture) {
	t.Helper()
	r := newRig(t, prs...)
	c := &capture{}
	r.notifier = c
	r.p = r.newPoller(nil, nil)
	return r, c
}

func withCI(p github.PR, s github.CIState) github.PR {
	p.CI = github.CI{State: s}
	return p
}

func TestFirstSnapshotIsABaselineAndSendsNothing(t *testing.T) {
	r, c := notifyRig(t,
		pr("PR_a", 1, "acme/web", "feat/a", "main", "a"),
		withCI(pr("PR_b", 2, "acme/web", "feat/b", "main", "b"), github.CIFailing))
	r.sync()
	if ev := c.take(); len(ev) != 0 {
		t.Fatalf("the baseline sent %v", types(ev))
	}
	// still nothing when nothing changes
	r.clock.Advance(time.Minute)
	r.sync()
	if ev := c.take(); len(ev) != 0 {
		t.Fatalf("an unchanged refresh sent %v", types(ev))
	}
}

func TestANewPRAndANewCIFailureAreSentOnce(t *testing.T) {
	a := pr("PR_a", 1, "acme/web", "feat/a", "main", "first")
	b := withCI(pr("PR_b", 2, "acme/web", "feat/b", "main", "second"), github.CIRunning)
	r, c := notifyRig(t, a, b)
	r.sync()
	c.take()

	n := pr("PR_n", 3, "acme/web", "feat/n", "main", "brand new")
	failing := withCI(b, github.CIFailing)
	r.gh.set(func(f *fakeGitHub) { f.result.PRs = []github.PR{a, failing, n} })
	r.clock.Advance(time.Minute)
	r.sync()
	ev := c.take()
	if len(ev) != 2 {
		t.Fatalf("events = %v", types(ev))
	}
	byType := map[string]homebase.Event{}
	for _, e := range ev {
		byType[e.Type] = e
	}
	if e := byType[homebase.TypePRNew]; e.Data["prId"] != "PR_n" || e.Data["number"] != 3 || e.Data["url"] != "https://github.com/acme/web/pull/3" || !strings.Contains(e.Title, "brand new") {
		t.Fatalf("new PR event = %+v", e)
	}
	if e := byType[homebase.TypeCIFailed]; e.Data["prId"] != "PR_b" || e.Priority != "high" {
		t.Fatalf("CI event = %+v", e)
	}
	if len(ev) > 0 && len(c.calls) != 0 {
		t.Fatal("take must have cleared the calls")
	}

	// the same failure on the next refresh is not news
	r.clock.Advance(time.Minute)
	r.sync()
	if ev := c.take(); len(ev) != 0 {
		t.Fatalf("repeat sent %v", types(ev))
	}
	// passing and failing again is
	passing := withCI(b, github.CIPassing)
	r.gh.set(func(f *fakeGitHub) { f.result.PRs = []github.PR{a, passing, n} })
	r.clock.Advance(time.Minute)
	r.sync()
	r.gh.set(func(f *fakeGitHub) { f.result.PRs = []github.PR{a, failing, n} })
	r.clock.Advance(time.Minute)
	r.sync()
	if ev := c.take(); !slices.Equal(types(ev), []string{homebase.TypeCIFailed}) {
		t.Fatalf("second failure = %v", types(ev))
	}
}

func TestARestoredSnapshotIsTheBaselineAfterARestart(t *testing.T) {
	a := pr("PR_a", 1, "acme/web", "feat/a", "main", "a")
	r, c := notifyRig(t, a)
	r.sync()
	c.take()

	// a new process: it loads the stored snapshot, so PR_a is known and PR_n is new
	n := pr("PR_n", 2, "acme/web", "feat/n", "main", "n")
	r.gh.set(func(f *fakeGitHub) { f.result.PRs = []github.PR{a, n} })
	r.p = r.newPoller(nil, nil)
	if err := r.p.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.clock.Advance(time.Minute)
	r.sync()
	ev := c.take()
	if len(ev) != 1 || ev[0].Type != homebase.TypePRNew || ev[0].Data["prId"] != "PR_n" {
		t.Fatalf("events after a restart = %+v", ev)
	}
}

func TestReconnectingGitHubDoesNotAnnounceEveryPRAsNew(t *testing.T) {
	r, c := notifyRig(t, pr("PR_a", 1, "acme/web", "feat/a", "main", "a"), pr("PR_b", 2, "acme/web", "feat/b", "main", "b"))
	r.sync()
	c.take()
	r.accounts.set(func(a *fakeAccounts) { a.tokenEr = auth.ErrNotConnected })
	r.clock.Advance(time.Minute)
	r.sync()
	r.accounts.set(func(a *fakeAccounts) { a.tokenEr = nil })
	r.clock.Advance(time.Minute)
	r.sync()
	if got := len(r.snapshot().Prs); got != 2 {
		t.Fatalf("snapshot has %d PRs", got)
	}
	if ev := c.take(); len(ev) != 0 {
		t.Fatalf("reconnect sent %v", types(ev))
	}
}

func TestAMergedPRAndTheTicketItMovedAreSent(t *testing.T) {
	a := pr("PR_a", 1, "acme/web", "feat/INP-1", "main", "Add login")
	b := pr("PR_b", 2, "acme/web", "feat/INP-2", "main", "b")
	r, c := notifyRig(t, a, b)
	r.putRules(syncRule("done", "merged", "done", "all"))
	r.allowTransitions("INP-1", "INP-2")
	r.sync()
	c.take()

	r.merge("PR_a")
	r.clock.Advance(time.Minute)
	r.sync()
	ev := c.take()
	got := map[string]homebase.Event{}
	for _, e := range ev {
		got[e.Type] = e
	}
	if len(ev) != 2 {
		t.Fatalf("events = %v", types(ev))
	}
	if e := got[homebase.TypePRMerged]; e.Key != "pr.merged:PR_a" || e.Data["source"] != "github" || e.Data["number"] != 1 || !strings.Contains(e.Title, "Add login") {
		t.Fatalf("merged event = %+v", e)
	}
	if e := got[homebase.TypeTicketMoved]; e.Data["ticket"] != "INP-1" || e.Data["status"] != "Done" || e.Data["source"] != "rule" || e.Data["url"] != "https://acme.atlassian.net/browse/INP-1" {
		t.Fatalf("moved event = %+v", e)
	}
	// and not again
	r.clock.Advance(time.Minute)
	r.sync()
	if ev := c.take(); len(ev) != 0 {
		t.Fatalf("repeat sent %v", types(ev))
	}
}

func TestAClosedPRIsNotAnnouncedAsMerged(t *testing.T) {
	a := pr("PR_a", 1, "acme/web", "feat/a", "main", "a")
	r, c := notifyRig(t, a, pr("PR_b", 2, "acme/web", "feat/b", "main", "b"))
	r.sync()
	c.take()
	r.gh.set(func(f *fakeGitHub) { f.result.PRs = []github.PR{a}; f.merged = nil })
	r.clock.Advance(time.Minute)
	r.sync()
	if ev := c.take(); len(ev) != 0 {
		t.Fatalf("a closed PR sent %v", types(ev))
	}
}

func TestNoNotifierMeansNothingChanges(t *testing.T) {
	r := newRig(t, pr("PR_a", 1, "acme/web", "feat/a", "main", "a"))
	r.sync()
	r.gh.set(func(f *fakeGitHub) {
		f.result.PRs = append(f.result.PRs, pr("PR_n", 2, "acme/web", "feat/n", "main", "n"))
	})
	r.clock.Advance(time.Minute)
	r.sync() // must not panic on a nil notifier
	if len(r.snapshot().Prs) != 2 {
		t.Fatal("refresh broke")
	}
}

func TestRefreshWithManyNewPRsStaysOneCallToTheNotifier(t *testing.T) {
	r, c := notifyRig(t, pr("PR_0", 1, "acme/web", "feat/0", "main", "0"))
	r.sync()
	c.take()
	prs := []github.PR{pr("PR_0", 1, "acme/web", "feat/0", "main", "0")}
	for i := 1; i <= 25; i++ {
		prs = append(prs, pr("PR_"+strconvI(i), i+1, "acme/web", "feat/"+strconvI(i), "main", "t"))
	}
	r.gh.set(func(f *fakeGitHub) { f.result.PRs = prs })
	r.clock.Advance(time.Minute)
	r.sync()
	r.p.Idle()
	if len(c.calls) != 1 || len(c.calls[0]) != 25 {
		t.Fatalf("calls = %d, first has %d events (the cap is the notifier's job)", len(c.calls), len(c.calls[0]))
	}
}

func strconvI(i int) string { return string(rune('a'+i/26)) + string(rune('a'+i%26)) }

func snapPR(id string, n int, ci gen.CiState) gen.SnapshotPr {
	return gen.SnapshotPr{Id: id, Number: n, Title: "t " + id, Repo: gen.SnapshotRepo{NameWithOwner: "o/r"}, Ci: gen.Ci{State: ci, Checks: []gen.Check{
		{Name: "build", State: gen.CheckStateFailing}, {Name: "lint", State: gen.CheckStatePassing},
	}}}
}

func TestDiffEvents(t *testing.T) {
	cases := []struct {
		name      string
		prev, cur []gen.SnapshotPr
		want      []string
	}{
		{"nothing", nil, nil, nil},
		{"same", []gen.SnapshotPr{snapPR("a", 1, gen.CiStatePassing)}, []gen.SnapshotPr{snapPR("a", 1, gen.CiStatePassing)}, nil},
		{"new pr", []gen.SnapshotPr{snapPR("a", 1, gen.CiStateNone)}, []gen.SnapshotPr{snapPR("a", 1, gen.CiStateNone), snapPR("b", 2, gen.CiStateNone)}, []string{"pr.new:b"}},
		{"removed pr", []gen.SnapshotPr{snapPR("a", 1, gen.CiStateNone)}, nil, nil},
		{"none to failing", []gen.SnapshotPr{snapPR("a", 1, gen.CiStateNone)}, []gen.SnapshotPr{snapPR("a", 1, gen.CiStateFailing)}, []string{"ci.failed:a"}},
		{"running to failing", []gen.SnapshotPr{snapPR("a", 1, gen.CiStateRunning)}, []gen.SnapshotPr{snapPR("a", 1, gen.CiStateFailing)}, []string{"ci.failed:a"}},
		{"passing to failing", []gen.SnapshotPr{snapPR("a", 1, gen.CiStatePassing)}, []gen.SnapshotPr{snapPR("a", 1, gen.CiStateFailing)}, []string{"ci.failed:a"}},
		{"failing stays failing", []gen.SnapshotPr{snapPR("a", 1, gen.CiStateFailing)}, []gen.SnapshotPr{snapPR("a", 1, gen.CiStateFailing)}, nil},
		{"failing to passing", []gen.SnapshotPr{snapPR("a", 1, gen.CiStateFailing)}, []gen.SnapshotPr{snapPR("a", 1, gen.CiStatePassing)}, nil},
		{"new pr already failing is only new", nil, []gen.SnapshotPr{snapPR("a", 1, gen.CiStateFailing)}, []string{"pr.new:a"}},
		{"both at once, in list order",
			[]gen.SnapshotPr{snapPR("a", 1, gen.CiStatePassing)},
			[]gen.SnapshotPr{snapPR("n", 9, gen.CiStateNone), snapPR("a", 1, gen.CiStateFailing)},
			[]string{"pr.new:n", "ci.failed:a"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, e := range poller.DiffEvents(c.prev, c.cur) {
				got = append(got, e.Type+":"+e.Data["prId"].(string))
			}
			if !slices.Equal(got, c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
	ev := poller.DiffEvents(nil, []gen.SnapshotPr{snapPR("a", 1, gen.CiStateNone)})
	if ev[0].Data["url"] != "https://github.com/o/r/pull/1" || ev[0].Title != "New PR o/r#1: t a" {
		t.Fatalf("event = %+v", ev[0])
	}
	ci := poller.DiffEvents([]gen.SnapshotPr{snapPR("a", 1, gen.CiStateNone)}, []gen.SnapshotPr{snapPR("a", 1, gen.CiStateFailing)})
	if f, _ := ci[0].Data["failing"].([]string); !slices.Equal(f, []string{"build"}) {
		t.Fatalf("failing checks = %v", ci[0].Data["failing"])
	}
}

func TestDiffable(t *testing.T) {
	ok := gen.Snapshot{Sources: gen.Sources{Github: gen.SourceStatus{State: "ok"}}}
	pending := gen.Snapshot{Sources: gen.Sources{Github: gen.SourceStatus{State: "pending"}}}
	warned := ok
	warned.Warnings = []gen.Warning{{Code: "github_incomplete"}}
	disc := gen.Snapshot{Sources: gen.Sources{Github: gen.SourceStatus{State: "disconnected"}}}
	for name, c := range map[string]struct {
		prev, cur gen.Snapshot
		want      bool
	}{
		"both ok":           {ok, ok, true},
		"first (baseline)":  {pending, ok, false},
		"after disconnect":  {disc, ok, false},
		"previous partial":  {warned, ok, false},
		"current partial":   {ok, warned, false},
		"github failed now": {ok, disc, false},
		"never connected":   {pending, pending, false},
	} {
		if got := poller.Diffable(c.prev, c.cur); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestMergedAndMovedEventsSkipWhatTheyCannotDescribe(t *testing.T) {
	prev := []gen.SnapshotPr{snapPR("a", 1, gen.CiStateNone)}
	ev := poller.MergedEvents(prev, []store.Resolution{
		{ID: "a", State: "merged"}, {ID: "gone", State: "merged"}, {ID: "a", State: "closed"},
	})
	if len(ev) != 1 || ev[0].Key != "pr.merged:a" {
		t.Fatalf("merged events = %+v", ev)
	}
	if poller.MergedEvents(prev, nil) != nil || poller.MovedEvents(nil, prev, nil) != nil {
		t.Fatal("nothing in, nothing out")
	}
	mv := poller.MovedEvents([]store.TicketStatus{{Ticket: "X-1", Status: "Done"}}, prev, nil)
	if len(mv) != 1 || mv[0].Title != "X-1 moved to Done" || mv[0].Data["url"] != nil {
		t.Fatalf("moved events = %+v", mv)
	}
}
