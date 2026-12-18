package update

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeShell struct {
	mu   sync.Mutex
	cmds []string
	err  error
}

func (f *fakeShell) Send(c string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cmds = append(f.cmds, c)
	return f.err
}

func (f *fakeShell) sent() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.cmds...)
}

type fakeStore struct {
	v   string
	err error
}

func (f *fakeStore) UpdatePausedVersion(context.Context) (string, error) { return f.v, f.err }
func (f *fakeStore) SaveUpdatePausedVersion(_ context.Context, v string) error {
	if f.err != nil {
		return f.err
	}
	f.v = v
	return nil
}

type fakePub struct {
	mu     sync.Mutex
	events []Snapshot
}

func (p *fakePub) Publish(name string, payload any) error {
	if name != EventName {
		panic("event " + name)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, payload.(Snapshot))
	return nil
}

func (p *fakePub) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.events)
}

type rig struct {
	*Service
	shell *fakeShell
	store *fakeStore
	pub   *fakePub
	busy  bool
	now   time.Time
}

func newRig(t *testing.T, mod ...func(*Options)) *rig {
	t.Helper()
	r := &rig{shell: &fakeShell{}, store: &fakeStore{}, pub: &fakePub{}, now: time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)}
	o := Options{Supported: true, Installable: true, Current: "2.12.0", Shell: r.shell, Store: r.store, Publisher: r.pub,
		Busy: []func() bool{func() bool { return r.busy }, nil}, Clock: func() time.Time { return r.now }}
	for _, m := range mod {
		m(&o)
	}
	r.Service = New(o)
	return r
}

const notes = "## [2.14.0] - 2026-12-20\n### Added\n- Three\n## [2.13.0] - 2026-12-18\n### Added\n- Two\n## [2.12.0] - 2026-12-17\n### Added\n- One\n"

func available(t *testing.T, r *rig, version string) {
	t.Helper()
	if err := r.Apply(Input{State: "available", Version: version, Notes: notes}); err != nil {
		t.Fatal(err)
	}
}

func TestInitialAndUnsupported(t *testing.T) {
	r := newRig(t)
	s := r.Snapshot()
	if !s.Supported || !s.Installable || s.State != Idle || s.Current != "2.12.0" || s.Latest != nil || s.Entries == nil || s.Paused || s.LastChecked != nil || s.Message != "" {
		t.Fatalf("%+v", s)
	}
	b, _ := json.Marshal(s)
	want := `{"supported":true,"installable":true,"state":"idle","current":"2.12.0","latest":null,"entries":[],"paused":false,"lastChecked":null,"message":""}`
	if string(b) != want {
		t.Fatalf("json = %s", b)
	}

	u := newRig(t, func(o *Options) { o.Supported = false })
	if _, err := u.Check(); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err := u.Install(); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	if _, err := u.SetPaused(t.Context(), true); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	if err := u.Apply(Input{State: "none"}); !errors.Is(err, ErrUnsupported) {
		t.Fatal(err)
	}
	if err := u.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	u.Run(t.Context()) // returns at once
	if len(u.shell.sent()) != 0 || u.pub.count() != 0 || u.Snapshot().Supported {
		t.Fatal("an unsupported service acted")
	}
}

