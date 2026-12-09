package homebase

import (
	"context"
	"slices"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// ReceiversTTL is how long the receivers list is reused before the hub is asked again.
const ReceiversTTL = 30 * time.Second

const receiversCallTimeout = 10 * time.Second

// Lister is the hub call the cache makes.
type Lister interface {
	ListReceivers(ctx context.Context) ([]Receiver, error)
}

// receivers caches the hub's list for 30 seconds. Concurrent callers share one call, and a call
// is not cancelled by the caller that happened to start it.
type receivers struct {
	src   Lister
	clock func() time.Time

	sf singleflight.Group

	mu   sync.Mutex
	list []Receiver
	at   time.Time
	ok   bool
}

func clone(in []Receiver) []Receiver {
	out := make([]Receiver, len(in))
	for i, r := range in {
		r.Accepts = slices.Clone(r.Accepts)
		out[i] = r
	}
	return out
}

func (c *receivers) fresh() ([]Receiver, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ok && c.clock().Sub(c.at) < ReceiversTTL {
		return clone(c.list), true
	}
	return nil, false
}

// Get returns the list, from the cache while it is younger than the TTL.
func (c *receivers) Get(ctx context.Context) ([]Receiver, error) {
	if l, ok := c.fresh(); ok {
		return l, nil
	}
	ch := c.sf.DoChan("receivers", func() (any, error) {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), receiversCallTimeout)
		defer cancel()
		l, err := c.src.ListReceivers(cctx)
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		c.list, c.at, c.ok = l, c.clock(), true
		c.mu.Unlock()
		return l, nil
	})
	select {
	case r := <-ch:
		if r.Err != nil {
			return nil, r.Err
		}
		return clone(r.Val.([]Receiver)), nil //nolint:forcetypeassert // the function above returns a []Receiver
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	}
}

// Known is the last list the hub gave, however old, and whether there was one. It makes no call.
func (c *receivers) Known() ([]Receiver, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return clone(c.list), c.ok
}
