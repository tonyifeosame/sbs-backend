// Package db opens the PostgreSQL pool (pgx v5 with OpenTelemetry tracing)
// and enforces the wrong-database guard (v3 §13.6) before the pool is used.
package db

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/tonyifeosame/sbs-backend/internal/platform/config"
	"github.com/tonyifeosame/sbs-backend/internal/platform/db/dbgen"
)

// MarkerPrefix starts every SureBetSlips database marker. The bootstrap sets
// it with COMMENT ON DATABASE (deploy/db/bootstrap/bootstrap.sql).
const MarkerPrefix = "sbs-marker:"

// Expected is what the guard requires of the connected database.
type Expected struct {
	Database string
	Role     string
	Marker   string
}

// ExpectedFromConfig returns the runtime expectations (role sbs_app).
func ExpectedFromConfig(c config.DBConfig) Expected {
	return Expected{Database: c.Name, Role: c.ExpectedRole, Marker: c.Marker}
}

// ErrGuard is wrapped by every guard failure.
var ErrGuard = errors.New("wrong-database guard failed")

// IdentityQuerier is the subset of dbgen.Querier the guard needs.
type IdentityQuerier interface {
	DatabaseIdentity(ctx context.Context) (dbgen.DatabaseIdentityRow, error)
}

// Guard refuses to proceed unless the connection is to the expected database,
// as the expected non-superuser role, and the database carries the expected
// marker. It fails closed: connection errors are guard failures too.
func Guard(ctx context.Context, q IdentityQuerier, want Expected) error {
	if want.Database == "" || want.Role == "" || !strings.HasPrefix(want.Marker, MarkerPrefix) {
		return fmt.Errorf("%w: expected database, role and a %q marker must all be configured", ErrGuard, MarkerPrefix)
	}
	got, err := q.DatabaseIdentity(ctx)
	if err != nil {
		return fmt.Errorf("%w: cannot read database identity: %w", ErrGuard, err)
	}
	var problems []string
	if got.DatabaseName != want.Database {
		problems = append(problems, fmt.Sprintf("connected to database %q, expected %q", got.DatabaseName, want.Database))
	}
	if got.RoleName != want.Role {
		problems = append(problems, fmt.Sprintf("connected as role %q, expected %q", got.RoleName, want.Role))
	}
	if got.IsSuperuser {
		problems = append(problems, fmt.Sprintf("role %q is a superuser; services must never connect as a superuser", got.RoleName))
	}
	if strings.TrimSpace(got.Marker) != want.Marker {
		problems = append(problems, "database marker does not match SBS_DATABASE_MARKER")
	}
	if len(problems) > 0 {
		return fmt.Errorf("%w: %s", ErrGuard, strings.Join(problems, "; "))
	}
	return nil
}
