// Command worker runs River background jobs (v3 §7). Phase 0 runs only the
// platform heartbeat. It serves liveness and readiness on its own address.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/tonyifeosame/sbs-backend/internal/platform/app"
	"github.com/tonyifeosame/sbs-backend/internal/platform/buildinfo"
	"github.com/tonyifeosame/sbs-backend/internal/platform/db"
	"github.com/tonyifeosame/sbs-backend/internal/platform/httpserver"
	"github.com/tonyifeosame/sbs-backend/internal/platform/jobs"
)

const service = "sbs-worker"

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

	var lastBeat atomic.Int64
	client, err := jobs.NewWorkerClient(pool, jobs.Options{
		MaxWorkers: cfg.Worker.MaxWorkers, HeartbeatInterval: cfg.Worker.HeartbeatInterval, Logger: logger,
		OnBeat: func(t time.Time) { lastBeat.Store(t.Unix()) },
	})
	if err != nil {
		return err
	}
	if err := client.Start(ctx); err != nil {
		return err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		version, commit := buildinfo.Get()
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": version, "commit": commit})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready"})
			return
		}
		body := map[string]any{"status": "ready", "last_heartbeat_unix": lastBeat.Load()}
		writeJSON(w, http.StatusOK, body)
	})
	hcfg := cfg.HTTP
	hcfg.Addr = cfg.Worker.HealthAddr
	srv := httpserver.NewServer(hcfg, httpserver.Chain(mux, httpserver.RequestID(), httpserver.SecurityHeaders()), logger)
	serveErr := httpserver.Run(ctx, srv, cfg.HTTP.ShutdownTimeout, logger)

	stopCtx, cancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout)
	defer cancel()
	if err := client.Stop(stopCtx); err != nil {
		logger.Warn("river stop", slog.String("error", err.Error()))
	}
	logger.Info("stopped")
	return serveErr
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
