package httpserver

import (
	"net/http"
	"strings"

	"github.com/tonyifeosame/sbs-backend/internal/platform/problem"
)

// SecurityHeaders sets the API's baseline response headers (v3 §12.6). The
// default Cache-Control is no-store; handlers may override it.
func SecurityHeaders() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Cache-Control", "no-store")
			next.ServeHTTP(w, r)
		})
	}
}

// problemWriter replaces plain-text error responses written by net/http (for
// example ServeMux's 404 and 405) with problem+json bodies.
type problemWriter struct {
	http.ResponseWriter
	r          *http.Request
	suppressed bool
	wrote      bool
}

func (p *problemWriter) WriteHeader(code int) {
	if p.wrote {
		return
	}
	p.wrote = true
	ct := p.Header().Get("Content-Type")
	if code >= 400 && (ct == "" || strings.HasPrefix(ct, "text/plain")) {
		p.suppressed = true
		problem.Write(p.ResponseWriter, p.r, problem.ForStatus(code))
		return
	}
	p.ResponseWriter.WriteHeader(code)
}

func (p *problemWriter) Write(b []byte) (int, error) {
	if !p.wrote {
		p.WriteHeader(http.StatusOK)
	}
	if p.suppressed {
		return len(b), nil
	}
	return p.ResponseWriter.Write(b)
}

func (p *problemWriter) Unwrap() http.ResponseWriter { return p.ResponseWriter }

// ProblemErrors converts plain-text error responses into problem+json.
func ProblemErrors() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(&problemWriter{ResponseWriter: w, r: r}, r)
		})
	}
}
