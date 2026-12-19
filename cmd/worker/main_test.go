package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

func probeWith(pingErr error, last time.Time, listErr error) readinessProbe {
	return readinessProbe{
		ping:       func(context.Context) error { return pingErr },
		lastBeat:   func(context.Context) (time.Time, error) { return last, listErr },
		staleAfter: StaleAfter(time.Minute),
		now:        func() time.Time { return now },
	}
}

func TestReadinessReflectsHeartbeat(t *testing.T) {
	tests := []struct {
		name   string
		probe  readinessProbe
		ready  bool
		reason string
	}{
		{"fresh heartbeat", probeWith(nil, now.Add(-30*time.Second), nil), true, ""},
		{"at the limit", probeWith(nil, now.Add(-3*time.Minute), nil), true, ""},
		{"stale heartbeat", probeWith(nil, now.Add(-3*time.Minute-time.Second), nil), false, "heartbeat_stale"},
		{"no heartbeat yet", probeWith(nil, time.Time{}, nil), false, "heartbeat_missing"},
		{"database down", probeWith(errors.New("refused"), now, nil), false, "database_unavailable"},
		{"job table unreadable", probeWith(nil, time.Time{}, errors.New("permission denied")), false, "database_unavailable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := tt.probe.check(context.Background())
			if st.Ready != tt.ready || st.Reason != tt.reason {
				t.Fatalf("got ready=%v reason=%q, want ready=%v reason=%q", st.Ready, st.Reason, tt.ready, tt.reason)
			}
		})
	}
}

func TestReadinessBodyHidesErrors(t *testing.T) {
	st := probeWith(errors.New("dial tcp 10.0.0.5:5432: password authentication failed"), now, nil).check(context.Background())
	b := st.body()
	if b["status"] != "not_ready" || b["reason"] != "database_unavailable" || len(b) != 2 {
		t.Fatalf("body = %v, want only status and a fixed reason code", b)
	}
	ok := probeWith(nil, now.Add(-90*time.Second), nil).check(context.Background()).body()
	if ok["status"] != "ready" || ok["heartbeat_age_seconds"] != int64(90) {
		t.Fatalf("body = %v", ok)
	}
}

func TestLiveness(t *testing.T) {
	if b := liveness(0); b["last_heartbeat_at"] != nil || b["status"] != "ok" {
		t.Fatalf("before any heartbeat: %v", b)
	}
	if b := liveness(now.Unix()); b["last_heartbeat_at"] != "2026-12-19T12:00:00Z" {
		t.Fatalf("after a heartbeat: %v", b)
	}
}

type fakeStopper struct {
	stopped chan struct{}
	stopErr error
	calls   int
}

func (f *fakeStopper) Stop(ctx context.Context) error {
	f.calls++
	if f.stopErr != nil {
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

func (f *fakeStopper) Stopped() <-chan struct{} { return f.stopped }

func TestDrainWaitsForStop(t *testing.T) {
	s := &fakeStopper{stopped: make(chan struct{})}
	close(s.stopped)
	if err := drain(s, time.Second); err != nil || s.calls != 1 {
		t.Fatalf("drain = %v (calls %d), want nil after one Stop", err, s.calls)
	}
}

func TestDrainIsBounded(t *testing.T) {
	// Jobs that never return must not hang the process forever.
	s := &fakeStopper{stopped: make(chan struct{}), stopErr: errors.New("busy")}
	start := time.Now()
	err := drain(s, 50*time.Millisecond)
	if err == nil {
		t.Fatal("drain must fail when jobs do not stop")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("drain did not respect its budget")
	}
	s2 := &fakeStopper{stopped: make(chan struct{})} // Stop returns, Stopped never closes
	if err := drain(s2, 50*time.Millisecond); err == nil {
		t.Fatal("drain must fail when the client never reports stopped")
	}
}
