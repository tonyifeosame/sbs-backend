// Package httpapi implements the generated OpenAPI server interface and mounts
// it under /api/v1.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/tonyifeosame/sbs-backend/internal/platform/buildinfo"
	"github.com/tonyifeosame/sbs-backend/internal/platform/health"
	"github.com/tonyifeosame/sbs-backend/internal/platform/httpapi/gen"
	"github.com/tonyifeosame/sbs-backend/internal/platform/httpserver"
	"github.com/tonyifeosame/sbs-backend/internal/platform/problem"
	"github.com/tonyifeosame/sbs-backend/internal/platform/requestctx"
)

// BasePath is where the API is mounted.
const BasePath = "/api/v1"

// Readiness runs the readiness checks.
type Readiness interface {
	Run(ctx context.Context) health.Report
}

// Server implements gen.StrictServerInterface.
type Server struct {
	Readiness Readiness
	Logger    *slog.Logger
}

var _ gen.StrictServerInterface = (*Server)(nil)

// GetHealth reports liveness. It checks no dependencies.
func (s *Server) GetHealth(context.Context, gen.GetHealthRequestObject) (gen.GetHealthResponseObject, error) {
	version, commit := buildinfo.Get()
	return gen.GetHealth200JSONResponse{Status: gen.HealthStatusOk, Version: version, Commit: commit}, nil
}

// GetReadiness reports readiness: 200 when the database is usable, otherwise
// a 503 problem listing every check.
func (s *Server) GetReadiness(ctx context.Context, _ gen.GetReadinessRequestObject) (gen.GetReadinessResponseObject, error) {
	r := s.Readiness.Run(ctx)
	checks := gen.ReadinessChecks{
		Database:    gen.CheckStatus(r.Database),
		Redis:       gen.CheckStatus(r.Redis),
		Objectstore: gen.CheckStatus(r.ObjectStore),
	}
	if r.Ready {
		return gen.GetReadiness200JSONResponse{Status: gen.Ready, Checks: checks}, nil
	}
	detail := "One or more required dependencies are unavailable."
	instance := BasePath + "/readyz"
	p := gen.GetReadiness503ApplicationProblemPlusJSONResponse{
		Type:     problem.TypePrefix + "not-ready",
		Title:    "Service not ready",
		Status:   http.StatusServiceUnavailable,
		Detail:   &detail,
		Instance: &instance,
		Checks:   checks,
	}
	if id := requestctx.RequestID(ctx); id != "" {
		p.RequestId = &id
	}
	return p, nil
}

// Routes returns the API routes mounted under BasePath on a new ServeMux.
// Unknown paths and methods become problem+json through the middleware chain.
func Routes(s *Server, logger *slog.Logger) http.Handler {
	strict := gen.NewStrictHandlerWithOptions(s, nil, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			if httpserver.IsBodyTooLarge(err) {
				problem.Write(w, r, problem.PayloadTooLarge)
				return
			}
			problem.Write(w, r, problem.BadRequest)
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			logger.ErrorContext(r.Context(), "handler error", slog.String("error", err.Error()))
			problem.Write(w, r, problem.Internal)
		},
	})
	mux := http.NewServeMux()
	return gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseURL:    BasePath,
		BaseRouter: mux,
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, _ error) {
			problem.Write(w, r, problem.BadRequest)
		},
	})
}

// HealthPaths are exempt from rate limiting (probes).
var HealthPaths = []string{BasePath + "/healthz", BasePath + "/readyz"}
