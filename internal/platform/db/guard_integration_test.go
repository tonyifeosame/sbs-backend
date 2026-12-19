//go:build integration

package db_test

// Real-database tests for the wrong-database guard and the role model
// (plan Tasks 0.9, 0.10, 0.15). They need a disposable cluster bootstrapped
// with deploy/db/bootstrap and migrated with cmd/migrate up; dbtest refuses
// any database that is not on loopback or does not carry the test marker.
// Nothing here writes: privilege checks run inside transactions that are
// always rolled back, and they assert that the statement is refused.

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tonyifeosame/sbs-backend/internal/platform/db"
	"github.com/tonyifeosame/sbs-backend/internal/platform/db/dbgen"
	"github.com/tonyifeosame/sbs-backend/internal/platform/db/dbtest"
	"github.com/tonyifeosame/sbs-backend/migrations"
)

func ctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	return c
}

func TestGuardAcceptsEachRole(t *testing.T) {
	tg := dbtest.Require(t)
	// dbtest.Pool runs the guard itself and fails the test if it rejects.
	dbtest.Pool(t, tg, "SBS_TEST_DATABASE_URL", dbtest.RoleApp)
	t.Run("migrator", func(t *testing.T) {
		dbtest.Pool(t, tg, "SBS_TEST_MIGRATE_DATABASE_URL", dbtest.RoleMigrator)
	})
	t.Run("readonly", func(t *testing.T) {
		dbtest.Pool(t, tg, "SBS_TEST_READONLY_DATABASE_URL", dbtest.RoleReadonly)
	})
}

