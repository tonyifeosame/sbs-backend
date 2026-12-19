package jobs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestHeartbeatWorker(t *testing.T) {
	var beat time.Time
	w := &HeartbeatWorker{Logger: discard, OnBeat: func(t time.Time) { beat = t }}
	if err := w.Work(context.Background(), &river.Job[HeartbeatArgs]{JobRow: &rivertype.JobRow{ID: 7}}); err != nil {
		t.Fatal(err)
	}
	if beat.IsZero() {
		t.Fatal("OnBeat must be called")
	}
	if (HeartbeatArgs{}).Kind() != "platform.heartbeat" {
		t.Fatal("job kind is part of the stored contract and must not change")
	}
}

func TestWorkerClientConfigIsValid(t *testing.T) {
	// pgxpool connects lazily: this pool points at a closed port and is never used.
	pool, err := pgxpool.New(context.Background(), "postgres://nobody@127.0.0.1:1/none?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := NewWorkerClient(pool, Options{MaxWorkers: 2, HeartbeatInterval: time.Minute, SoftStopTimeout: 10 * time.Second, Logger: discard}); err != nil {
		t.Fatal(err)
	}
	// Without a soft-stop timeout, a signal would cancel running jobs at once.
	if _, err := NewWorkerClient(pool, Options{MaxWorkers: 2, HeartbeatInterval: time.Minute, Logger: discard}); err == nil {
		t.Fatal("a zero SoftStopTimeout must be rejected")
	}
	if _, err := NewInsertClient(nil, discard); err != nil {
		t.Fatal(err)
	}
}

type fakeInserter struct{ err error }

func (f fakeInserter) InsertTx(context.Context, pgx.Tx, river.JobArgs, *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	return &rivertype.JobInsertResult{}, f.err
}

func TestEnqueueTx(t *testing.T) {
	if err := EnqueueTx(context.Background(), fakeInserter{}, nil, HeartbeatArgs{}); err != nil {
		t.Fatal(err)
	}
	err := EnqueueTx(context.Background(), fakeInserter{err: errors.New("boom")}, nil, HeartbeatArgs{})
	if err == nil || err.Error() != "enqueue platform.heartbeat: boom" {
		t.Fatalf("got %v", err)
	}
}

func TestHeartbeatUniquePerInterval(t *testing.T) {
	if got := HeartbeatInsertOpts(time.Minute).UniqueOpts.ByPeriod; got != time.Minute {
		t.Fatalf("heartbeat unique period = %s, want 1m", got)
	}
}

type fakeLister struct {
	res    *river.JobListResult
	err    error
	params *river.JobListParams
}

func (f *fakeLister) JobList(_ context.Context, p *river.JobListParams) (*river.JobListResult, error) {
	f.params = p
	return f.res, f.err
}

func TestLastHeartbeat(t *testing.T) {
	at := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	l := &fakeLister{res: &river.JobListResult{Jobs: []*rivertype.JobRow{{FinalizedAt: &at}}}}
	got, err := LastHeartbeat(context.Background(), l)
	if err != nil || !got.Equal(at) {
		t.Fatalf("LastHeartbeat = %v, %v; want %v", got, err, at)
	}
	if l.params == nil {
		t.Fatal("JobList was not called")
	}

	none, err := LastHeartbeat(context.Background(), &fakeLister{res: &river.JobListResult{}})
	if err != nil || !none.IsZero() {
		t.Fatalf("no heartbeat: got %v, %v; want zero time", none, err)
	}
	if _, err := LastHeartbeat(context.Background(), &fakeLister{err: errors.New("db down")}); err == nil {
		t.Fatal("a listing error must be returned")
	}
}
