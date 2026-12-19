// Package health aggregates readiness checks. In Rd 0 only the database is
// required; Redis and object storage report "degraded" when configured but
// failing, without failing readiness. Cache bounds how often the probes run
// (public /readyz is not rate limited).
package health

import (
	"context"
	"sync"
	"time"
)

// Status is the state of one dependency.
type Status string

// Statuses, matching the OpenAPI CheckStatus enum.
const (
	StatusOK            Status = "ok"
	StatusDegraded      Status = "degraded"
	StatusNotConfigured Status = "not_configured"
	StatusFail          Status = "fail"
)

// Probe checks one dependency. A nil Probe means "not configured".
type Probe interface {
	Check(ctx context.Context) error
}

// ProbeFunc adapts a function to Probe.
type ProbeFunc func(ctx context.Context) error

// Check implements Probe.
func (f ProbeFunc) Check(ctx context.Context) error { return f(ctx) }

// Checks holds the probes. Database is required for readiness.
type Checks struct {
	Database    Probe
	Redis       Probe
	ObjectStore Probe
	Timeout     time.Duration
	// OnFailure is called with the name and error of each failing probe
	// (for logging; errors are never returned to clients).
	OnFailure func(ctx context.Context, name string, err error)
}

// Report is the result of a readiness run.
type Report struct {
	Ready       bool
	Database    Status
	Redis       Status
	ObjectStore Status
}

// Run executes the probes concurrently.
func (c Checks) Run(ctx context.Context) Report {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	var r Report
	var wg sync.WaitGroup
	run := func(name string, p Probe, required bool, out *Status) {
		defer wg.Done()
		if p == nil {
			*out = StatusNotConfigured
			return
		}
		cctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		if err := p.Check(cctx); err != nil {
			if c.OnFailure != nil {
				c.OnFailure(ctx, name, err)
			}
			if required {
				*out = StatusFail
			} else {
				*out = StatusDegraded
			}
			return
		}
		*out = StatusOK
	}
	wg.Add(3)
	go run("database", c.Database, true, &r.Database)
	go run("redis", c.Redis, false, &r.Redis)
	go run("objectstore", c.ObjectStore, false, &r.ObjectStore)
	wg.Wait()
	r.Ready = r.Database == StatusOK
	return r
}
