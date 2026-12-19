// Package problem writes RFC 9457 problem details (application/problem+json).
// Problem bodies are user-safe: internal error text is never included.
package problem

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/tonyifeosame/sbs-backend/internal/platform/requestctx"
)

// ContentType is the RFC 9457 media type.
const ContentType = "application/problem+json"

// TypePrefix is the stable namespace for problem type URIs.
const TypePrefix = "urn:sbs:problem:"

// Problem is an RFC 9457 problem details object.
type Problem struct {
	Type      string `json:"type"`
	Title     string `json:"title"`
	Status    int    `json:"status"`
	Detail    string `json:"detail,omitempty"`
	Instance  string `json:"instance,omitempty"`
	RequestID string `json:"request_id,omitempty"`
}

// New builds a problem with type urn:sbs:problem:<slug>.
func New(status int, slug, title, detail string) Problem {
	return Problem{Type: TypePrefix + slug, Title: title, Status: status, Detail: detail}
}

// Common problems.
var (
	BadRequest       = New(http.StatusBadRequest, "bad-request", "Bad request", "The request could not be understood.")
	NotFound         = New(http.StatusNotFound, "not-found", "Not found", "The requested resource does not exist.")
	MethodNotAllowed = New(http.StatusMethodNotAllowed, "method-not-allowed", "Method not allowed", "This method is not supported for the resource.")
	PayloadTooLarge  = New(http.StatusRequestEntityTooLarge, "payload-too-large", "Payload too large", "The request body exceeds the size limit.")
	TooManyRequests  = New(http.StatusTooManyRequests, "rate-limited", "Too many requests", "Rate limit exceeded. Retry later.")
	Internal         = New(http.StatusInternalServerError, "internal", "Internal error", "An unexpected error occurred.")
	Forbidden        = New(http.StatusForbidden, "forbidden", "Forbidden", "The request is not allowed.")
)

// ForStatus returns the common problem for an HTTP status, falling back to a
// generic problem with the standard status text.
func ForStatus(status int) Problem {
	switch status {
	case http.StatusBadRequest:
		return BadRequest
	case http.StatusForbidden:
		return Forbidden
	case http.StatusNotFound:
		return NotFound
	case http.StatusMethodNotAllowed:
		return MethodNotAllowed
	case http.StatusRequestEntityTooLarge:
		return PayloadTooLarge
	case http.StatusTooManyRequests:
		return TooManyRequests
	case http.StatusInternalServerError:
		return Internal
	}
	return New(status, "http-"+strconv.Itoa(status), http.StatusText(status), "")
}

// Complete fills Instance and RequestID from the request.
func (p Problem) Complete(r *http.Request) Problem {
	if p.Instance == "" {
		p.Instance = r.URL.Path
	}
	if p.RequestID == "" {
		p.RequestID = requestctx.RequestID(r.Context())
	}
	return p
}

// Write sends p as the response, completing Instance and RequestID.
func Write(w http.ResponseWriter, r *http.Request, p Problem) {
	WriteJSON(w, p.Status, p.Complete(r))
}

// WriteJSON writes any problem-shaped body with the problem media type.
func WriteJSON(w http.ResponseWriter, status int, body any) {
	h := w.Header()
	h.Set("Content-Type", ContentType)
	h.Set("Cache-Control", "no-store")
	h.Del("Content-Length")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
