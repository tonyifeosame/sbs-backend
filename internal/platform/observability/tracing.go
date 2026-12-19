package observability

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.32.0"

	"github.com/tonyifeosame/sbs-backend/internal/platform/buildinfo"
)

// TracingOptions configures SetupTracing.
type TracingOptions struct {
	Service      string
	Env          string
	OTLPEndpoint string // host:port of an OTLP gRPC collector; empty = no export
	Insecure     bool   // plaintext gRPC (local Jaeger only)
}

// SetupTracing installs the W3C trace-context propagator and, only when an
// OTLP endpoint is configured, a batching tracer provider that exports spans.
// Without an endpoint the global tracer stays a no-op and no network
// connection is attempted. The returned function flushes and shuts down.
func SetupTracing(ctx context.Context, opts TracingOptions) (shutdown func(context.Context) error, err error) {
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	if opts.OTLPEndpoint == "" {
		return func(context.Context) error { return nil }, nil
	}

	clientOpts := []otlptracegrpc.Option{otlptracegrpc.WithEndpoint(opts.OTLPEndpoint)}
	if opts.Insecure {
		clientOpts = append(clientOpts, otlptracegrpc.WithInsecure())
	}
	exporter, err := otlptracegrpc.New(ctx, clientOpts...)
	if err != nil {
		return nil, fmt.Errorf("create OTLP trace exporter: %w", err)
	}
	version, commit := buildinfo.Get()
	res, err := resource.Merge(resource.Default(), resource.NewSchemaless(
		semconv.ServiceName(opts.Service),
		semconv.ServiceVersion(version),
		semconv.DeploymentEnvironmentName(opts.Env),
		attribute.String("vcs.ref.head.revision", commit),
	))
	if err != nil {
		return nil, fmt.Errorf("build OTel resource: %w", err)
	}
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exporter), sdktrace.WithResource(res))
	otel.SetTracerProvider(tp)
	return tp.Shutdown, nil
}