func TestGuardRejectsWrongExpectations(t *testing.T) {
	tg := dbtest.Require(t)
	pool := dbtest.Pool(t, tg, "SBS_TEST_DATABASE_URL", dbtest.RoleApp)
	q := dbgen.New(pool)
	tests := []struct {
		name string
		want db.Expected
		msg  string
	}{
		{"wrong marker", db.Expected{Database: tg.Name, Role: dbtest.RoleApp, Marker: db.MarkerPrefix + "00000000-0000-0000-0000-000000000000"}, "marker does not match"},
		{"wrong database", db.Expected{Database: "someone_elses_db", Role: dbtest.RoleApp, Marker: tg.Marker}, `expected "someone_elses_db"`},
		{"wrong role", db.Expected{Database: tg.Name, Role: dbtest.RoleMigrator, Marker: tg.Marker}, `expected "sbs_migrator"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := db.Guard(ctx(t), q, tt.want)
			if !errors.Is(err, db.ErrGuard) || !strings.Contains(err.Error(), tt.msg) {
				t.Fatalf("Guard = %v, want ErrGuard mentioning %q", err, tt.msg)
			}
		})
	}
}

// TestGuardRejectsAnotherDatabase: the same credentials pointed at another
// database on the cluster (here "postgres") must not pass. Either the
// connection is refused (CONNECT/pg_hba) or the guard rejects it; both are
// guard failures, because the guard fails closed.
func TestGuardRejectsAnotherDatabase(t *testing.T) {
	tg := dbtest.Require(t)
	dsn := dbtest.URL(t, "SBS_TEST_DATABASE_URL")
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal("SBS_TEST_DATABASE_URL is not a URL")
	}
	u.Path = "/postgres"
	other := dbtest.Connect(t, "SBS_TEST_DATABASE_URL (database postgres)", u.String())
	err = db.Guard(ctx(t), dbgen.New(other), db.Expected{Database: tg.Name, Role: dbtest.RoleApp, Marker: tg.Marker})
	if !errors.Is(err, db.ErrGuard) {
		t.Fatalf("Guard against database postgres = %v, want ErrGuard", err)
	}
}

// TestGuardRejectsSuperuser: even with the right database, marker and role
// name, a superuser connection is refused.
func TestGuardRejectsSuperuser(t *testing.T) {
	tg := dbtest.Require(t)
	dsn := dbtest.URL(t, "SBS_TEST_SUPERUSER_URL")
	su := dbtest.Connect(t, "SBS_TEST_SUPERUSER_URL", dsn)
	id, err := dbgen.New(su).DatabaseIdentity(ctx(t))
	if err != nil {
		t.Fatalf("read identity as superuser: %v", err)
	}
	if !id.IsSuperuser {
		t.Fatalf("SBS_TEST_SUPERUSER_URL connects as %q, which is not a superuser", id.RoleName)
	}
	err = db.Guard(ctx(t), dbgen.New(su), db.Expected{Database: tg.Name, Role: id.RoleName, Marker: tg.Marker})
	if !errors.Is(err, db.ErrGuard) || !strings.Contains(err.Error(), "superuser") {
		t.Fatalf("Guard as superuser = %v, want a superuser rejection", err)
	}
}

func TestGuardFailsClosedWhenUnreachable(t *testing.T) {
	dbtest.Require(t)
	// Port 1 on loopback: nothing listens there.
	pool := dbtest.Connect(t, "unreachable", "postgres://sbs_app@127.0.0.1:1/surebetslips?connect_timeout=1")
	err := db.Guard(ctx(t), dbgen.New(pool), db.Expected{Database: "surebetslips", Role: dbtest.RoleApp, Marker: db.MarkerPrefix + "x"})
	if !errors.Is(err, db.ErrGuard) {
		t.Fatalf("Guard = %v, want ErrGuard", err)
	}
}

// TestReadinessProbe: after cmd/migrate up, the database is at the version
// the binary embeds, readable by sbs_app.
func TestReadinessProbe(t *testing.T) {
	tg := dbtest.Require(t)
	pool := dbtest.Pool(t, tg, "SBS_TEST_DATABASE_URL", dbtest.RoleApp)
	latest, err := migrations.LatestVersion()
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Probe(dbgen.New(pool), latest)(ctx(t)); err != nil {
		t.Fatalf("probe: %v (run cmd/migrate up first)", err)
	}
	if err := db.Probe(dbgen.New(pool), latest+1)(ctx(t)); err == nil {
		t.Fatal("probe must fail when the binary expects a newer migration")
	}
}

// TestAppRoleExtensions: sbs_app's search_path is the extensions schema only,
// and citext compares case-insensitively with unqualified names (the operator
// resolves to citext's, not text's through the implicit cast).
func TestAppRoleExtensions(t *testing.T) {
	tg := dbtest.Require(t)
	pool := dbtest.Pool(t, tg, "SBS_TEST_DATABASE_URL", dbtest.RoleApp)
	var path string
	if err := pool.QueryRow(ctx(t), "SELECT current_setting('search_path')").Scan(&path); err != nil {
		t.Fatal(err)
	}
	if path != "extensions" {
		t.Fatalf("sbs_app search_path = %q, want extensions", path)
	}
	var equal bool
	if err := pool.QueryRow(ctx(t), "SELECT 'Alice@Example.COM'::citext = 'alice@example.com'::citext").Scan(&equal); err != nil {
		t.Fatalf("citext not usable by sbs_app: %v", err)
	}
	if !equal {
		t.Fatal("citext comparison is case-sensitive: the extension operators did not resolve")
	}
	var schema string
	if err := pool.QueryRow(ctx(t), "SELECT n.nspname FROM pg_catalog.pg_extension e JOIN pg_catalog.pg_namespace n ON n.oid = e.extnamespace WHERE e.extname = 'btree_gist'").Scan(&schema); err != nil || schema != "extensions" {
		t.Fatalf("btree_gist schema = %q, %v; want extensions", schema, err)
	}
}

// TestAppRoleCannotChangeSchema: sbs_app has DML through default privileges
// only. It cannot create objects anywhere or touch migration bookkeeping.
func TestAppRoleCannotChangeSchema(t *testing.T) {
	tg := dbtest.Require(t)
	pool := dbtest.Pool(t, tg, "SBS_TEST_DATABASE_URL", dbtest.RoleApp)
	for _, stmt := range []string{
		"CREATE TABLE platform.dbtest_probe (id int)",
		"CREATE TABLE river.dbtest_probe (id int)",
		"CREATE TABLE extensions.dbtest_probe (id int)",
		"CREATE TABLE public.dbtest_probe (id int)",
		"CREATE TABLE sbs_meta.dbtest_probe (id int)",
		"CREATE SCHEMA dbtest_probe",
		"DELETE FROM sbs_meta.goose_db_version",
		"CREATE TEMP TABLE dbtest_probe (id int)",
	} {
		assertRefused(t, pool, stmt)
	}
}

// TestReadonlyRoleCannotWrite: sbs_readonly sessions are read-only.
func TestReadonlyRoleCannotWrite(t *testing.T) {
	tg := dbtest.Require(t)
	pool := dbtest.Pool(t, tg, "SBS_TEST_READONLY_DATABASE_URL", dbtest.RoleReadonly)
	var ro string
	if err := pool.QueryRow(ctx(t), "SHOW default_transaction_read_only").Scan(&ro); err != nil || ro != "on" {
		t.Fatalf("default_transaction_read_only = %q, %v; want on", ro, err)
	}
	assertRefused(t, pool, "DELETE FROM sbs_meta.goose_db_version")
	assertRefused(t, pool, "CREATE TABLE platform.dbtest_probe (id int)")
}

// assertRefused runs stmt in a transaction that is always rolled back and
// requires PostgreSQL to refuse it for lack of privilege (42501), a read-only
// transaction (25006) or a missing schema the role may not see (3F000).
func assertRefused(t *testing.T, pool *pgxpool.Pool, stmt string) {
	t.Helper()
	c := ctx(t)
	tx, err := pool.Begin(c)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(c) }()
	_, err = tx.Exec(c, stmt)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("%q was not refused (err %v)", stmt, err)
	}
	switch pgErr.Code {
	case "42501", "25006", "3F000":
	default:
		t.Fatalf("%q failed with %s %s, want a privilege refusal", stmt, pgErr.Code, pgErr.Message)
	}
}
