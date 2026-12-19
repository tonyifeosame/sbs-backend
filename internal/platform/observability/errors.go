package observability

import (
	"context"
	"log/slog"
)

// ErrorReporter sends unexpected errors to an error-tracking service. The
// vendor is not chosen (U-10, W3-D12): Phase 0 provides only no-op and log
// implementations behind this interface.
type ErrorReporter interface {
	Report(ctx context.Context, err error, attrs ...slog.Attr)
}

// NoopReporter discards reports.
type NoopReporter struct{}

// Report implements ErrorReporter.
func (NoopReporter) Report(context.Context, error, ...slog.Attr) {}

// LogReporter writes reports to the structured log at error level. Values are
// redacted by the logger's handler.
type LogReporter struct{ Logger *slog.Logger }

// Report implements ErrorReporter.
func (r LogReporter) Report(ctx context.Context, err error, attrs ...slog.Attr) {
	args := make([]any, 0, len(attrs)+1)
	args = append(args, slog.String("error", RedactText(err.Error())))
	for _, a := range attrs {
		args = append(args, a)
	}
	r.Logger.ErrorContext(ctx, "unexpected error reported", args...)
}
