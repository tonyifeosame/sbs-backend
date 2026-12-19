package jobs

import (
	"context"
	"log/slog"
	"time"

	"github.com/riverqueue/river"
)

// HeartbeatArgs is the Phase 0 heartbeat job. It proves that the worker can
// dequeue and run jobs; it has no business effect.
type HeartbeatArgs struct{}

// Kind implements river.JobArgs.
func (HeartbeatArgs) Kind() string { return "platform.heartbeat" }

// InsertOpts: a missed heartbeat is not retried; the next interval replaces it.
func (HeartbeatArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: river.QueueDefault, MaxAttempts: 1}
}

// HeartbeatWorker logs each heartbeat.
type HeartbeatWorker struct {
	river.WorkerDefaults[HeartbeatArgs]
	Logger *slog.Logger
	OnBeat func(time.Time) // optional; the worker health endpoint uses it
}

// Work implements river.Worker.
func (w *HeartbeatWorker) Work(ctx context.Context, job *river.Job[HeartbeatArgs]) error {
	w.Logger.InfoContext(ctx, "worker heartbeat", slog.Int64("job_id", job.ID))
	if w.OnBeat != nil {
		w.OnBeat(time.Now())
	}
	return nil
}
