package health

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCacheReusesFreshResult(t *testing.T) {
	var calls atomic.Int32
	now := time.Unix(1000, 0)
	c := NewCache(5*time.Second, func(context.Context) int { return int(calls.Add(1)) })
	c.now = func() time.Time { return now }

	for range 50 {
		if got := c.Get(context.Background()); got != 1 {
			t.Fatalf("Get = %d, want the cached 1", got)
		}
	}
	now = now.Add(4999 * time.Millisecond)
	if got := c.Get(context.Background()); got != 1 {
		t.Fatalf("still fresh: Get = %d, want 1", got)
	}
	now = now.Add(time.Millisecond)
	if got := c.Get(context.Background()); got != 2 {
		t.Fatalf("expired: Get = %d, want a new run (2)", got)
	}
}

// TestCacheSharesInflightRun: a burst of concurrent requests triggers exactly
// one probe run.
func TestCacheSharesInflightRun(t *testing.T) {
	var calls atomic.Int32
	release := make(chan struct{})
	c := NewCache(time.Minute, func(context.Context) int {
		calls.Add(1)
		<-release
		return 7
	})
	var wg sync.WaitGroup
	results := make([]int, 100)
	for i := range results {
		wg.Go(func() { results[i] = c.Get(context.Background()) })
	}
	// Let the goroutines pile up behind the first run, then release it.
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if n := calls.Load(); n != 1 {
		t.Fatalf("probe ran %d times for 100 concurrent requests, want 1", n)
	}
	for i, r := range results {
		if r != 7 {
			t.Fatalf("result %d = %d, want 7", i, r)
		}
	}
}

// TestCacheDetachesCallerCancellation: the first caller disconnecting must not
// turn the shared result into a cancellation failure.
func TestCacheDetachesCallerCancellation(t *testing.T) {
	c := NewCache(time.Minute, func(ctx context.Context) error { return ctx.Err() })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.Get(ctx); err != nil {
		t.Fatalf("probe saw the caller's cancellation: %v", err)
	}
}

// TestCachedReadinessKeepsSemantics: the cache changes how often probes run,
// not what readiness means. Database failure => not ready; Redis or object
// store failure => degraded but still ready.
func TestCachedReadinessKeepsSemantics(t *testing.T) {
	fail := ProbeFunc(func(context.Context) error { return errors.New("down") })
	ok := ProbeFunc(func(context.Context) error { return nil })

	r := ReadinessFunc(NewCache(DefaultCacheTTL, Checks{Database: ok, Redis: fail, ObjectStore: fail}.Run).Get).Run(context.Background())
	if !r.Ready || r.Redis != StatusDegraded || r.ObjectStore != StatusDegraded {
		t.Fatalf("optional dependency failure: %+v, want ready with degraded redis/objectstore", r)
	}
	r = ReadinessFunc(NewCache(DefaultCacheTTL, Checks{Database: fail}.Run).Get).Run(context.Background())
	if r.Ready || r.Database != StatusFail {
		t.Fatalf("database failure: %+v, want not ready", r)
	}
}
