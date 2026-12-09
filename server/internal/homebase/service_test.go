package homebase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeAPI struct {
	mu       sync.Mutex
	list     []Receiver
	listErr  error
	listN    atomic.Int32
	gate     chan struct{}
	sent     []Message
	sendErrs []error // consumed one per Send
	sendCh   chan Message
}

func (f *fakeAPI) ListReceivers(context.Context) ([]Receiver, error) {
	f.listN.Add(1)
	if f.gate != nil {
		<-f.gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.list, f.listErr
}

func (f *fakeAPI) Send(_ context.Context, m Message) error {
	f.mu.Lock()
	f.sent = append(f.sent, m)
	var err error
	if len(f.sendErrs) > 0 {
		err, f.sendErrs = f.sendErrs[0], f.sendErrs[1:]
	}
	f.mu.Unlock()
	if f.sendCh != nil {
		f.sendCh <- m
	}
	return err
}

func (f *fakeAPI) messages() []Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Message(nil), f.sent...)
}

type memStore struct {
	mu  sync.Mutex
	raw []byte
	err error
}

func (m *memStore) NotificationRoutes(context.Context) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.raw, m.err
}

func (m *memStore) SaveNotificationRoutes(_ context.Context, raw []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	m.raw = raw
	return nil
}

type logBuf struct {
	mu sync.Mutex
	sb strings.Builder
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.sb.Write(p)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.sb.String()
}

func newSvc(t *testing.T, api *fakeAPI, st *memStore, clock func() time.Time) (*Service, *logBuf) {
	t.Helper()
	lb := &logBuf{}
	o := Options{Store: st, Log: slog.New(slog.NewTextHandler(lb, &slog.HandlerOptions{Level: slog.LevelDebug})), Clock: clock}
	if api != nil {
		o.API = api
	}
	s := New(o)
	if err := s.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s, lb
}

func TestReceiversCacheTTLAndSingleFlight(t *testing.T) {
	now := time.Unix(1000, 0)
	var cmu sync.Mutex
	clock := func() time.Time { cmu.Lock(); defer cmu.Unlock(); return now }
	api := &fakeAPI{list: []Receiver{{ID: "a", Accepts: []string{"pr.new"}}}, gate: make(chan struct{})}
	s, _ := newSvc(t, api, &memStore{}, clock)

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			l, err := s.Receivers(context.Background())
			if err != nil || len(l) != 1 {
				t.Errorf("Receivers = %v, %v", l, err)
			}
		}()
	}
	for api.listN.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	close(api.gate)
	wg.Wait()
	if n := api.listN.Load(); n != 1 {
		t.Fatalf("concurrent callers made %d hub calls, want 1", n)
	}
	if _, err := s.Receivers(context.Background()); err != nil || api.listN.Load() != 1 {
		t.Fatalf("a fresh cache must not call the hub (calls %d, err %v)", api.listN.Load(), err)
	}
	cmu.Lock()
	now = now.Add(ReceiversTTL + time.Second)
	cmu.Unlock()
	if _, err := s.Receivers(context.Background()); err != nil || api.listN.Load() != 2 {
		t.Fatalf("an expired cache must call the hub once more (calls %d, err %v)", api.listN.Load(), err)
	}
}

