package update

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// Schedule of the automatic checks.
const (
	FirstCheckDelay = 10 * time.Second
	CheckInterval   = 24 * time.Hour
)

// Limits of what the shell may tell the app.
const (
	MaxNotesBytes   = 512 << 10
	MaxMessageRunes = 200
)

// State is where the update flow is.
type State string

// The states of the flow.
const (
	Idle       State = "idle"
	Checking   State = "checking"
	None       State = "none"
	Available  State = "available"
	Installing State = "installing"
	Error      State = "error"
)

// Commands the service sends to the shell.
const (
	CmdCheck   = "check"
	CmdInstall = "install"
)

// Fixed texts of the state, shown when the shell gives none.
const (
	msgFailed   = "The update check failed."
	msgNoShell  = "The app could not reach its update helper."
	msgNotFound = "The update could not be started."
)

// Typed refusals.
var (
	ErrUnsupported    = errors.New("updates are not supported in this run")
	ErrNotInstallable = errors.New("this copy cannot install updates")
	ErrNoUpdate       = errors.New("no update is available")
	ErrBusy           = errors.New("a merge, a transition or a refresh is running")
	ErrInvalidInput   = errors.New("invalid update state from the shell")
)

// Shell receives the commands for the shell. Send must not block for long.
type Shell interface{ Send(cmd string) error }

// Store keeps the version at which the automatic checks were paused. An empty value means not paused.
type Store interface {
	UpdatePausedVersion(ctx context.Context) (string, error)
	SaveUpdatePausedVersion(ctx context.Context, version string) error
}

// Publisher announces a state change to the browsers.
type Publisher interface {
	Publish(event string, payload any) error
}

// EventName is the SSE event that carries the state.
const EventName = "update"

// Options holds the collaborators of a Service. Clock and After are injected by tests.
type Options struct {
	// Supported is true only in desktop mode. Installable is false when HomeBase runs the app.
	Supported, Installable bool
	Current                string
	Shell                  Shell
	Store                  Store
	Publisher              Publisher
	// Busy functions say whether work that an update restart would cut off is running.
	Busy  []func() bool
	Log   *slog.Logger
	Clock func() time.Time
	After func(time.Duration) <-chan time.Time
}

// Snapshot is the state as GET /api/update and the update event carry it.
type Snapshot struct {
	Supported   bool       `json:"supported"`
	Installable bool       `json:"installable"`
	State       State      `json:"state"`
	Current     string     `json:"current"`
	Latest      *string    `json:"latest"`
	Entries     []Entry    `json:"entries"`
	Paused      bool       `json:"paused"`
	LastChecked *time.Time `json:"lastChecked"`
	Message     string     `json:"message"`
}

// Input is an "update-state" message from the shell, already decoded.
type Input struct {
	State   string
	Version string
	Date    string
	Notes   string
	Message string
}

// Service holds the update state in memory.
type Service struct {
	o Options

	mu          sync.Mutex
	state       State
	latest      *string
	entries     []Entry
	paused      bool
	lastChecked *time.Time
	message     string
}

// New creates a service. Call Load once, then Run in a goroutine.
func New(o Options) *Service {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	if o.After == nil {
		o.After = time.After
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{o: o, state: Idle, entries: []Entry{}}
}

// Load reads the pause. A pause made at another version than the running one is cleared and its
// key removed: the next installed update resumes the automatic checks.
func (s *Service) Load(ctx context.Context) error {
	if !s.o.Supported || s.o.Store == nil {
		return nil
	}
	v, err := s.o.Store.UpdatePausedVersion(ctx)
	if err != nil {
		return err
	}
	if v == "" {
		return nil
	}
	if v != s.o.Current {
		return s.o.Store.SaveUpdatePausedVersion(ctx, "")
	}
	s.mu.Lock()
	s.paused = true
	s.mu.Unlock()
	return nil
}

// Snapshot returns the current state.
func (s *Service) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked()
}

func (s *Service) snapshotLocked() Snapshot {
	snap := Snapshot{
		Supported:   s.o.Supported,
		Installable: s.o.Installable,
		State:       s.state,
		Current:     s.o.Current,
		Entries:     append([]Entry{}, s.entries...),
		Paused:      s.paused,
		Message:     s.message,
	}
	if s.latest != nil {
		l := *s.latest
		snap.Latest = &l
	}
	if s.lastChecked != nil {
		t := *s.lastChecked
		snap.LastChecked = &t
	}
	return snap
}

