package httpserver

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/tonyifeosame/sbs-backend/internal/platform/observability"
	"github.com/tonyifeosame/sbs-backend/internal/platform/problem"
)

// Recover turns a panic into a 500 problem. The stack goes to the log and the
// error reporter, never to the response body.
func Recover(logger *slog.Logger, reporter observability.ErrorReporter) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				rec := recover()
				if rec == nil {
					return
				}
				if rec == http.ErrAbortHandler { //nolint:errorlint // sentinel compared by identity, as net/http does
					panic(rec)
				}
				err := fmt.Errorf("panic: %v", rec)
				logger.ErrorContext(r.Context(), "panic recovered",
					slog.String("error", err.Error()), slog.String("stack", string(debug.Stack())))
				reporter.Report(r.Context(), err)
				problem.Write(w, r, problem.Internal)
			}()
			next.ServeHTTP(w, r)
		})
	}
}
