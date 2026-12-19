package httpserver

import (
	"net/http"

	"github.com/tonyifeosame/sbs-backend/internal/platform/problem"
)

// CORS allows cross-origin browser requests only from the exact origins in
// the allowlist. Requests from other origins get no CORS headers (the browser
// blocks them), and their preflights are refused. Empty allowlist = deny all.
func CORS(allowed []string) Middleware {
	set := make(map[string]bool, len(allowed))
	for _, o := range allowed {
		set[o] = true
	}
	const methods = "GET, POST, PUT, PATCH, DELETE"
	const headers = "Authorization, Content-Type, Idempotency-Key, If-Match, X-Request-ID, X-SBS-Refresh"
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			preflight := r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != ""
			if origin == "" {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Add("Vary", "Origin")
			if !set[origin] {
				if preflight {
					problem.Write(w, r, problem.New(http.StatusForbidden, "cors-origin-denied",
						"Origin not allowed", "Cross-origin requests from this origin are not allowed."))
					return
				}
				next.ServeHTTP(w, r)
				return
			}
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Allow-Credentials", "true")
			h.Set("Access-Control-Expose-Headers", "X-Request-ID, Retry-After, RateLimit-Limit, RateLimit-Remaining, RateLimit-Reset")
			if preflight {
				h.Set("Access-Control-Allow-Methods", methods)
				h.Set("Access-Control-Allow-Headers", headers)
				h.Set("Access-Control-Max-Age", "600")
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
