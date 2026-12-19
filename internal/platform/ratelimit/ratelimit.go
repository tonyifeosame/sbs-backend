// Package ratelimit limits requests per client key. The in-process token
// bucket is always available; a Redis-backed limiter shares limits across API
// instances and falls back to the in-process limiter when Redis fails (v3 A7).
package ratelimit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"sync"
	"time"
)

// Decision is the outcome of one Allow call.
type Decision struct {
	Allowed    bool
	Limit      int
	Remaining  int
	ResetAfter time.Duration // until the bucket is full again / the window resets
	RetryAfter time.Duration // when not allowed: until one request is allowed
}

// Limiter decides whether a request identified by key may proceed.
type Limiter interface {
	Allow(ctx context.Context, key string) (Decision, error)
}

// Config sets the sustained rate and the burst size.
type Config struct {
	RequestsPerMinute int
	Burst             int
}

// HashKey turns a client identifier (an IP address) into an opaque key so that
// raw addresses are never stored in limiter state.
func HashKey(id string) string {
	sum := sha256.Sum256([]byte("sbs-ratelimit:" + id))
	return hex.EncodeToString(sum[:12])
}

// Memory is an in-process token-bucket limiter.
type Memory struct {
	cfg      Config
	now      func() time.Time
	mu       sync.Mutex
	buckets  map[string]*bucket
	lastSwep time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

// NewMemory returns an in-process limiter.
func NewMemory(cfg Config) *Memory {
	return &Memory{cfg: cfg, now: time.Now, buckets: map[string]*bucket{}}
}

func (m *Memory) ratePerSecond() float64 { return float64(m.cfg.RequestsPerMinute) / 60 }

// Allow implements Limiter.
func (m *Memory) Allow(_ context.Context, key string) (Decision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	rate := m.ratePerSecond()
	burst := float64(m.cfg.Burst)

	b, ok := m.buckets[key]
	if !ok {
		b = &bucket{tokens: burst, last: now}
		m.buckets[key] = b
	}
	b.tokens = math.Min(burst, b.tokens+now.Sub(b.last).Seconds()*rate)
	b.last = now

	d := Decision{Limit: m.cfg.Burst}
	if b.tokens >= 1 {
		b.tokens--
		d.Allowed = true
	} else {
		d.RetryAfter = time.Duration((1 - b.tokens) / rate * float64(time.Second))
	}
	d.Remaining = int(math.Floor(b.tokens))
	d.ResetAfter = time.Duration((burst - b.tokens) / rate * float64(time.Second))
	m.sweep(now)
	return d, nil
}

// sweep drops full, idle buckets so memory stays bounded.
func (m *Memory) sweep(now time.Time) {
	if now.Sub(m.lastSwep) < time.Minute {
		return
	}
	m.lastSwep = now
	idle := time.Duration(float64(m.cfg.Burst)/m.ratePerSecond()*float64(time.Second)) + time.Minute
	for k, b := range m.buckets {
		if now.Sub(b.last) > idle {
			delete(m.buckets, k)
		}
	}
}
