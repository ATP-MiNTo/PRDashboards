package homebase

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
)

// Queue and retry limits.
const (
	// QueueSize is how many messages wait for the worker; more are dropped with a warning.
	QueueSize = 256
	// MaxRetryWait caps how long the worker honours a Retry-After.
	MaxRetryWait = 30 * time.Second
	// seenKeys is how many recent event keys are remembered to send an event once.
	seenKeys = 1024
)

// ErrDisabled means the hub address and token were not given (or were refused) at start.
var ErrDisabled = errors.New("homebase notifications are off")

// API is the hub as the service uses it. Client implements it.
type API interface {
	Lister
	Send(ctx context.Context, m Message) error
}

// RouteStore keeps the routes JSON in the settings table.
type RouteStore interface {
	NotificationRoutes(ctx context.Context) ([]byte, error)
	SaveNotificationRoutes(ctx context.Context, raw []byte) error
}

// Options holds the collaborators of a Service. A nil API means notifications are off. Clock and
// After are injected by tests.
type Options struct {
	API   API
	Store RouteStore
	Log   *slog.Logger
	Clock func() time.Time
	After func(time.Duration) <-chan time.Time
}

type item struct{ msg Message }

// Service is the notification side of this app: the routes (kept in memory after one read at
// start), the receivers cache and the queue that a single worker sends from. Sending never blocks
// the caller.
type Service struct {
	api   API
	store RouteStore
	log   *slog.Logger
	after func(time.Duration) <-chan time.Time
	cache *receivers

	routes atomic.Pointer[Routes]
	putMu  sync.Mutex

	queue   chan item
	dropped atomic.Int64

	seenMu sync.Mutex
	seen   map[string]struct{}
	ring   []string
	next   int
}

// New creates a service. Call Load once, then Run in a goroutine when it is enabled.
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
	s := &Service{
		api: o.API, store: o.Store, log: o.Log, after: o.After,
		queue: make(chan item, QueueSize),
		seen:  make(map[string]struct{}, seenKeys), ring: make([]string, seenKeys),
	}
	if o.API != nil {
		s.cache = &receivers{src: o.API, clock: o.Clock}
	}
	d := DefaultRoutes()
	s.routes.Store(&d)
	return s
}

// Enabled says whether messages are sent at all.
func (s *Service) Enabled() bool { return s.api != nil }

// Load reads the stored routes once. A missing setting is the default; an unreadable one is
// replaced by the default in memory (and by the next save), with a warning.
func (s *Service) Load(ctx context.Context) error {
	raw, err := s.store.NotificationRoutes(ctx)
	if err != nil {
		return err
	}
	if raw == nil {
		return nil
	}
	var r Routes
	if err := json.Unmarshal(raw, &r); err != nil || r.Validate() != nil {
		s.log.WarnContext(ctx, "stored notification routes are unreadable, using the defaults")
		return nil
	}
	n := r.Normalize()
	s.routes.Store(&n)
	return nil
}

// Routes returns a copy of the routes in memory.
func (s *Service) Routes() Routes { return s.routes.Load().Normalize() }

// SetRoutes validates, stores and applies the routes. Apps that are not receivers now are kept.
func (s *Service) SetRoutes(ctx context.Context, r Routes) error {
	if err := r.Validate(); err != nil {
		return err
	}
	r = r.Normalize()
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	s.putMu.Lock()
	defer s.putMu.Unlock()
	if err := s.store.SaveNotificationRoutes(ctx, raw); err != nil {
		return err
	}
	s.routes.Store(&r)
	return nil
}

// Receivers lists the apps the hub offers, from a cache of 30 seconds shared by concurrent callers.
func (s *Service) Receivers(ctx context.Context) ([]Receiver, error) {
	if s.api == nil {
		return nil, ErrDisabled
	}
	return s.cache.Get(ctx)
}

// firstSeen records key and says whether it is new. The newest seenKeys keys are remembered.
func (s *Service) firstSeen(key string) bool {
	s.seenMu.Lock()
	defer s.seenMu.Unlock()
	if _, dup := s.seen[key]; dup {
		return false
	}
	if old := s.ring[s.next]; old != "" {
		delete(s.seen, old)
	}
	s.ring[s.next], s.next = key, (s.next+1)%len(s.ring)
	s.seen[key] = struct{}{}
	return true
}

// Notify routes events and queues the messages. It never blocks and never fails: a full queue drops
// the message with a warning. An event with a key that was already sent is skipped. More than
// MaxPerType events of one type become that many messages and one summary.
func (s *Service) Notify(events ...Event) {
	if s.api == nil || len(events) == 0 {
		return
	}
	fresh := make([]Event, 0, len(events))
	for _, e := range events {
		if e.Key == "" || s.firstSeen(e.Key) {
			fresh = append(fresh, e)
		}
	}
	routes := s.routes.Load()
	known, have := s.cache.Known()
	var dropped int
	for _, e := range Cap(fresh, MaxPerType) {
		for _, to := range Recipients(*routes, e.Type, known, have) {
			m := Message{
				To: to, Type: e.Type, Priority: e.Priority,
				Title: cleanTitle(e.Title, Label(e.Type)), Body: cleanBody(e.Body), Data: e.Data,
			}
			select {
			case s.queue <- item{m}:
			default:
				dropped++
			}
		}
	}
	if dropped > 0 {
		total := s.dropped.Add(int64(dropped))
		s.log.Warn("homebase queue full, messages dropped", "dropped", dropped, "total", total)
	}
}

// Run sends the queued messages one at a time until ctx ends. Messages still queued then are
// dropped.
func (s *Service) Run(ctx context.Context) {
	if s.api == nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case it := <-s.queue:
			s.deliver(ctx, it.msg)
		}
	}
}

// deliver sends one message. A 429 with Retry-After is waited out once; every other failure is
// logged with the hub's code and dropped, because the hub keeps what it accepted for receivers
// that are not running.
func (s *Service) deliver(ctx context.Context, m Message) {
	err := s.api.Send(ctx, m)
	var he *Error
	if errors.As(err, &he) && he.Status == 429 && he.RetryAfter > 0 {
		wait := min(he.RetryAfter, MaxRetryWait)
		select {
		case <-s.after(wait):
		case <-ctx.Done():
			return
		}
		err = s.api.Send(ctx, m)
	}
	if err == nil || ctx.Err() != nil {
		return
	}
	code := "unreachable"
	if errors.As(err, &he) {
		code = he.Code
		if code == "" {
			code = "unknown"
		}
		if code == "hub_type_not_accepted" {
			s.log.DebugContext(ctx, "homebase receiver does not take this type", "to", m.To, "type", m.Type, "code", code)
			return
		}
	}
	s.log.WarnContext(ctx, "homebase message not sent", "to", m.To, "type", m.Type, "code", code)
}
