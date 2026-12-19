// Package httpserver provides the API's HTTP server and its middleware chain:
// request id, panic recovery, access log, security headers, problem+json
// fallbacks, CORS allowlist, body limit and per-client rate limiting.
package httpserver

import (
	"net/http"
)

// Middleware wraps a handler.
type Middleware func(http.Handler) http.Handler

// Chain applies middleware so that the first one listed is the outermost.
func Chain(h http.Handler, mws ...Middleware) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}