func TestReceiversCallerCannotMutateCacheAndErrorsAreNotCached(t *testing.T) {
	api := &fakeAPI{list: []Receiver{{ID: "a", Accepts: []string{"pr.new"}}}}
	s, _ := newSvc(t, api, &memStore{}, nil)
	l, _ := s.Receivers(context.Background())
	l[0].Accepts[0] = "mutated"
	l2, _ := s.Receivers(context.Background())
	if l2[0].Accepts[0] != "pr.new" {
		t.Fatal("cache shares memory with callers")
	}

	api2 := &fakeAPI{listErr: &Error{Status: 500}}
	s2, _ := newSvc(t, api2, &memStore{}, nil)
	for range 2 {
		if _, err := s2.Receivers(context.Background()); err == nil {
			t.Fatal("want an error")
		}
	}
	if api2.listN.Load() != 2 {
		t.Fatalf("a failure must not be cached, calls = %d", api2.listN.Load())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	api3 := &fakeAPI{gate: make(chan struct{})}
	s3, _ := newSvc(t, api3, &memStore{}, nil)
	if _, err := s3.Receivers(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled caller: %v", err)
	}
	close(api3.gate)
}

func TestDisabledService(t *testing.T) {
	s, _ := newSvc(t, nil, &memStore{}, nil)
	if s.Enabled() {
		t.Fatal("enabled without an API")
	}
	if _, err := s.Receivers(context.Background()); !errors.Is(err, ErrDisabled) {
		t.Fatalf("Receivers = %v", err)
	}
	s.Notify(Event{Type: TypePRNew, Title: "x"}) // must not panic or queue
	s.Run(context.Background())                  // returns at once
	if len(s.queue) != 0 {
		t.Fatal("disabled service queued a message")
	}
	r := s.Routes()
	if r.Main != nil || r.Types[TypePRNew].Mode != ModeMain {
		t.Fatalf("default routes = %+v", r)
	}
}

func TestRoutesLoadAndSet(t *testing.T) {
	st := &memStore{}
	s, _ := newSvc(t, &fakeAPI{}, st, nil)
	want := Routes{Main: ptr("illusion"), Types: map[string]Route{TypePRNew: {Mode: ModeCustom, To: []string{"a"}}}}
	if err := s.SetRoutes(context.Background(), want); err != nil {
		t.Fatal(err)
	}
	if got := s.Routes(); got.Main == nil || *got.Main != "illusion" || got.Types[TypePRNew].Mode != ModeCustom || got.Types[TypePRMerged].Mode != ModeMain {
		t.Fatalf("Routes = %+v", got)
	}
	// a restart reads it back once
	s2, _ := newSvc(t, &fakeAPI{}, st, nil)
	if got := s2.Routes(); got.Main == nil || *got.Main != "illusion" || got.Types[TypePRNew].To[0] != "a" {
		t.Fatalf("reloaded = %+v", got)
	}
	// an invalid set is refused and changes nothing
	bad := Routes{Types: map[string]Route{"nope": {Mode: ModeMain}}}
	if err := s.SetRoutes(context.Background(), bad); !errors.Is(err, ErrInvalidRoutes) {
		t.Fatalf("SetRoutes(bad) = %v", err)
	}
	if s.Routes().Main == nil {
		t.Fatal("a refused set changed the routes")
	}
	// a failing store keeps the memory copy as it was
	st.err = errors.New("disk")
	if err := s.SetRoutes(context.Background(), DefaultRoutes()); err == nil || s.Routes().Main == nil {
		t.Fatalf("store failure: err=%v main=%v", err, s.Routes().Main)
	}
}

func TestLoadIgnoresUnreadableRoutes(t *testing.T) {
	for _, raw := range []string{"{", `{"main":"Bad Id","types":{}}`, `{"types":{"x.y":{"mode":"main"}}}`} {
		s, lb := newSvc(t, &fakeAPI{}, &memStore{raw: []byte(raw)}, nil)
		if r := s.Routes(); r.Main != nil || r.Types[TypePRNew].Mode != ModeMain {
			t.Fatalf("%s: routes = %+v", raw, r)
		}
		if !strings.Contains(lb.String(), "unreadable") {
			t.Fatalf("%s: no warning: %s", raw, lb.String())
		}
	}
	st := &memStore{err: errors.New("db")}
	if err := New(Options{Store: st}).Load(context.Background()); err == nil {
		t.Fatal("a read failure must be returned")
	}
}

func TestNotifyRoutesDedupesAndCleans(t *testing.T) {
	api := &fakeAPI{list: []Receiver{{ID: "illusion", Accepts: []string{TypePRMerged}}}}
	s, _ := newSvc(t, api, &memStore{}, nil)
	_ = s.SetRoutes(context.Background(), Routes{Main: ptr("illusion"), Types: map[string]Route{
		TypePRMerged:    {Mode: ModeMain},
		TypePRNew:       {Mode: ModeMain},
		TypeCIFailed:    {Mode: ModeCustom, To: []string{"a", "b"}},
		TypeTicketMoved: {Mode: ModeOff},
	}})
	// the receivers are not known yet, so the main goes out for pr.new too
	s.Notify(Event{Type: TypePRNew, Title: "n"})
	if len(s.queue) != 1 {
		t.Fatalf("queued %d, want 1 (receivers unknown: the hub decides)", len(s.queue))
	}
	if _, err := s.Receivers(context.Background()); err != nil {
		t.Fatal(err)
	}
	for len(s.queue) > 0 {
		<-s.queue
	}
	s.Notify(
		Event{Type: TypePRNew, Title: "refused by the known list"},
		Event{Type: TypeTicketMoved, Title: "off"},
		Event{Type: TypeCIFailed, Title: "line1\nline2", Body: "b\x07", Priority: "high", Data: map[string]any{"k": 1}},
		Event{Type: TypePRMerged, Key: "pr.merged:1", Title: "m"},
		Event{Type: TypePRMerged, Key: "pr.merged:1", Title: "m again"},
	)
	var got []Message
	for len(s.queue) > 0 {
		got = append(got, (<-s.queue).msg)
	}
	if len(got) != 3 {
		t.Fatalf("messages = %+v", got)
	}
	if got[0].To != "a" || got[0].Title != "line1 line2" || got[0].Body != "b" || got[0].Priority != "high" || got[1].To != "b" {
		t.Fatalf("custom messages = %+v", got[:2])
	}
	if got[2].To != "illusion" || got[2].Type != TypePRMerged {
		t.Fatalf("merged message = %+v", got[2])
	}
	s.Notify(Event{Type: TypePRMerged, Key: "pr.merged:1", Title: "later"})
	if len(s.queue) != 0 {
		t.Fatal("a key already sent was queued again")
	}
}

func TestNotifyCapsPerTypeWithASummary(t *testing.T) {
	s, _ := newSvc(t, &fakeAPI{}, &memStore{}, nil)
	_ = s.SetRoutes(context.Background(), Routes{Main: ptr("m"), Types: map[string]Route{}})
	var evs []Event
	for i := range 25 {
		evs = append(evs, Event{Type: TypePRNew, Title: fmt.Sprint("pr ", i)})
	}
	s.Notify(evs...)
	if len(s.queue) != MaxPerType+1 {
		t.Fatalf("queued %d, want %d", len(s.queue), MaxPerType+1)
	}
}

func TestKeyMemoryIsBounded(t *testing.T) {
	s, _ := newSvc(t, &fakeAPI{}, &memStore{}, nil)
	for i := range seenKeys + 10 {
		s.firstSeen(fmt.Sprint("k", i))
	}
	if len(s.seen) != seenKeys {
		t.Fatalf("remembers %d keys, want %d", len(s.seen), seenKeys)
	}
	if !s.firstSeen("k0") {
		t.Fatal("the oldest key must have been forgotten")
	}
	if s.firstSeen(fmt.Sprint("k", seenKeys+9)) {
		t.Fatal("the newest key must still be remembered")
	}
}

func TestFullQueueDropsAndWarns(t *testing.T) {
	s, lb := newSvc(t, &fakeAPI{}, &memStore{}, nil)
	_ = s.SetRoutes(context.Background(), Routes{Main: ptr("m"), Types: map[string]Route{}})
	for range QueueSize / MaxPerType {
		var evs []Event
		for range MaxPerType {
			evs = append(evs, Event{Type: TypePRNew, Title: "x"})
		}
		s.Notify(evs...)
	}
	if len(s.queue) < QueueSize-MaxPerType {
		t.Fatalf("queue = %d", len(s.queue))
	}
	for range 3 {
		s.Notify(Event{Type: TypeCIFailed, Title: "x"}, Event{Type: TypeCIFailed, Title: "y"}, Event{Type: TypeCIFailed, Title: "z"})
	}
	if len(s.queue) != QueueSize {
		t.Fatalf("queue = %d, want full", len(s.queue))
	}
	if s.dropped.Load() == 0 || !strings.Contains(lb.String(), "queue full") {
		t.Fatalf("dropped=%d log=%q", s.dropped.Load(), lb.String())
	}
}

func runWorker(t *testing.T, s *Service) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.Run(ctx) }()
	return func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("worker did not stop on cancel")
		}
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestWorkerSendsInOrderAndStopsOnCancel(t *testing.T) {
	api := &fakeAPI{}
	s, _ := newSvc(t, api, &memStore{}, nil)
	_ = s.SetRoutes(context.Background(), Routes{Main: ptr("m"), Types: map[string]Route{}})
	stop := runWorker(t, s)
	s.Notify(Event{Type: TypePRNew, Title: "one"}, Event{Type: TypePRNew, Title: "two"}, Event{Type: TypeCIFailed, Title: "three"})
	waitFor(t, func() bool { return len(api.messages()) == 3 })
	m := api.messages()
	if m[0].Title != "one" || m[1].Title != "two" || m[2].Title != "three" || m[0].To != "m" {
		t.Fatalf("sent = %+v", m)
	}
	stop()
}

