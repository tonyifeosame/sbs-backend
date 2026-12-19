package health

import (
	"context"
	"errors"
	"testing"
	"time"
)

var (
	ok   = ProbeFunc(func(context.Context) error { return nil })
	bad  = ProbeFunc(func(context.Context) error { return errors.New("down") })
	slow = ProbeFunc(func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
)

func TestReadinessCombinations(t *testing.T) {
	tests := []struct {
		name   string
		checks Checks
		want   Report
	}{
		{"nothing configured", Checks{}, Report{false, StatusNotConfigured, StatusNotConfigured, StatusNotConfigured}},
		{"database only", Checks{Database: ok}, Report{true, StatusOK, StatusNotConfigured, StatusNotConfigured}},
		{"all ok", Checks{Database: ok, Redis: ok, ObjectStore: ok}, Report{true, StatusOK, StatusOK, StatusOK}},
		{"optional failing degrades only", Checks{Database: ok, Redis: bad, ObjectStore: bad}, Report{true, StatusOK, StatusDegraded, StatusDegraded}},
		{"database failing", Checks{Database: bad, Redis: ok}, Report{false, StatusFail, StatusOK, StatusNotConfigured}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.checks.Run(context.Background()); got != tt.want {
				t.Fatalf("got %+v want %+v", got, tt.want)
			}
		})
	}
}

func TestTimeoutAndFailureCallback(t *testing.T) {
	var failed []string
	c := Checks{Database: slow, Timeout: 20 * time.Millisecond,
		OnFailure: func(_ context.Context, name string, _ error) { failed = append(failed, name) }}
	r := c.Run(context.Background())
	if r.Ready || r.Database != StatusFail || len(failed) != 1 || failed[0] != "database" {
		t.Fatalf("got %+v failed=%v", r, failed)
	}
}
