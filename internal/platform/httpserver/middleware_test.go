package httpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tonyifeosame/sbs-backend/internal/platform/config"
	"github.com/tonyifeosame/sbs-backend/internal/platform/observability"
	"github.com/tonyifeosame/sbs-backend/internal/platform/ratelimit"
	"github.com/tonyifeosame/sbs-backend/internal/platform/requestctx"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func testConfig(t *testing.T, extra map[string]string) *config.Config {
	t.Helper()
	env := map[string]string{"SBS_ENV": "ci"}
	for k, v := range extra {
		env[k] = v
	}
	cfg, err := config.Load(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func handler(t *testing.T, routes http.Handler, extra map[string]string) http.Handler {
	t.Helper()
	cfg := testConfig(t, extra)
	return NewHandler(routes, HandlerOptions{
		Config: cfg, Logger: discard, Reporter: observability.NoopReporter{}, Service: "t",
		Limiter: ratelimit.NewMemory(ratelimit.Config{RequestsPerMinute: cfg.RateLimit.RequestsPerMinute, Burst: cfg.RateLimit.Burst}),
	})
}

func serve(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func assertProblem(t *testing.T, rec *httptest.ResponseRecorder, status int, typ string) map[string]any {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d want %d: %s", rec.Code, status, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content type %q", ct)
	}
	var p map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p["type"] != typ {
		t.Fatalf("type %v want %s", p["type"], typ)
	}
	return p
}

var okHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	_, _ = io.WriteString(w, requestctx.RequestID(r.Context()))
})

func TestRequestIDPropagation(t *testing.T) {
	h := handler(t, okHandler, nil)
	r := httptest.NewRequest(http.MethodGet, "/x", nil)
	r.Header.Set(RequestIDHeader, "client-id_1.2")
	rec := serve(h, r)
	if rec.Header().Get(RequestIDHeader) != "client-id_1.2" || rec.Body.String() != "client-id_1.2" {
		t.Fatalf("valid id must propagate: %q %q", rec.Header().Get(RequestIDHeader), rec.Body.String())
	}
	r = httptest.NewRequest(http.MethodGet, "/x", nil)
	r.Header.Set(RequestIDHeader, "bad id<script>")
	rec = serve(h, r)
	if got := rec.Header().Get(RequestIDHeader); got == "" || strings.Contains(got, "<") || rec.Body.String() != got {
		t.Fatalf("invalid id must be replaced: %q", got)
	}
}

func TestPanicBecomesProblemWithoutStack(t *testing.T) {
	var reported error
	cfg := testConfig(t, nil)
	h := NewHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("secret internal detail") }),
		HandlerOptions{Config: cfg, Logger: discard, Service: "t",
			Reporter: reporterFunc(func(_ context.Context, err error) { reported = err })})
	rec := serve(h, httptest.NewRequest(http.MethodGet, "/boom", nil))
	assertProblem(t, rec, 500, "urn:sbs:problem:internal")
	body := rec.Body.String()
	if strings.Contains(body, "secret internal detail") || strings.Contains(body, "goroutine") {
		t.Fatalf("panic details leaked: %s", body)
	}
	if reported == nil {
		t.Fatal("panic must be reported")
	}
}

// TestPanicIsAccessLogged: a panicking request still gets its access-log line
// (status 500, panic=true), and Recover still writes the problem response.
func TestPanicIsAccessLogged(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	cfg := testConfig(t, nil)
	h := NewHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }),
		HandlerOptions{Config: cfg, Logger: logger, Service: "t",
			Reporter: reporterFunc(func(context.Context, error) {})})
	rec := serve(h, httptest.NewRequest(http.MethodGet, "/boom?token=hidden", nil))
	assertProblem(t, rec, 500, "urn:sbs:problem:internal")

	var access map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("log line is not JSON: %q", line)
		}
		if m["msg"] == "http request" {
			access = m
		}
	}
	if access == nil {
		t.Fatalf("no access-log line for the panicking request; log:\n%s", buf.String())
	}
	if access["status"] != float64(500) || access["panic"] != true || access["path"] != "/boom" {
		t.Fatalf("access-log line = %v, want status 500, panic true, path /boom", access)
	}
	if strings.Contains(buf.String(), "hidden") {
		t.Fatal("query string must never be logged")
	}
}

type reporterFunc func(context.Context, error)

func (f reporterFunc) Report(ctx context.Context, err error, _ ...slog.Attr) { f(ctx, err) }

