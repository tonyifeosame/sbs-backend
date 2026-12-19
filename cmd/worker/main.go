// Command worker runs River background jobs (v3 §7). Phase 0 runs only the
// platform heartbeat. It serves liveness and readiness on its own address.
//
// Shutdown (plan Task 0.8): a signal cancels the River start context, which
// begins a soft stop. River stops fetching, lets running jobs finish for up to
// the soft-stop timeout (SBS_HTTP_SHUTDOWN_TIMEOUT), then cancels their
// contexts (hard stop). The process waits a further grace period for jobs to
// return and exits with an error if they still have not.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/tonyifeosame/sbs-backend/internal/platform/app"
	"github.com/tonyifeosame/sbs-backend/internal/platform/buildinfo"
	"github.com/tonyifeosame/sbs-backend/internal/platform/db"
	"github.com/tonyifeosame/sbs-backend/internal/platform/health"
	"github.com/tonyifeosame/sbs-backend/internal/platform/httpserver"
	"github.com/tonyifeosame/sbs-backend/internal/platform/jobs"
)

const service = "sbs-worker"

// hardStopGrace is how long the process waits after the soft-stop timeout for
// cancelled jobs to return.
const hardStopGrace = 10 * time.Second

func main() {
	ctx, stop := app.SignalContext()
	defer stop()
	if err := run(ctx); err != nil {
		stop()
		app.Exit(service, err)
	}
}

func run(ctx context.Context) error {
	rt, err := app.Start(ctx, service, os.Stdout)
	if err != nil {
		return err
	}
	defer rt.Close()
	cfg, logger := rt.Config, rt.Logger
	if !cfg.DB.Configured() {
		return errors.New("SBS_DATABASE_URL is required: the worker reads jobs from PostgreSQL")
	}
	pool, err := db.Open(ctx, cfg.DB) // wrong-database guard; fails closed
	if err != nil {
		return err
	}
	defer pool.Close()

	softStop := cfg.HTTP.ShutdownTimeout
	var lastLocalBeat atomic.Int64 // unix seconds; heartbeats run by this process
	client, err := jobs.NewWorkerClient(pool, jobs.Options{
		MaxWorkers: cfg.Worker.MaxWorkers, HeartbeatInterval: cfg.Worker.HeartbeatInterval,
		SoftStopTimeout: softStop, Logger: logger,
		OnBeat: func(t time.Time) { lastLocalBeat.Store(t.Unix()) },
	})
	if err != nil {
		return err
	}
	// Cancelling ctx (a signal) starts River's soft stop; see the package doc.
	if err := client.Start(ctx); err != nil {
		return err
	}

	probe := readinessProbe{
		ping:       pool.Ping,
		lastBeat:   func(ctx context.Context) (time.Time, error) { return jobs.LastHeartbeat(ctx, client) },
		staleAfter: StaleAfter(cfg.Worker.HeartbeatInterval),
		now:        time.Now,
	}
	ready := health.NewCache(health.DefaultCacheTTL, probe.check)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, liveness(lastLocalBeat.Load()))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		st := ready.Get(r.Context())
		code := http.StatusOK
		if !st.Ready {
			code = http.StatusServiceUnavailable
		}
		writeJSON(w, code, st.body())
	})
	hcfg := cfg.HTTP
	hcfg.Addr = cfg.Worker.HealthAddr
	srv := httpserver.NewServer(hcfg, httpserver.Chain(mux, httpserver.RequestID(), httpserver.SecurityHeaders()), logger)
	serveErr := httpserver.Run(ctx, srv, cfg.HTTP.ShutdownTimeout, logger)

	// The health server has stopped: either ctx was cancelled (River is
	// already soft-stopping) or it failed to listen (stop River now).
	stopErr := drain(client, softStop+hardStopGrace)
	if stopErr != nil {
		logger.Error("river did not stop cleanly", slog.String("error", stopErr.Error()))
	} else {
		logger.Info("stopped")
	}
	return errors.Join(serveErr, stopErr)
}

// stopper is the part of *river.Client that drain uses.
type stopper interface {
	Stop(ctx context.Context) error
	Stopped() <-chan struct{}
}

// drain asks River to stop gracefully and waits at most budget for it. River
// itself escalates to cancelling job contexts after its soft-stop timeout, so
// budget must exceed that timeout.
func drain(c stopper, budget time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	if err := c.Stop(ctx); err != nil {
		return fmt.Errorf("jobs still running after %s: %w", budget, err)
	}
	select {
	case <-c.Stopped():
		return nil
	case <-ctx.Done():
		return fmt.Errorf("jobs still running after %s: %w", budget, ctx.Err())
	}
}

// StaleAfter is how old the latest completed heartbeat may be before the
// worker reports not ready: three missed intervals.
func StaleAfter(interval time.Duration) time.Duration { return 3 * interval }

// readinessProbe decides worker readiness. Ready means: the database answers,
// and some worker completed a heartbeat job within staleAfter. The heartbeat
// is read from River's job table, so it reflects the job system as a whole
// (enqueue by the leader, fetch, execution), not just this process.
type readinessProbe struct {
	ping       func(context.Context) error
	lastBeat   func(context.Context) (time.Time, error)
	staleAfter time.Duration
	now        func() time.Time
}

// workerStatus is the readiness result. Reason is a fixed code, never an
// error message, so no infrastructure detail reaches the response.
type workerStatus struct {
	Ready        bool
	Reason       string
	HeartbeatAge time.Duration
	HaveBeat     bool
}

func (p readinessProbe) check(ctx context.Context) workerStatus {
	pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := p.ping(pctx); err != nil {
		return workerStatus{Reason: "database_unavailable"}
	}
	last, err := p.lastBeat(pctx)
	if err != nil {
		return workerStatus{Reason: "database_unavailable"}
	}
	if last.IsZero() {
		return workerStatus{Reason: "heartbeat_missing"}
	}
	age := max(p.now().Sub(last), 0)
	st := workerStatus{HeartbeatAge: age, HaveBeat: true}
	if age > p.staleAfter {
		st.Reason = "heartbeat_stale"
		return st
	}
	st.Ready = true
	return st
}

func (s workerStatus) body() map[string]any {
	b := map[string]any{"status": "ready"}
	if !s.Ready {
		b["status"] = "not_ready"
		b["reason"] = s.Reason
	}
	if s.HaveBeat {
		b["heartbeat_age_seconds"] = int64(s.HeartbeatAge / time.Second)
	}
	return b
}

// liveness is the /healthz body. last_heartbeat_at is the last heartbeat this
// process ran (plan Task 0.8); null until it runs one. With several workers,
// only one runs each heartbeat, so readiness uses the shared job table.
func liveness(lastUnix int64) map[string]any {
	version, commit := buildinfo.Get()
	b := map[string]any{"status": "ok", "version": version, "commit": commit, "last_heartbeat_at": nil}
	if lastUnix > 0 {
		b["last_heartbeat_at"] = time.Unix(lastUnix, 0).UTC().Format(time.RFC3339)
	}
	return b
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
