// Command api is the SureBetSlips HTTP API (v3 §5).
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/tonyifeosame/sbs-backend/internal/platform/app"
	"github.com/tonyifeosame/sbs-backend/internal/platform/db"
	"github.com/tonyifeosame/sbs-backend/internal/platform/db/dbgen"
	"github.com/tonyifeosame/sbs-backend/internal/platform/health"
	"github.com/tonyifeosame/sbs-backend/internal/platform/httpapi"
	"github.com/tonyifeosame/sbs-backend/internal/platform/httpserver"
	"github.com/tonyifeosame/sbs-backend/internal/platform/jobs"
	"github.com/tonyifeosame/sbs-backend/internal/platform/objectstore"
	"github.com/tonyifeosame/sbs-backend/internal/platform/ratelimit"
	"github.com/tonyifeosame/sbs-backend/internal/platform/redisx"
	"github.com/tonyifeosame/sbs-backend/migrations"
)

const service = "sbs-api"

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

	checks := health.Checks{OnFailure: func(ctx context.Context, name string, err error) {
		logger.WarnContext(ctx, "readiness check failed", slog.String("check", name), slog.String("error", err.Error()))
	}}

	if cfg.DB.Configured() {
		pool, err := db.Open(ctx, cfg.DB) // runs the wrong-database guard; fails closed
		if err != nil {
			return err
		}
		defer pool.Close()
		latest, err := migrations.LatestVersion()
		if err != nil {
			return err
		}
		checks.Database = health.ProbeFunc(db.Probe(dbgen.New(pool), latest))
		if _, err := jobs.NewInsertClient(pool, logger); err != nil {
			return err
		}
	} else {
		logger.Warn("SBS_DATABASE_URL not set: readiness will report the database as not_configured")
	}

	limiterCfg := ratelimit.Config{RequestsPerMinute: cfg.RateLimit.RequestsPerMinute, Burst: cfg.RateLimit.Burst}
	var limiter ratelimit.Limiter = ratelimit.NewMemory(limiterCfg)
	if cfg.Redis.Configured() {
		rdb, err := redisx.Open(cfg.Redis)
		if err != nil {
			return err
		}
		defer rdb.Close()
		checks.Redis = health.ProbeFunc(redisx.Probe(rdb))
		limiter = ratelimit.NewRedis(rdb, limiterCfg, logger)
	}
	if cfg.ObjectStore.Configured() {
		store, err := objectstore.Open(ctx, cfg.ObjectStore)
		if err != nil {
			return err
		}
		checks.ObjectStore = store
	}

	// /readyz is public and not rate limited, so its probe results are cached
	// (health.DefaultCacheTTL) and concurrent requests share one run.
	readiness := health.ReadinessFunc(health.NewCache(health.DefaultCacheTTL, checks.Run).Get)
	routes := httpapi.Routes(&httpapi.Server{Readiness: readiness, Logger: logger}, logger)
	handler := httpserver.NewHandler(routes, httpserver.HandlerOptions{
		Config: cfg, Logger: logger, Reporter: rt.Reporter, Limiter: limiter,
		RateLimitExempt: httpapi.HealthPaths, Service: service,
	})
	srv := httpserver.NewServer(cfg.HTTP, handler, logger)
	if err := httpserver.Run(ctx, srv, cfg.HTTP.ShutdownTimeout, logger); err != nil {
		return fmt.Errorf("http server: %w", err)
	}
	logger.Info("stopped")
	return nil
}
