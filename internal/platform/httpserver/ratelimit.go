package httpserver

import (
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tonyifeosame/sbs-backend/internal/platform/problem"
	"github.com/tonyifeosame/sbs-backend/internal/platform/ratelimit"
)

// RateLimitOptions configures RateLimit.
type RateLimitOptions struct {
	Limiter           ratelimit.Limiter
	TrustProxyHeaders bool
	// Exempt paths are not limited (liveness and readiness probes).
	Exempt []string
	Logger *slog.Logger
}

// RateLimit limits requests per client IP hash and sets the RateLimit-*
// headers (v3 §14). A limiter error lets the request through.
func RateLimit(opts RateLimitOptions) Middleware {
	exempt := make(map[string]bool, len(opts.Exempt))
	for _, p := range opts.Exempt {
		exempt[p] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if exempt[r.URL.Path] {
				next.ServeHTTP(w, r)
				return
			}
			key := ratelimit.HashKey(ClientIP(r, opts.TrustProxyHeaders))
			d, err := opts.Limiter.Allow(r.Context(), key)
			if err != nil {
				opts.Logger.WarnContext(r.Context(), "rate limiter error; request allowed", slog.String("error", err.Error()))
				next.ServeHTTP(w, r)
				return
			}
			h := w.Header()
			h.Set("RateLimit-Limit", strconv.Itoa(d.Limit))
			h.Set("RateLimit-Remaining", strconv.Itoa(d.Remaining))
			h.Set("RateLimit-Reset", strconv.Itoa(ceilSeconds(d.ResetAfter)))
			if !d.Allowed {
				h.Set("Retry-After", strconv.Itoa(max(1, ceilSeconds(d.RetryAfter))))
				problem.Write(w, r, problem.TooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func ceilSeconds(d time.Duration) int {
	return int((d + time.Second - 1) / time.Second)
}

// ClientIP returns the client address. Behind a trusted reverse proxy it uses
// the right-most X-Forwarded-For entry (the one the proxy appended).
func ClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if ip := net.ParseIP(strings.TrimSpace(parts[len(parts)-1])); ip != nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