func TestWorkerHonoursRetryAfterOnce(t *testing.T) {
	api := &fakeAPI{sendErrs: []error{&Error{Status: 429, Code: "rate_limited", RetryAfter: 2 * time.Second}}}
	var waits []time.Duration
	var wmu sync.Mutex
	s, lb := newSvc(t, api, &memStore{}, nil)
	s.after = func(d time.Duration) <-chan time.Time {
		wmu.Lock()
		waits = append(waits, d)
		wmu.Unlock()
		c := make(chan time.Time, 1)
		c <- time.Now()
		return c
	}
	_ = s.SetRoutes(context.Background(), Routes{Main: ptr("m"), Types: map[string]Route{}})
	stop := runWorker(t, s)
	s.Notify(Event{Type: TypePRNew, Title: "one"})
	waitFor(t, func() bool { return len(api.messages()) == 2 })
	stop()
	wmu.Lock()
	defer wmu.Unlock()
	if len(waits) != 1 || waits[0] != 2*time.Second {
		t.Fatalf("waits = %v", waits)
	}
	if strings.Contains(lb.String(), "not sent") {
		t.Fatalf("a retry that worked must not warn: %s", lb.String())
	}
}

func TestWorkerDropsAfterASecondFailureAndLogsTheCode(t *testing.T) {
	api := &fakeAPI{sendErrs: []error{
		&Error{Status: 429, Code: "rate_limited", RetryAfter: time.Hour},
		&Error{Status: 429, Code: "rate_limited", RetryAfter: time.Hour},
		&Error{Status: 404, Code: "hub_unknown_receiver"},
		&Error{Status: 422, Code: "hub_type_not_accepted"},
		errors.New("connection refused"),
	}}
	s, lb := newSvc(t, api, &memStore{}, nil)
	var waited []time.Duration
	var wmu sync.Mutex
	s.after = func(d time.Duration) <-chan time.Time {
		wmu.Lock()
		waited = append(waited, d)
		wmu.Unlock()
		c := make(chan time.Time, 1)
		c <- time.Now()
		return c
	}
	_ = s.SetRoutes(context.Background(), Routes{Main: ptr("m"), Types: map[string]Route{}})
	stop := runWorker(t, s)
	for _, title := range []string{"a", "b", "c", "d"} {
		s.Notify(Event{Type: TypePRNew, Title: title})
	}
	// a: 429 then 429 (dropped, 2 sends); b: 404; c: 422; d: connection refused
	waitFor(t, func() bool { return len(api.messages()) == 5 })
	stop()
	out := lb.String()
	for _, want := range []string{"code=rate_limited", "code=hub_unknown_receiver", "code=unreachable", "level=DEBUG"} {
		if !strings.Contains(out, want) {
			t.Fatalf("log lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "level=WARN msg=\"homebase message not sent\" to=m type=pr.new code=hub_type_not_accepted") {
		t.Fatalf("hub_type_not_accepted must be debug only:\n%s", out)
	}
	wmu.Lock()
	defer wmu.Unlock()
	if len(waited) != 1 || waited[0] != MaxRetryWait {
		t.Fatalf("Retry-After must be capped at %v, waited %v", MaxRetryWait, waited)
	}
}
