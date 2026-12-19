package health

import (
	"context"
	"sync"
	"time"
)

// DefaultCacheTTL is how long a readiness result is reused. /readyz is public
// and exempt from rate limiting (probes must not be throttled), so without the
// cache every request would run a database query, a Redis ping and an S3
// HeadBucket. With it, the dependencies see at most one probe run per TTL,
// however many requests arrive. Five seconds is shorter than any orchestrator
// probe period in use, so a state change is visible on the next probe.
const DefaultCacheTTL = 5 * time.Second

// Cache memoises the result of fn for ttl. Concurrent callers that find no
// fresh result share one in-flight run (no thundering herd). Failures are
// cached too, so a failing dependency is not hammered either.
//
// The run is detached from the first caller's cancellation, so a client that
// disconnects cannot hand the waiting callers a cancelled result; fn must
// bound its own duration (Checks.Run applies a per-probe timeout).
type Cache[T any] struct {
	fn  func(context.Context) T
	ttl time.Duration
	now func() time.Time

	mu       sync.Mutex
	value    T
	at       time.Time
	have     bool
	inflight chan struct{}
}

// NewCache returns a cache around fn. A ttl of zero or less disables caching
// (every call runs fn) but in-flight runs are still shared.
func NewCache[T any](ttl time.Duration, fn func(context.Context) T) *Cache[T] {
	return &Cache[T]{fn: fn, ttl: ttl, now: time.Now}
}

// Get returns the cached value if it is fresh, otherwise runs fn once for all
// concurrent callers.
func (c *Cache[T]) Get(ctx context.Context) T {
	c.mu.Lock()
	if c.have && c.now().Sub(c.at) < c.ttl {
		v := c.value
		c.mu.Unlock()
		return v
	}
	if wait := c.inflight; wait != nil {
		c.mu.Unlock()
		<-wait
		c.mu.Lock()
		v := c.value
		c.mu.Unlock()
		return v
	}
	done := make(chan struct{})
	c.inflight = done
	c.mu.Unlock()

	v := c.fn(context.WithoutCancel(ctx))

	c.mu.Lock()
	c.value, c.at, c.have, c.inflight = v, c.now(), true, nil
	c.mu.Unlock()
	close(done)
	return v
}

// ReadinessFunc adapts a function (such as a Cache's Get) to the Run method
// used by the HTTP readiness handler.
type ReadinessFunc func(context.Context) Report

// Run implements httpapi.Readiness.
func (f ReadinessFunc) Run(ctx context.Context) Report { return f(ctx) }
