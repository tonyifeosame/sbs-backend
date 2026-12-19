package httpserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/tonyifeosame/sbs-backend/internal/platform/config"
	"github.com/tonyifeosame/sbs-backend/internal/platform/observability"
	"github.com/tonyifeosame/sbs-backend/internal/platform/ratelimit"
)

// HandlerOptions configures the API middleware chain.
type HandlerOptions struct {
	Config   *config.Config
	Logger   *slog.Logger
	Reporter observability.ErrorReporter
	Limiter  ratelimit.Limiter
	// RateLimitExempt lists paths that are never rate limited (health probes).
	RateLimitExempt []string
	Service         string
}

// NewHandler wraps the API routes in the full middleware chain. Order, from
// the outside in: tracing, request id, recovery, access log, security
// headers, problem fallbacks, CORS, body limit, rate limit.
func NewHandler(routes http.Handler, o HandlerOptions) http.Handler {
	mws := []Middleware{
		RequestID(),
		Recover(o.Logger, o.Reporter),
		AccessLog(o.Logger),
		SecurityHeaders(),
		ProblemErrors(),
		CORS(o.Config.CORS.AllowedOrigins),
		BodyLimit(o.Config.HTTP.BodyLimitBytes),
	}
	if o.Config.RateLimit.Enabled && o.Limiter != nil {
		mws = append(mws, RateLimit(RateLimitOptions{
			Limiter:           o.Limiter,
			TrustProxyHeaders: o.Config.HTTP.TrustProxyHeaders,
			Exempt:            o.RateLimitExempt,
			Logger:            o.Logger,
		}))
	}
	return otelhttp.NewHandler(Chain(routes, mws...), o.Service,
		otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string { return r.Method + " " + r.URL.Path }))
}

// NewServer returns an http.Server with the configured timeouts and limits.
func NewServer(cfg config.HTTPConfig, h http.Handler, logger *slog.Logger) *http.Server {
	return &http.Server{
		Addr:              cfg.Addr,
		Handler:           h,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    cfg.MaxHeaderBytes,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
}

// Run listens on srv.Addr and serves until ctx is cancelled, then shuts down
// gracefully, waiting up to drain for in-flight requests.
func Run(ctx context.Context, srv *http.Server, drain time.Duration, logger *slog.Logger) error {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", srv.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", srv.Addr, err)
	}
	logger.Info("http server listening", slog.String("addr", ln.Addr().String()))

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}
	logger.Info("http server shutting down", slog.Duration("drain", drain))
	shutdownCtx, cancel := context.WithTimeout(context.Background(), drain)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	return nil
}
