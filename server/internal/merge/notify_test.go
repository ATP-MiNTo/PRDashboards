package merge_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ATP-MiNTo/PRDashboards/server/internal/github"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/homebase"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/jira"
	"github.com/ATP-MiNTo/PRDashboards/server/internal/merge"
)

type capture struct {
	mu     sync.Mutex
	events []homebase.Event
	calls  int
}

func (c *capture) Notify(ev ...homebase.Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	c.events = append(c.events, ev...)
}

func (c *capture) labels() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, len(c.events))
	for i, e := range c.events {
		out[i] = e.Type
		if t, ok := e.Data["ticket"]; ok {
			out[i] += ":" + t.(string)
		}
	}
	return out
}

// withNotifier replaces the rig's service by one that tells n about what happened.
func (r *rig) withNotifier(n merge.Notifier) {
	r.svc = merge.New(merge.Config{
		GitHub: r.gh, Jira: r.jira, Store: r.store, Snapshot: r.snapshot, Accounts: r.accounts,
		Notifier: n, Publisher: r.events, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Clock: r.clock.Now,
	})
}

func TestMergeNotifiesTheMergeAndEveryTicketItMovedInOneCall(t *testing.T) {
	r := newRig(t, "INP-1", "INP-2", "INP-3")
	c := &capture{}
	r.withNotifier(c)
	r.jira.moveErr["INP-2"] = &jira.StatusError{Status: 500}
	res, err := r.svc.Merge(context.Background(), request(done("INP-1"), done("INP-2"), merge.Ticket{Key: "INP-3"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := c.labels(); !slices.Equal(got, []string{"pr.merged", "ticket.moved:INP-1"}) || c.calls != 1 {
		t.Fatalf("events %v in %d calls (a failed move and a ticket left alone send nothing)", got, c.calls)
	}
	m := c.events[0]
	if m.Key != "pr.merged:"+prID || m.Data["repo"] != "acme/web" || m.Data["number"] != 7 || m.Data["method"] != "squash" ||
		m.Data["source"] != "dashboard" || m.Data["url"] != "https://github.com/acme/web/pull/7" {
		t.Fatalf("merged event = %+v", m)
	}
	if mv := c.events[1]; mv.Data["status"] != "Done" || mv.Data["prId"] != prID || mv.Title != "INP-1 moved to Done" {
		t.Fatalf("moved event = %+v", mv)
	}
	if stepOf(t, res, merge.StepMerge, "").State != merge.StateOK {
		t.Fatal("merge step")
	}
}

func TestMergeThatNothingMergedSendsNothing(t *testing.T) {
	t.Run("refused", func(t *testing.T) {
		r := newRig(t)
		c := &capture{}
		r.withNotifier(c)
		r.gh.pr.Mergeable = "CONFLICTING"
		if _, err := r.svc.Merge(context.Background(), request()); err == nil {
			t.Fatal("want a refusal")
		}
		if c.calls != 0 {
			t.Fatalf("events %v", c.labels())
		}
	})
	t.Run("queued", func(t *testing.T) {
		r := newRig(t, "INP-1")
		c := &capture{}
		r.withNotifier(c)
		r.gh.mergeErr = fmt.Errorf("wrapped: %w", github.ErrEnqueued)
		if _, err := r.svc.Merge(context.Background(), request(done("INP-1"))); err != nil {
			t.Fatal(err)
		}
		if c.calls != 0 {
			t.Fatalf("a merge queue entry is not a merge: %v", c.labels())
		}
	})
	t.Run("github failure", func(t *testing.T) {
		r := newRig(t)
		c := &capture{}
		r.withNotifier(c)
		r.gh.mergeErr = errors.New("boom")
		_, _ = r.svc.Merge(context.Background(), request())
		if c.calls != 0 {
			t.Fatalf("events %v", c.labels())
		}
	})
}

func TestRetrySuccessNotifiesTheTicketMove(t *testing.T) {
	r := newRig(t, "INP-1")
	c := &capture{}
	r.withNotifier(c)
	r.jira.moveErr["INP-1"] = &jira.StatusError{Status: 503}
	res, err := r.svc.Merge(context.Background(), request(done("INP-1")))
	if err != nil {
		t.Fatal(err)
	}
	id := stepOf(t, res, merge.StepTransition, "INP-1").RetryID
	if got := c.labels(); !slices.Equal(got, []string{"pr.merged"}) {
		t.Fatalf("after the merge: %v", got)
	}
	if _, err := r.svc.Retry(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if got := c.labels(); len(got) != 1 {
		t.Fatalf("a failed retry sent %v", got)
	}
	delete(r.jira.moveErr, "INP-1")
	if _, err := r.svc.Retry(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if got := c.labels(); !slices.Equal(got, []string{"pr.merged", "ticket.moved:INP-1"}) {
		t.Fatalf("after the retry: %v", got)
	}
}

type sendLog struct {
	mu   sync.Mutex
	sent []homebase.Message
}

func (s *sendLog) ListReceivers(context.Context) ([]homebase.Receiver, error) { return nil, nil }
func (s *sendLog) Send(_ context.Context, m homebase.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, m)
	return nil
}
func (s *sendLog) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sent)
}

type noStore struct{}

func (noStore) NotificationRoutes(context.Context) ([]byte, error)   { return nil, nil }
func (noStore) SaveNotificationRoutes(context.Context, []byte) error { return nil }

// A pull request merged here is found merged by the poller a refresh later. The hub gets one message.
func TestAMergeMadeHereIsSentOnceEvenWhenThePollerSeesItToo(t *testing.T) {
	r := newRig(t)
	api := &sendLog{}
	hub := homebase.New(homebase.Options{API: api, Store: noStore{}})
	main := "illusion"
	if err := hub.SetRoutes(context.Background(), homebase.Routes{Main: &main, Types: map[string]homebase.Route{}}); err != nil {
		t.Fatal(err)
	}
	r.withNotifier(hub)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); hub.Run(ctx) }()
	defer func() { cancel(); <-done }()

	if _, err := r.svc.Merge(ctx, request()); err != nil {
		t.Fatal(err)
	}
	// what the poller's resolveLeft sends for the same pull request
	hub.Notify(homebase.MergedEvent(prID, "acme/web", 7, "title", "github", ""))
	if !within(5*time.Second, func() bool { return api.count() >= 1 }) {
		t.Fatal("no message reached the hub")
	}
	if within(100*time.Millisecond, func() bool { return api.count() > 1 }) {
		t.Fatalf("sent %d messages for one merge", api.count())
	}
	if api.sent[0].Type != homebase.TypePRMerged || api.sent[0].To != "illusion" {
		t.Fatalf("message = %+v", api.sent[0])
	}
}
