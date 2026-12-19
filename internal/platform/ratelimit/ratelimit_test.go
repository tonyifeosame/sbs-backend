package ratelimit

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestMemoryTokenBucket(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	m := NewMemory(Config{RequestsPerMinute: 60, Burst: 3})
	m.now = func() time.Time { return now }
	ctx := context.Background()

	for i := range 3 {
		d, _ := m.Allow(ctx, "a")
		if !d.Allowed || d.Remaining != 2-i || d.Limit != 3 {
			t.Fatalf("request %d: %+v", i, d)
		}
	}
	d, _ := m.Allow(ctx, "a")
	if d.Allowed || d.RetryAfter <= 0 || d.RetryAfter > time.Second {
		t.Fatalf("4th request must be limited with ~1s retry: %+v", d)
	}
	if other, _ := m.Allow(ctx, "b"); !other.Allowed {
		t.Fatal("keys must be independent")
	}
	now = now.Add(time.Second) // one token refills at 60/min
	if d, _ := m.Allow(ctx, "a"); !d.Allowed {
		t.Fatalf("token must refill: %+v", d)
	}
}

func TestMemorySweepsIdleBuckets(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	m := NewMemory(Config{RequestsPerMinute: 60, Burst: 1})
	m.now = func() time.Time { return now }
	_, _ = m.Allow(context.Background(), "idle")
	now = now.Add(10 * time.Minute)
	_, _ = m.Allow(context.Background(), "fresh")
	if _, ok := m.buckets["idle"]; ok {
		t.Fatal("idle bucket must be swept")
	}
}

func TestHashKeyIsOpaque(t *testing.T) {
	k := HashKey("203.0.113.7")
	if strings.Contains(k, "203") || len(k) != 24 || HashKey("203.0.113.7") != k {
		t.Fatalf("unexpected key %q", k)
	}
}

type failingScripter struct{ redis.Scripter }

func (failingScripter) EvalSha(ctx context.Context, _ string, _ []string, _ ...any) *redis.Cmd {
	return redis.NewCmdResult(nil, errors.New("connection refused"))
}

func (failingScripter) Eval(ctx context.Context, _ string, _ []string, _ ...any) *redis.Cmd {
	return redis.NewCmdResult(nil, errors.New("connection refused"))
}

func TestRedisFallsBackWhenUnavailable(t *testing.T) {
	r := NewRedis(failingScripter{}, Config{RequestsPerMinute: 60, Burst: 1}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	d, err := r.Allow(context.Background(), "k")
	if err != nil || !d.Allowed {
		t.Fatalf("fallback must allow the first request: %+v %v", d, err)
	}
	if d, _ := r.Allow(context.Background(), "k"); d.Allowed {
		t.Fatal("fallback must enforce its own limit")
	}
}
