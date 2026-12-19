//go:build integration

package jobs_test

// Plan Task 0.8 integration test: start River against the disposable test
// database as sbs_app, enqueue the heartbeat, see it complete, read it back as
// the latest heartbeat, and stop gracefully. dbtest refuses any database that
// is not on loopback or does not carry the test marker. It leaves completed
// heartbeat rows in river.river_job; River's cleaner removes them later.

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"github.com/tonyifeosame/sbs-backend/internal/platform/db/dbtest"
	"github.com/tonyifeosame/sbs-backend/internal/platform/jobs"
)

// completionBudget is how long the heartbeat may take to complete. The plan
// says 5 s; 10 s leaves room for a cold CI runner's first leader election.
const completionBudget = 10 * time.Second

func TestHeartbeatRunsAndWorkerStopsGracefully(t *testing.T) {
	tg := dbtest.Require(t)
	pool := dbtest.Pool(t, tg, "SBS_TEST_DATABASE_URL", dbtest.RoleApp)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	var beats int
	client, err := jobs.NewWorkerClient(pool, jobs.Options{
		MaxWorkers: 2, HeartbeatInterval: time.Hour, SoftStopTimeout: 5 * time.Second,
		Logger: logger, OnBeat: func(time.Time) { beats++ },
	})
	if err != nil {
		t.Fatal(err)
	}
	events, cancelSub := client.Subscribe(river.EventKindJobCompleted, river.EventKindJobFailed)
	defer cancelSub()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := client.Start(ctx); err != nil {
		t.Fatalf("start river as sbs_app: %v", err)
	}
	stopped := false
	defer func() {
		if !stopped {
			_ = client.StopAndCancel(context.Background())
		}
	}()

	// Enqueue directly (not through the periodic job, which is unique per
	// interval and may already have run in an earlier test run).
	res, err := client.Insert(ctx, jobs.HeartbeatArgs{}, nil)
	if err != nil {
		t.Fatalf("enqueue heartbeat: %v", err)
	}
	before := time.Now()
	deadline := time.After(completionBudget)
	for done := false; !done; {
		select {
		case ev := <-events:
			if ev.Job.ID != res.Job.ID {
				continue // e.g. the periodic RunOnStart heartbeat
			}
			if ev.Kind != river.EventKindJobCompleted {
				t.Fatalf("heartbeat job %d ended as %s", ev.Job.ID, ev.Kind)
			}
			done = true
		case <-deadline:
			t.Fatalf("heartbeat job %d did not complete within %s", res.Job.ID, completionBudget)
		}
	}

	last, err := jobs.LastHeartbeat(ctx, client)
	if err != nil {
		t.Fatalf("LastHeartbeat as sbs_app: %v", err)
	}
	if last.Before(before.Add(-time.Minute)) || last.After(time.Now().Add(time.Minute)) {
		t.Fatalf("LastHeartbeat = %v, want about %v", last, before)
	}

	// Graceful stop: Stop returns, and the client reports stopped, well
	// within the soft-stop timeout.
	stopCtx, stopCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer stopCancel()
	if err := client.Stop(stopCtx); err != nil {
		t.Fatalf("graceful stop: %v", err)
	}
	select {
	case <-client.Stopped():
		stopped = true
	case <-stopCtx.Done():
		t.Fatal("client did not report stopped")
	}
}
