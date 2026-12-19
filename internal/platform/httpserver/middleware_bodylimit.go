package httpserver

import (
	"errors"
	"net/http"

	"github.com/tonyifeosame/sbs-backend/internal/platform/problem"
)

// BodyLimit rejects bodies larger than limit with 413. Declared lengths are
// checked up front; streamed bodies are capped with http.MaxBytesReader.
func BodyLimit(limit int64) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength > limit {
				problem.Write(w, r, problem.PayloadTooLarge)
				return
			}
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, limit)
			}
			next.ServeHTTP(w, r)
		})
	}
}

// IsBodyTooLarge reports whether err came from a body exceeding BodyLimit.
func IsBodyTooLarge(err error) bool {
	var mbe *http.MaxBytesError
	return errors.As(err, &mbe)
}
