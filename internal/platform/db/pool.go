package db

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tonyifeosame/sbs-backend/internal/platform/config"
	"github.com/tonyifeosame/sbs-backend/internal/platform/db/dbgen"
)

// Open creates the pool, verifies connectivity and runs the guard. The pool is
// closed again if the guard fails, so a misdirected service never runs.
func Open(ctx context.Context, c config.DBConfig) (*pgxpool.Pool, error) {
	pcfg, err := pgxpool.ParseConfig(c.URL.Reveal())
	if err != nil {
		return nil, errors.New("invalid SBS_DATABASE_URL") // never echo the DSN
	}
	pcfg.MaxConns = c.MaxConns
	pcfg.MaxConnIdleTime = 5 * time.Minute
	pcfg.ConnConfig.Tracer = otelpgx.NewTracer() // query parameters are never recorded in spans
	pcfg.ConnConfig.RuntimeParams["application_name"] = "surebetslips"

	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return nil, fmt.Errorf("create database pool: %w", err)
	}
	gctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := Guard(gctx, dbgen.New(pool), ExpectedFromConfig(c)); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

// Probe returns a readiness probe: the database must answer and be migrated
// to at least minVersion (the latest migration embedded in the binary).
func Probe(q dbgen.Querier, minVersion int64) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		v, err := q.MigrationVersion(ctx)
		if err != nil {
			return fmt.Errorf("read migration version: %w", err)
		}
		if v < minVersion {
			return fmt.Errorf("database at migration %d, binary requires %d", v, minVersion)
		}
		return nil
	}
}
