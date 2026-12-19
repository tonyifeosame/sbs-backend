// Package dbtest connects integration tests to a disposable SBS database, and
// refuses any other. It is imported only by tests built with -tags integration.
//
// Every connection must:
//   - use a postgres:// URL whose single host is loopback (db.SingleHost refuses
//     ?host= overrides, service files and multi-host URLs);
//   - pass the wrong-database guard for the expected role: database name, the
//     bootstrap marker (SBS_TEST_DATABASE_MARKER) and not a superuser.
//
// The marker is a fresh UUID written by the bootstrap of the disposable
// cluster (CI generates one per run), so no other database can match it.
//
// Variables:
//
//	SBS_TEST_DATABASE_URL           sbs_app (required to run the tests)
//	SBS_TEST_MIGRATE_DATABASE_URL   sbs_migrator (optional)
//	SBS_TEST_READONLY_DATABASE_URL  sbs_readonly (optional)
//	SBS_TEST_SUPERUSER_URL          the cluster superuser, for the guard's
//	                                superuser test only (optional)
//	SBS_TEST_DATABASE_MARKER        required with SBS_TEST_DATABASE_URL
//	SBS_TEST_DATABASE_NAME          default surebetslips
//	SBS_TEST_REQUIRE_DB=1           fail instead of skip when unset (CI)
package dbtest

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tonyifeosame/sbs-backend/internal/platform/db"
	"github.com/tonyifeosame/sbs-backend/internal/platform/db/dbgen"
)

// Role names created by the bootstrap.
const (
	RoleApp      = "sbs_app"
	RoleMigrator = "sbs_migrator"
	RoleReadonly = "sbs_readonly"
)

// Target is the disposable database the tests may use.
type Target struct {
	Name   string
	Marker string
}

// Require returns the target, or skips the test (fails it when
// SBS_TEST_REQUIRE_DB=1) if SBS_TEST_DATABASE_URL is not set.
func Require(t testing.TB) Target {
	t.Helper()
	if os.Getenv("SBS_TEST_DATABASE_URL") == "" {
		msg := "SBS_TEST_DATABASE_URL is not set: database integration tests need a disposable, bootstrapped database (see docs/runbooks/local-development.md)"
		if os.Getenv("SBS_TEST_REQUIRE_DB") == "1" {
			t.Fatal(msg)
		}
		t.Skip(msg)
	}
	tg := Target{Name: os.Getenv("SBS_TEST_DATABASE_NAME"), Marker: os.Getenv("SBS_TEST_DATABASE_MARKER")}
	if tg.Name == "" {
		tg.Name = "surebetslips"
	}
	if tg.Marker == "" {
		t.Fatal("SBS_TEST_DATABASE_MARKER is required with SBS_TEST_DATABASE_URL")
	}
	return tg
}

// URL returns the value of env, skipping the test if it is unset and optional.
func URL(t testing.TB, env string) string {
	t.Helper()
	v := os.Getenv(env)
	if v == "" {
		if os.Getenv("SBS_TEST_REQUIRE_DB") == "1" {
			t.Fatalf("%s is not set (SBS_TEST_REQUIRE_DB=1)", env)
		}
		t.Skipf("%s is not set", env)
	}
	return v
}

// CheckLoopback fails the test unless dsn's single host is loopback.
func CheckLoopback(t testing.TB, env, dsn string) {
	t.Helper()
	host, err := db.SingleHost(dsn)
	if err != nil {
		t.Fatalf("%s %v", env, err)
	}
	if !db.IsLoopback(host) {
		t.Fatalf("%s points at %q: integration tests run only against a loopback, disposable database", env, host)
	}
}

// Pool opens a pool from env and refuses it unless it is on loopback and
// passes the guard as role. The pool is closed when the test ends.
func Pool(t testing.TB, tg Target, env, role string) *pgxpool.Pool {
	t.Helper()
	dsn := URL(t, env)
	CheckLoopback(t, env, dsn)
	pool := Connect(t, env, dsn)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.Guard(ctx, dbgen.New(pool), db.Expected{Database: tg.Name, Role: role, Marker: tg.Marker}); err != nil {
		t.Fatalf("%s is not the disposable SBS test database; refusing to run: %v", env, err)
	}
	return pool
}

// Connect opens a pool without the guard, after the loopback check. Use it
// only to prove that the guard rejects a connection; never run statements that
// change anything through it.
func Connect(t testing.TB, env, dsn string) *pgxpool.Pool {
	t.Helper()
	CheckLoopback(t, env, dsn)
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("%s: invalid connection URL", env)
	}
	t.Cleanup(pool.Close)
	return pool
}
