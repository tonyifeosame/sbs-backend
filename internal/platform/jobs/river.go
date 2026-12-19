// Package jobs configures River, the PostgreSQL-backed job queue (v3 §7). River
// tables live in the "river" schema; jobs are enqueued in the same transaction
// as the business change that needs them (transactional outbox, v3 §7.3).
package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"
)

// Schema is the PostgreSQL schema that holds River's tables.
const Schema = "river"

// Options configures the River client.
type Options struct {
	MaxWorkers        int
	HeartbeatInterval time.Duration
	// SoftStopTimeout is how long running jobs may take to finish once a stop
	// begins (signal or Stop). After it, River cancels their contexts (a hard
	// stop). It must be positive: zero would make cancelling the Start context
	// an immediate hard stop.
	SoftStopTimeout time.Duration
	Logger          *slog.Logger
	OnBeat          func(time.Time)
}

// NewWorkerClient returns a River client that works jobs (cmd/worker).
func NewWorkerClient(pool *pgxpool.Pool, o Options) (*river.Client[pgx.Tx], error) {
	if o.SoftStopTimeout <= 0 {
		return nil, fmt.Errorf("create river worker client: SoftStopTimeout must be positive")
	}
	workers := river.NewWorkers()
	river.AddWorker(workers, &HeartbeatWorker{Logger: o.Logger, OnBeat: o.OnBeat})
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Schema:  Schema,
		Logger:  o.Logger,
		Queues:  map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: o.MaxWorkers}},
		Workers: workers,
		PeriodicJobs: []*river.PeriodicJob{
			river.NewPeriodicJob(river.PeriodicInterval(o.HeartbeatInterval),
				func() (river.JobArgs, *river.InsertOpts) {
					return HeartbeatArgs{}, HeartbeatInsertOpts(o.HeartbeatInterval)
				},
				&river.PeriodicJobOpts{RunOnStart: true}),
		},
		JobTimeout:      time.Minute,
		SoftStopTimeout: o.SoftStopTimeout,
	})
	if err != nil {
		return nil, fmt.Errorf("create river worker client: %w", err)
	}
	return client, nil
}

// HeartbeatInsertOpts makes the heartbeat unique per interval (plan Task 0.8),
// so several workers, or a restart, never queue more than one per period.
func HeartbeatInsertOpts(interval time.Duration) *river.InsertOpts {
	return &river.InsertOpts{UniqueOpts: river.UniqueOpts{ByPeriod: interval}}
}

// JobLister lists jobs; *river.Client implements it.
type JobLister interface {
	JobList(ctx context.Context, params *river.JobListParams) (*river.JobListResult, error)
}

// LastHeartbeat returns when the most recent heartbeat job completed, on any
// worker process (it reads River's job table, not process memory). It returns
// the zero time if no completed heartbeat is recorded.
func LastHeartbeat(ctx context.Context, l JobLister) (time.Time, error) {
	params := river.NewJobListParams().
		Kinds(HeartbeatArgs{}.Kind()).
		States(rivertype.JobStateCompleted).
		OrderBy(river.JobListOrderByFinalizedAt, river.SortOrderDesc).
		First(1)
	res, err := l.JobList(ctx, params)
	if err != nil {
		return time.Time{}, fmt.Errorf("list heartbeat jobs: %w", err)
	}
	if len(res.Jobs) == 0 || res.Jobs[0].FinalizedAt == nil {
		return time.Time{}, nil
	}
	return *res.Jobs[0].FinalizedAt, nil
}

// NewInsertClient returns an insert-only River client (cmd/api): it never
// works jobs, it only enqueues them inside the caller's transaction.
func NewInsertClient(pool *pgxpool.Pool, logger *slog.Logger) (*river.Client[pgx.Tx], error) {
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{Schema: Schema, Logger: logger})
	if err != nil {
		return nil, fmt.Errorf("create river insert client: %w", err)
	}
	return client, nil
}

// Inserter enqueues a job inside an existing transaction.
type Inserter interface {
	InsertTx(ctx context.Context, tx pgx.Tx, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error)
}

// EnqueueTx enqueues args in tx. The job becomes visible only if tx commits,
// so the business change and its follow-up work succeed or fail together.
func EnqueueTx(ctx context.Context, ins Inserter, tx pgx.Tx, args river.JobArgs) error {
	if _, err := ins.InsertTx(ctx, tx, args, nil); err != nil {
		return fmt.Errorf("enqueue %s: %w", args.Kind(), err)
	}
	return nil
}
