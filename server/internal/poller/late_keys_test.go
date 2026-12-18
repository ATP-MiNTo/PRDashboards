package poller_test

import (
	"slices"
	"testing"
)

func TestKeysThatJoinAfterTheJiraStepAreLookedUpBeforeTheFlightResolves(t *testing.T) {
	r := newRig(t,
		pr("PR_a", 1, "acme/web", "feat/INP-1", "main", "a"),
		pr("PR_b", 2, "acme/web", "feat/INP-2", "main", "b"))
	r.sync()
	base := len(r.jira.searchLog())
	runs := *r.p.Status().Refreshes
	openBase, _ := r.gh.calls()
	r.jira.set(func(f *fakeJira) {
		f.onSearch = func() { r.p.TriggerAfterAction([]string{"INP-2"}) }
	})

	r.p.TriggerAfterAction([]string{"INP-1"})
	r.p.Idle()

	log := r.jira.searchLog()
	if len(log) != base+2 || !slices.Equal(log[base], []string{"INP-1"}) || !slices.Equal(log[base+1], []string{"INP-2"}) {
		t.Fatalf("the late key gets its own lookup in the same flight: %v", log[base:])
	}
	st := r.p.Status()
	if st.Running || *st.Refreshes != runs+2 {
		t.Fatalf("both runs are counted and the flight ended: running %v, runs %d, want %d", st.Running, *st.Refreshes, runs+2)
	}
	if open, _ := r.gh.calls(); open != openBase+1 {
		t.Fatalf("only the first run asks GitHub, not the follow-up: %d calls", open)
	}
}

func TestNoFollowUpRunWithoutLateKeys(t *testing.T) {
	r := newRig(t, pr("PR_a", 1, "acme/web", "feat/INP-1", "main", "a"))
	r.sync()
	base := len(r.jira.searchLog())
	runs := *r.p.Status().Refreshes

	r.p.TriggerAfterAction([]string{"INP-1"})
	r.p.Idle()

	if log := r.jira.searchLog(); len(log) != base+1 {
		t.Fatalf("one lookup for the acted key: %v", log[base:])
	}
	if got := *r.p.Status().Refreshes; got != runs+1 {
		t.Fatalf("one run: %d, want %d", got, runs+1)
	}
}
