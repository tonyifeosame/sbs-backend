package observability

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/tonyifeosame/sbs-backend/internal/platform/requestctx"
)

func TestLoggerRedactsSensitiveValues(t *testing.T) {
	var buf bytes.Buffer
	logger := NewLogger(&buf, LoggerOptions{Service: "test", Env: "ci", Level: slog.LevelDebug})
	logger.Info("login attempt",
		"password", "hunter2",
		"Authorization", "Bearer abc.def.ghi",
		"refresh_token", "rt-123",
		"cookie", "session=xyz",
		"database_url", "postgres://u:p4ss@h/db",
		"detail", "connect to postgres://sbs_app:inline-secret@127.0.0.1:55432/surebetslips failed",
		slog.Group("nested", slog.String("api_key", "k-999")),
	)
	out := buf.String()
	for _, secret := range []string{"hunter2", "abc.def.ghi", "rt-123", "session=xyz", "p4ss", "inline-secret", "k-999"} {
		if strings.Contains(out, secret) {
			t.Fatalf("secret %q leaked: %s", secret, out)
		}
	}
	for _, want := range []string{`"service":"test"`, `"env":"ci"`, `"version"`, Redacted} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %s in %s", want, out)
		}
	}
}

func TestLoggerAddsRequestAndTraceIDs(t *testing.T) {
	tp := sdktrace.NewTracerProvider()
	defer func() { _ = tp.Shutdown(context.Background()) }()
	ctx, span := tp.Tracer("t").Start(requestctx.WithRequestID(context.Background(), "req-42"), "op")
	defer span.End()

	var buf bytes.Buffer
	NewLogger(&buf, LoggerOptions{Service: "s"}).InfoContext(ctx, "hello")
	out := buf.String()
	if !strings.Contains(out, `"request_id":"req-42"`) || !strings.Contains(out, span.SpanContext().TraceID().String()) {
		t.Fatalf("missing ids: %s", out)
	}
}

func TestTracingIsNoopWithoutEndpoint(t *testing.T) {
	before := otel.GetTracerProvider()
	shutdown, err := SetupTracing(context.Background(), TracingOptions{Service: "s"})
	if err != nil {
		t.Fatal(err)
	}
	if otel.GetTracerProvider() != before {
		t.Fatal("tracer provider must not change when no endpoint is configured")
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestLogReporterRedacts(t *testing.T) {
	var buf bytes.Buffer
	LogReporter{Logger: NewLogger(&buf, LoggerOptions{})}.Report(context.Background(),
		errors.New("dial postgres://a:topsecret@h/db"), slog.String("token", "t-1"))
	if strings.Contains(buf.String(), "topsecret") || strings.Contains(buf.String(), "t-1") {
		t.Fatalf("leak: %s", buf.String())
	}
	NoopReporter{}.Report(context.Background(), errors.New("x"))
}
