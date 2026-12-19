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
	if _, err := NewWorkerClient(pool, Options{MaxWorkers: 2, HeartbeatInterval: time.Minute, Logger: discard}); err != nil {
		t.Fatal(err)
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
