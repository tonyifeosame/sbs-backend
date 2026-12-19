package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"github.com/tonyifeosame/sbs-backend/internal/platform/config"
	"github.com/tonyifeosame/sbs-backend/internal/platform/health"
	"github.com/tonyifeosame/sbs-backend/internal/platform/httpapi"
	"github.com/tonyifeosame/sbs-backend/internal/platform/httpapi/gen"
	"github.com/tonyifeosame/sbs-backend/internal/platform/httpserver"
	"github.com/tonyifeosame/sbs-backend/internal/platform/observability"
	"github.com/tonyifeosame/sbs-backend/internal/platform/ratelimit"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func newAPI(t *testing.T, checks health.Checks) http.Handler {
	t.Helper()
	cfg, err := config.Load(func(k string) (string, bool) {
		if k == "SBS_ENV" {
			return "ci", true
		}
		return "", false
	})
	if err != nil {
		t.Fatal(err)
	}
	routes := httpapi.Routes(&httpapi.Server{Readiness: checks, Logger: discard}, discard)
	return httpserver.NewHandler(routes, httpserver.HandlerOptions{
		Config: cfg, Logger: discard, Reporter: observability.NoopReporter{},
		Limiter:         ratelimit.NewMemory(ratelimit.Config{RequestsPerMinute: 60, Burst: 5}),
		RateLimitExempt: httpapi.HealthPaths, Service: "test",
	})
}

func spec(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := gen.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// validate checks a recorded response against the OpenAPI operation.
func validate(t *testing.T, doc *openapi3.T, method, path string, rec *httptest.ResponseRecorder) {
	t.Helper()
	item := doc.Paths.Find(path)
	if item == nil {
		t.Fatalf("path %s not in spec", path)
	}
	op := item.GetOperation(method)
	req := httptest.NewRequest(method, httpapi.BasePath+path, nil)
	input := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request: req,
			Route:   &routers.Route{Spec: doc, Path: path, PathItem: item, Method: method, Operation: op},
		},
		Status: rec.Code,
		Header: rec.Header(),
		Body:   io.NopCloser(bytes.NewReader(rec.Body.Bytes())),
		Options: &openapi3filter.Options{
			IncludeResponseStatus: true,
		},
	}
	if err := openapi3filter.ValidateResponse(context.Background(), input); err != nil {
		t.Fatalf("%s %s %d does not match the spec: %v\nbody: %s", method, path, rec.Code, err, rec.Body.String())
	}
}

func do(h http.Handler, method, target string, body io.Reader, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, body)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthz(t *testing.T) {
	rec := do(newAPI(t, health.Checks{}), http.MethodGet, "/api/v1/healthz", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	var body gen.Health
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Status != "ok" || body.Version == "" {
		t.Fatalf("body %s (%v)", rec.Body.String(), err)
	}
	validate(t, spec(t), http.MethodGet, "/healthz", rec)
}

func TestReadyzNotConfigured(t *testing.T) {
	rec := do(newAPI(t, health.Checks{}), http.MethodGet, "/api/v1/readyz", nil, map[string]string{"X-Request-ID": "abc-123"})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
		t.Fatalf("content type %q", ct)
	}
	var body gen.NotReadyProblem
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Checks.Database != gen.CheckStatusNotConfigured || body.RequestId == nil || *body.RequestId != "abc-123" {
		t.Fatalf("body %s", rec.Body.String())
	}
	validate(t, spec(t), http.MethodGet, "/readyz", rec)
}

func TestReadyzReady(t *testing.T) {
	okProbe := health.ProbeFunc(func(context.Context) error { return nil })
	rec := do(newAPI(t, health.Checks{Database: okProbe, Redis: okProbe}), http.MethodGet, "/api/v1/readyz", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"objectstore":"not_configured"`) {
		t.Fatalf("body %s", rec.Body.String())
	}
	validate(t, spec(t), http.MethodGet, "/readyz", rec)
}

func TestUnknownRouteAndMethodAreProblems(t *testing.T) {
	h := newAPI(t, health.Checks{})
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, "/api/v1/nope", http.StatusNotFound},
		{http.MethodGet, "/", http.StatusNotFound},
		{http.MethodPost, "/api/v1/healthz", http.StatusMethodNotAllowed},
	} {
		rec := do(h, tc.method, tc.path, nil, nil)
		if rec.Code != tc.status || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/problem+json") {
			t.Fatalf("%s %s: %d %q %s", tc.method, tc.path, rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
		}
		var p map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || p["type"] == nil || p["request_id"] == nil {
			t.Fatalf("not a problem body: %s", rec.Body.String())
		}
	}
}

func TestHealthProbesAreNotRateLimited(t *testing.T) {
	h := newAPI(t, health.Checks{})
	for range 20 {
		if rec := do(h, http.MethodGet, "/api/v1/healthz", nil, nil); rec.Code != http.StatusOK {
			t.Fatalf("probe limited: %d", rec.Code)
		}
	}
}

func TestSpecIsValid(t *testing.T) {
	doc := spec(t)
	// Validates the document, including every example against its schema.
	if err := doc.Validate(context.Background(), openapi3.EnableExamplesValidation()); err != nil {
		t.Fatal(err)
	}
}