func TestBodyLimit(t *testing.T) {
	read := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			if IsBodyTooLarge(err) {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				return
			}
			t.Errorf("unexpected error %v", err)
		}
	})
	h := handler(t, read, map[string]string{"SBS_HTTP_BODY_LIMIT_BYTES": "1024"})
	rec := serve(h, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(strings.Repeat("a", 2048))))
	assertProblem(t, rec, 413, "urn:sbs:problem:payload-too-large")

	// Streamed body without Content-Length is capped by MaxBytesReader.
	r := httptest.NewRequest(http.MethodPost, "/x", io.NopCloser(strings.NewReader(strings.Repeat("a", 2048))))
	r.ContentLength = -1
	rec = serve(h, r)
	assertProblem(t, rec, 413, "urn:sbs:problem:payload-too-large")
}

func TestSecurityHeaders(t *testing.T) {
	rec := serve(handler(t, okHandler, nil), httptest.NewRequest(http.MethodGet, "/x", nil))
	want := map[string]string{
		"X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer",
		"X-Frame-Options": "DENY", "Cache-Control": "no-store",
	}
	for k, v := range want {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("%s = %q want %q", k, got, v)
		}
	}
}

func TestCORS(t *testing.T) {
	h := handler(t, okHandler, map[string]string{"SBS_CORS_ALLOWED_ORIGINS": "https://app.example"})
	preflight := func(origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodOptions, "/x", nil)
		r.Header.Set("Origin", origin)
		r.Header.Set("Access-Control-Request-Method", "POST")
		return serve(h, r)
	}
	assertProblem(t, preflight("https://evil.example"), 403, "urn:sbs:problem:cors-origin-denied")

	rec := preflight("https://app.example")
	if rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Origin") != "https://app.example" {
		t.Fatalf("allowed preflight: %d %v", rec.Code, rec.Header())
	}

	r := httptest.NewRequest(http.MethodGet, "/x", nil)
	r.Header.Set("Origin", "https://evil.example")
	rec = serve(h, r)
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("disallowed origin must get no CORS headers")
	}

	// Default configuration denies every cross-origin preflight.
	r = httptest.NewRequest(http.MethodOptions, "/x", nil)
	r.Header.Set("Origin", "http://127.0.0.1:5173")
	r.Header.Set("Access-Control-Request-Method", "GET")
	assertProblem(t, serve(handler(t, okHandler, nil), r), 403, "urn:sbs:problem:cors-origin-denied")
}

func TestRateLimit(t *testing.T) {
	h := handler(t, okHandler, map[string]string{"SBS_RATE_LIMIT_RPM": "60", "SBS_RATE_LIMIT_BURST": "2"})
	for i := range 2 {
		rec := serve(h, httptest.NewRequest(http.MethodGet, "/x", nil))
		if rec.Code != 200 || rec.Header().Get("RateLimit-Limit") != "2" || rec.Header().Get("RateLimit-Remaining") == "" {
			t.Fatalf("request %d: %d %v", i, rec.Code, rec.Header())
		}
	}
	rec := serve(h, httptest.NewRequest(http.MethodGet, "/x", nil))
	assertProblem(t, rec, 429, "urn:sbs:problem:rate-limited")
	if rec.Header().Get("Retry-After") == "" || rec.Header().Get("RateLimit-Reset") == "" {
		t.Fatalf("missing rate-limit headers: %v", rec.Header())
	}
}

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "10.0.0.1:5555"
	r.Header.Set("X-Forwarded-For", "198.51.100.1, 203.0.113.9")
	if ClientIP(r, false) != "10.0.0.1" {
		t.Fatal("proxy headers must be ignored unless trusted")
	}
	if ClientIP(r, true) != "203.0.113.9" {
		t.Fatal("trusted proxy: right-most entry")
	}
}

func TestRunBindsAndShutsDown(t *testing.T) {
	cfg := testConfig(t, nil)
	cfg.HTTP.Addr = "127.0.0.1:0" // ephemeral port for the test only
	srv := NewServer(cfg.HTTP, okHandler, discard)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, srv, time.Second, discard) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not shut down")
	}
}

func TestRunReportsListenError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	cfg := testConfig(t, map[string]string{"SBS_HTTP_ADDR": ln.Addr().String()})
	err = Run(context.Background(), NewServer(cfg.HTTP, okHandler, discard), time.Second, discard)
	if err == nil || errors.Is(err, http.ErrServerClosed) {
		t.Fatalf("want a listen error, got %v", err)
	}
}
