// Package requestctx carries per-request values (the request id) through a
// context without creating import cycles between the HTTP, logging and
// problem packages.
package requestctx

import "context"

type ctxKey struct{}

// WithRequestID returns a context carrying the request id.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, ctxKey{}, id)
}

// RequestID returns the request id, or "" when none is set.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(ctxKey{}).(string)
	return id
}