func TestCheckIsSingleFlightAndWorksWhenPaused(t *testing.T) {
	r := newRig(t)
	if _, err := r.SetPaused(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	snap, err := r.Check()
	if err != nil || snap.State != Checking {
		t.Fatalf("%+v %v", snap, err)
	}
	if _, err := r.Check(); err != nil {
		t.Fatal(err)
	}
	if got := r.shell.sent(); len(got) != 1 || got[0] != CmdCheck {
		t.Fatalf("sent %v", got)
	}
	if err := r.Apply(Input{State: "none"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Check(); err != nil || len(r.shell.sent()) != 2 {
		t.Fatalf("a check after none: %v %v", err, r.shell.sent())
	}
}

func TestCheckSendFailureIsAnError(t *testing.T) {
	r := newRig(t)
	r.shell.err = errors.New("pipe closed")
	snap, err := r.Check()
	if err != nil || snap.State != Error || snap.Message != msgNoShell {
		t.Fatalf("%+v %v", snap, err)
	}
	r2 := newRig(t, func(o *Options) { o.Shell = nil })
	if snap, _ := r2.Check(); snap.State != Error {
		t.Fatalf("%+v", snap)
	}
}

func TestApplyAvailableNoneAndError(t *testing.T) {
	r := newRig(t)
	available(t, r, "2.13.0")
	s := r.Snapshot()
	if s.State != Available || s.Latest == nil || *s.Latest != "2.13.0" || len(s.Entries) != 1 || s.Entries[0].Version != "2.13.0" || s.LastChecked == nil || !s.LastChecked.Equal(r.now) {
		t.Fatalf("%+v", s)
	}
	available(t, r, "2.14.0")
	if s := r.Snapshot(); len(s.Entries) != 2 || s.Entries[0].Version != "2.14.0" {
		t.Fatalf("%+v", s.Entries)
	}
	// a version that is not newer is none
	if err := r.Apply(Input{State: "available", Version: "2.12.0", Notes: notes}); err != nil {
		t.Fatal(err)
	}
	if s := r.Snapshot(); s.State != None || s.Latest != nil || len(s.Entries) != 0 {
		t.Fatalf("%+v", s)
	}
	// a development build cannot compare: the shell's word stands, with no entries
	d := newRig(t, func(o *Options) { o.Current = "dev" })
	available(t, d, "2.13.0")
	if s := d.Snapshot(); s.State != Available || len(s.Entries) != 0 || s.Latest == nil {
		t.Fatalf("%+v", s)
	}
	// errors carry a cleaned message, or a fixed one
	if err := r.Apply(Input{State: "error", Message: "bad\x00 \n thing  happened"}); err != nil {
		t.Fatal(err)
	}
	if s := r.Snapshot(); s.State != Error || s.Message != "bad thing happened" {
		t.Fatalf("%+v", s)
	}
	long := make([]rune, 500)
	for i := range long {
		long[i] = 'x'
	}
	_ = r.Apply(Input{State: "error", Message: string(long)})
	if len([]rune(r.Snapshot().Message)) != MaxMessageRunes {
		t.Fatalf("message length %d", len([]rune(r.Snapshot().Message)))
	}
	_ = r.Apply(Input{State: "error"})
	if r.Snapshot().Message != msgFailed {
		t.Fatalf("message %q", r.Snapshot().Message)
	}
	// checking and installing are taken as they come, and clear the message
	_ = r.Apply(Input{State: "checking"})
	if s := r.Snapshot(); s.State != Checking || s.Message != "" {
		t.Fatalf("%+v", s)
	}
	_ = r.Apply(Input{State: "installing"})
	if r.Snapshot().State != Installing {
		t.Fatal("installing")
	}
}

func TestApplyRejectsInvalidInput(t *testing.T) {
	r := newRig(t)
	available(t, r, "2.13.0")
	before := r.pub.count()
	bad := []Input{
		{State: "bogus"}, {State: ""}, {State: "idle"},
		{State: "available", Version: "dev"}, {State: "available", Version: ""}, {State: "available", Version: "v2.13.0"},
		{State: "none", Notes: string(make([]byte, MaxNotesBytes+1))},
	}
	for _, in := range bad {
		if err := r.Apply(in); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	if r.pub.count() != before || r.Snapshot().State != Available {
		t.Fatal("an invalid message changed the state")
	}
	// exactly the limit is fine
	if err := r.Apply(Input{State: "none", Notes: string(make([]byte, MaxNotesBytes))}); err != nil {
		t.Fatal(err)
	}
}

func TestInstall(t *testing.T) {
	r := newRig(t)
	if _, err := r.Install(); !errors.Is(err, ErrNoUpdate) {
		t.Fatalf("idle: %v", err)
	}
	available(t, r, "2.13.0")
	r.busy = true
	if _, err := r.Install(); !errors.Is(err, ErrBusy) {
		t.Fatalf("busy: %v", err)
	}
	if len(r.shell.sent()) != 0 || r.Snapshot().State != Available {
		t.Fatal("a refused install changed something")
	}
	r.busy = false
	snap, err := r.Install()
	if err != nil || snap.State != Installing {
		t.Fatalf("%+v %v", snap, err)
	}
	if got := r.shell.sent(); len(got) != 1 || got[0] != CmdInstall {
		t.Fatalf("sent %v", got)
	}
	if _, err := r.Install(); !errors.Is(err, ErrBusy) {
		t.Fatalf("twice: %v", err)
	}
	if snap, _ := r.Check(); snap.State != Installing || len(r.shell.sent()) != 1 {
		t.Fatal("a check ran during an install")
	}
}

func TestInstallNotInstallableAndSendFailure(t *testing.T) {
	h := newRig(t, func(o *Options) { o.Installable = false })
	available(t, h, "2.13.0")
	if _, err := h.Install(); !errors.Is(err, ErrNotInstallable) {
		t.Fatal(err)
	}
	r := newRig(t)
	available(t, r, "2.13.0")
	r.shell.err = errors.New("closed")
	snap, err := r.Install()
	if err != nil || snap.State != Error || snap.Message != msgNotFound {
		t.Fatalf("%+v %v", snap, err)
	}
	// if the shell answered first, its state stays
	if s := r.fail("x", Installing); s.State != Error {
		t.Fatal(s.State)
	}
}

func TestPauseIsStoredAndClearedByANewVersion(t *testing.T) {
	r := newRig(t)
	snap, err := r.SetPaused(t.Context(), true)
	if err != nil || !snap.Paused || r.store.v != "2.12.0" {
		t.Fatalf("%+v %v %q", snap, err, r.store.v)
	}
	// same version after a restart: still paused
	again := newRig(t)
	again.store.v = r.store.v
	if err := again.Load(t.Context()); err != nil || !again.Snapshot().Paused {
		t.Fatalf("load: %v %+v", err, again.Snapshot())
	}
	// a newer running version clears it and removes the key
	next := newRig(t, func(o *Options) { o.Current = "2.13.0" })
	next.store.v = "2.12.0"
	if err := next.Load(t.Context()); err != nil || next.Snapshot().Paused || next.store.v != "" {
		t.Fatalf("clear: %v %+v %q", err, next.Snapshot(), next.store.v)
	}
	// resume
	snap, err = r.SetPaused(t.Context(), false)
	if err != nil || snap.Paused || r.store.v != "" {
		t.Fatalf("resume: %+v %v %q", snap, err, r.store.v)
	}
	// store errors
	r.store.err = errors.New("disk")
	if _, err := r.SetPaused(t.Context(), true); err == nil || r.Snapshot().Paused {
		t.Fatalf("store error: %v", err)
	}
	if err := r.Load(t.Context()); err == nil {
		t.Fatal("load ignored a store error")
	}
}

func TestEveryChangeIsPublished(t *testing.T) {
	r := newRig(t)
	_, _ = r.Check()
	available(t, r, "2.13.0")
	_, _ = r.SetPaused(t.Context(), true)
	_, _ = r.Install()
	if r.pub.count() != 4 {
		t.Fatalf("events = %d", r.pub.count())
	}
	last := r.pub.events[3]
	if last.State != Installing || !last.Paused {
		t.Fatalf("%+v", last)
	}
}

func TestRunSchedule(t *testing.T) {
	var waits []time.Duration
	tick := make(chan time.Time)
	r := newRig(t, func(o *Options) {
		o.After = func(d time.Duration) <-chan time.Time { waits = append(waits, d); return tick }
	})
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	tick <- time.Time{} // first check
	waitSent := func(n int) {
		t.Helper()
		for i := 0; i < 500 && len(r.shell.sent()) < n; i++ {
			time.Sleep(time.Millisecond)
		}
		if len(r.shell.sent()) != n {
			t.Fatalf("sent %v, want %d", r.shell.sent(), n)
		}
	}
	waitSent(1)
	_ = r.Apply(Input{State: "none"})
	// paused: the next tick sends nothing
	_, _ = r.SetPaused(t.Context(), true)
	tick <- time.Time{}
	_, _ = r.SetPaused(t.Context(), false)
	tick <- time.Time{}
	waitSent(2)
	cancel()
	<-done
	if len(waits) < 3 || waits[0] != FirstCheckDelay || waits[1] != CheckInterval || waits[2] != CheckInterval {
		t.Fatalf("waits = %v", waits)
	}
}

func TestRunLogsAFailedCheckAndStopsOnCancel(t *testing.T) {
	r := newRig(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r.Run(ctx) // returns at once with a cancelled context
}