// publishLocked announces the state. The hub never blocks, so holding the lock keeps events in order.
func (s *Service) publishLocked() Snapshot {
	snap := s.snapshotLocked()
	if s.o.Publisher != nil {
		if err := s.o.Publisher.Publish(EventName, snap); err != nil {
			s.o.Log.Warn("publish update state", "err", err)
		}
	}
	return snap
}

// Run sends one automatic check after FirstCheckDelay and then one every CheckInterval, only when
// updates are supported and not paused. It returns when ctx ends.
func (s *Service) Run(ctx context.Context) {
	if !s.o.Supported {
		return
	}
	wait := FirstCheckDelay
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.o.After(wait):
		}
		wait = CheckInterval
		s.mu.Lock()
		paused := s.paused
		s.mu.Unlock()
		if !paused {
			if _, err := s.Check(); err != nil {
				s.o.Log.Warn("automatic update check failed", "err", err)
			}
		}
	}
}

// Check asks the shell to check for an update, also when paused. While a check or an install is
// running it does nothing and returns the state.
func (s *Service) Check() (Snapshot, error) {
	if !s.o.Supported {
		return s.Snapshot(), ErrUnsupported
	}
	s.mu.Lock()
	if s.state == Checking || s.state == Installing {
		defer s.mu.Unlock()
		return s.snapshotLocked(), nil
	}
	s.state, s.message = Checking, ""
	snap := s.publishLocked()
	s.mu.Unlock()
	if err := s.send(CmdCheck); err != nil {
		return s.fail(msgNoShell, Checking), nil
	}
	return snap, nil
}

// fail moves from the expected state to error, unless the shell already answered.
func (s *Service) fail(msg string, from State) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != from {
		return s.snapshotLocked()
	}
	s.state, s.message = Error, msg
	return s.publishLocked()
}

func (s *Service) send(cmd string) error {
	if s.o.Shell == nil {
		return errors.New("no shell")
	}
	return s.o.Shell.Send(cmd)
}

// Install asks the shell to install the available update.
func (s *Service) Install() (Snapshot, error) {
	switch {
	case !s.o.Supported:
		return s.Snapshot(), ErrUnsupported
	case !s.o.Installable:
		return s.Snapshot(), ErrNotInstallable
	}
	s.mu.Lock()
	switch {
	case s.state == Installing:
		defer s.mu.Unlock()
		return s.snapshotLocked(), ErrBusy
	case s.state != Available:
		defer s.mu.Unlock()
		return s.snapshotLocked(), ErrNoUpdate
	}
	for _, busy := range s.o.Busy {
		if busy != nil && busy() {
			defer s.mu.Unlock()
			return s.snapshotLocked(), ErrBusy
		}
	}
	s.state, s.message = Installing, ""
	snap := s.publishLocked()
	s.mu.Unlock()
	if err := s.send(CmdInstall); err != nil {
		return s.fail(msgNotFound, Installing), nil
	}
	return snap, nil
}

// SetPaused stores and applies the pause of the automatic checks. The stored value is the running
// version, so that Load can tell a later version from this one.
func (s *Service) SetPaused(ctx context.Context, paused bool) (Snapshot, error) {
	if !s.o.Supported {
		return s.Snapshot(), ErrUnsupported
	}
	v := ""
	if paused {
		v = s.o.Current
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.o.Store != nil {
		if err := s.o.Store.SaveUpdatePausedVersion(ctx, v); err != nil {
			return s.snapshotLocked(), err
		}
	}
	s.paused = paused
	return s.publishLocked(), nil
}

// Apply takes an "update-state" message from the shell. An invalid message changes nothing.
func (s *Service) Apply(in Input) error {
	if !s.o.Supported {
		return ErrUnsupported
	}
	if len(in.Notes) > MaxNotesBytes {
		return ErrInvalidInput
	}
	state := State(in.State)
	var latest Version
	if state == Available {
		var err error
		if latest, err = ParseVersion(in.Version); err != nil {
			return ErrInvalidInput
		}
	}
	switch state {
	case Checking, None, Available, Installing, Error:
	default:
		return ErrInvalidInput
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.o.Clock()
	if state == Available {
		if cur, err := ParseVersion(s.o.Current); err == nil && Compare(latest, cur) <= 0 {
			state = None
		}
	}
	switch state {
	case Available:
		v := latest.String()
		s.latest = &v
		s.entries = Entries(in.Notes, s.o.Current, v)
	case None:
		s.latest, s.entries = nil, []Entry{}
	}
	s.state = state
	s.message = ""
	switch state {
	case Error:
		s.message = clean(in.Message, MaxMessageRunes)
		if s.message == "" {
			s.message = msgFailed
		}
	}
	if state == None || state == Available || state == Error {
		s.lastChecked = &now
	}
	s.publishLocked()
	return nil
}
