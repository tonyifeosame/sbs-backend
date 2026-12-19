// Package app holds the start-up steps shared by cmd/api and cmd/worker:
// configuration, logging, tracing and signal handling.
package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/tonyifeosame/sbs-backend/internal/platform/config"
	"github.com/tonyifeosame/sbs-backend/internal/platform/observability"
)

// Runtime is the started base of a binary.
type Runtime struct {
	Config   *config.Config
	Logger   *slog.Logger
	Reporter observability.ErrorReporter
	shutdown func(context.Context) error
}

// Start loads configuration, builds the logger and installs tracing.
func Start(ctx context.Context, service string, stdout io.Writer) (*Runtime, error) {
	cfg, err := config.LoadFromEnvironment()
	if err != nil {
		return nil, err
	}
	logger := observability.NewLogger(stdout, observability.LoggerOptions{
		Service: service, Env: string(cfg.Env), Level: cfg.Log.Level, Format: cfg.Log.Format,
	})
	slog.SetDefault(logger)
	shutdown, err := observability.SetupTracing(ctx, observability.TracingOptions{
		Service: service, Env: string(cfg.Env),
		OTLPEndpoint: cfg.Telemetry.OTLPEndpoint, Insecure: cfg.Telemetry.OTLPInsecure,
	})
	if err != nil {
		return nil, err
	}
	logger.Info("starting", slog.Any("config", cfg))
	return &Runtime{Config: cfg, Logger: logger, Reporter: observability.LogReporter{Logger: logger}, shutdown: shutdown}, nil
}

// Close flushes telemetry.
func (r *Runtime) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.shutdown(ctx); err != nil {
		r.Logger.Warn("telemetry shutdown", slog.String("error", err.Error()))
	}
}

// SignalContext is cancelled on SIGINT or SIGTERM.
func SignalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// Exit prints a start-up error and exits with status 1. Errors are printed
// without configuration values (config errors never contain secrets).
func Exit(service string, err error) {
	fmt.Fprintf(os.Stderr, "%s: %v\n", service, err)
	os.Exit(1)
}
