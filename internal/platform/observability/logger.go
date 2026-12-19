// Package observability provides structured logging (log/slog), OpenTelemetry
// tracing and the error-reporting interface shared by all SBS binaries.
package observability

import (
	"context"
	"io"
	"log/slog"

	"go.opentelemetry.io/otel/trace"

	"github.com/tonyifeosame/sbs-backend/internal/platform/buildinfo"
	"github.com/tonyifeosame/sbs-backend/internal/platform/requestctx"
)

// LoggerOptions configures NewLogger.
type LoggerOptions struct {
	Service string
	Env     string
	Level   slog.Leveler
	Format  string // "json" (default) or "text"
}

// NewLogger returns a logger that redacts sensitive attributes, adds the
// service, environment and version, and adds request_id, trace_id and span_id
// from the context of each record.
func NewLogger(w io.Writer, opts LoggerOptions) *slog.Logger {
	hopts := &slog.HandlerOptions{Level: opts.Level, ReplaceAttr: redactAttr}
	var h slog.Handler
	if opts.Format == "text" {
		h = slog.NewTextHandler(w, hopts)
	} else {
		h = slog.NewJSONHandler(w, hopts)
	}
	version, commit := buildinfo.Get()
	return slog.New(&contextHandler{Handler: h}).With(
		slog.String("service", opts.Service),
		slog.String("env", opts.Env),
		slog.String("version", version),
		slog.String("commit", commit),
	)
}

// contextHandler adds request and trace identifiers from the context.
type contextHandler struct{ slog.Handler }

func (h *contextHandler) Handle(ctx context.Context, r slog.Record) error {
	if id := requestctx.RequestID(ctx); id != "" {
		r.AddAttrs(slog.String("request_id", id))
	}
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		r.AddAttrs(slog.String("trace_id", sc.TraceID().String()), slog.String("span_id", sc.SpanID().String()))
	}
	return h.Handler.Handle(ctx, r)
}

func (h *contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &contextHandler{Handler: h.Handler.WithAttrs(attrs)}
}

func (h *contextHandler) WithGroup(name string) slog.Handler {
	return &contextHandler{Handler: h.Handler.WithGroup(name)}
}
