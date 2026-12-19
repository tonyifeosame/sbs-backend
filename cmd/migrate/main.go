// Command migrate validates and applies database migrations (v3 §13).
//
//	migrate validate             offline checks; no database connection
//	migrate guard                verify the target database identity only
//	migrate status               show applied and pending migrations
//	migrate up [-confirm-host H] apply goose migrations, then River's
//	migrate down-one             roll back one migration (SBS_ENV=local or ci,
//	                             loopback host only: disposable databases)
//
// Every command except validate connects with SBS_MIGRATE_DATABASE_URL as
// sbs_migrator and runs the wrong-database guard first. It never creates
// databases or roles: that is the reviewed bootstrap (deploy/db/bootstrap).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	"github.com/tonyifeosame/sbs-backend/internal/platform/app"
	"github.com/tonyifeosame/sbs-backend/internal/platform/config"
	"github.com/tonyifeosame/sbs-backend/internal/platform/db"
	"github.com/tonyifeosame/sbs-backend/internal/platform/db/dbgen"
	"github.com/tonyifeosame/sbs-backend/internal/platform/jobs"
	"github.com/tonyifeosame/sbs-backend/internal/platform/migrationlint"
	"github.com/tonyifeosame/sbs-backend/migrations"
)

// VersionTable is where goose records applied migrations. The sbs_meta schema
// is created by the bootstrap, owned by sbs_migrator.
const VersionTable = "sbs_meta.goose_db_version"

func main() {
	ctx, stop := app.SignalContext()
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		stop()
		app.Exit("migrate", err)
	}
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: migrate validate | guard | status | up [-confirm-host HOST] | down-one")
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		usage(out)
		return errors.New("missing command")
	}
	cmd, rest := args[0], args[1:]
	if cmd == "validate" {
		return validate(out)
	}
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(out)
	confirmHost := fs.String("confirm-host", "", "required for up against a non-loopback host: the exact database host")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	switch cmd {
	case "guard", "status", "up", "down-one":
	default:
		usage(out)
		return fmt.Errorf("unknown command %q", cmd)
	}

	cfg, err := config.LoadFromEnvironment()
	if err != nil {
		return err
	}
	if !cfg.Migrate.URL.IsSet() {
		return errors.New("SBS_MIGRATE_DATABASE_URL is required")
	}
	host, err := dsnHost(cfg.Migrate.URL.Reveal())
	if err != nil {
		return err
	}
	if err := checkSafety(cmd, cfg.Env, host, *confirmHost); err != nil {
		return err
	}
	if f := migrationlint.Validate(migrations.FS, migrationlint.ApprovedPhase); len(f) > 0 {
		return fmt.Errorf("embedded migrations fail validation (%d findings); run 'migrate validate'", len(f))
	}

	pool, err := pgxpool.New(ctx, cfg.Migrate.URL.Reveal())
	if err != nil {
		return errors.New("invalid SBS_MIGRATE_DATABASE_URL")
	}
	defer pool.Close()
	want := db.Expected{Database: cfg.DB.Name, Role: cfg.Migrate.ExpectedRole, Marker: cfg.DB.Marker}
	if err := db.Guard(ctx, dbgen.New(pool), want); err != nil {
		return err
	}
	fmt.Fprintf(out, "guard ok: database %q, role %q, host %s\n", want.Database, want.Role, host)
	if cmd == "guard" {
		return nil
	}

	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS, goose.WithTableName(VersionTable))
	if err != nil {
		return fmt.Errorf("goose: %w", err)
	}

	switch cmd {
	case "status":
		statuses, err := provider.Status(ctx)
		if err != nil {
			return fmt.Errorf("status: %w", err)
		}
		for _, s := range statuses {
			fmt.Fprintf(out, "%-8s %s\n", s.State, s.Source.Path)
		}
		return nil
	case "up":
		results, err := provider.Up(ctx)
		for _, r := range results {
			fmt.Fprintf(out, "applied %s (%s)\n", r.Source.Path, r.Duration)
		}
		if err != nil {
			return fmt.Errorf("goose up: %w", err)
		}
		migrator, err := rivermigrate.New(riverpgxv5.New(pool), &rivermigrate.Config{Schema: jobs.Schema})
		if err != nil {
			return fmt.Errorf("river migrator: %w", err)
		}
		res, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil)
		if err != nil {
			return fmt.Errorf("river migrate up: %w", err)
		}
		fmt.Fprintf(out, "river: %d migration(s) applied in schema %q\n", len(res.Versions), jobs.Schema)
		return nil
	case "down-one":
		r, err := provider.Down(ctx)
		if err != nil {
			return fmt.Errorf("goose down: %w", err)
		}
		fmt.Fprintf(out, "rolled back %s\n", r.Source.Path)
		return nil
	}
	return nil
}

func validate(out io.Writer) error {
	findings := migrationlint.Validate(migrations.FS, migrationlint.ApprovedPhase)
	for _, f := range findings {
		fmt.Fprintln(out, f)
	}
	if len(findings) > 0 {
		return fmt.Errorf("%d migration finding(s)", len(findings))
	}
	latest, err := migrations.LatestVersion()
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "migrations valid: latest version %05d, approved phase %s\n", latest, migrationlint.ApprovedPhase)
	return nil
}

// dsnHost returns the single host SBS_MIGRATE_DATABASE_URL connects to; see
// db.SingleHost for what it refuses.
func dsnHost(dsn string) (string, error) {
	h, err := db.SingleHost(dsn)
	if err != nil {
		return "", fmt.Errorf("SBS_MIGRATE_DATABASE_URL %w", err)
	}
	return h, nil
}

// checkSafety enforces Readiness §8.3. down-one runs only against disposable
// databases: SBS_ENV local (a developer's container) or ci (the CI job's
// service container), and only on a loopback host. Staging and production are
// always refused, whatever the host. up against a non-loopback host needs the
// host typed again. Every command also passes the wrong-database guard
// (name, role, marker, not superuser) before it touches anything.
func checkSafety(cmd string, env config.Env, host, confirmHost string) error {
	switch cmd {
	case "down-one":
		disposable := env == config.EnvLocal || env == config.EnvCI
		if !disposable || !db.IsLoopback(host) {
			return fmt.Errorf("down-one is allowed only with SBS_ENV=local or ci against a loopback host (got env %q, host %q)", env, host)
		}
	case "up":
		if !db.IsLoopback(host) && confirmHost != host {
			return fmt.Errorf("refusing to migrate non-loopback host %q without -confirm-host %s", host, host)
		}
	}
	return nil
}
