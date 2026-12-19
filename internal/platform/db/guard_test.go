package db

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/tonyifeosame/sbs-backend/internal/platform/db/dbgen"
)

type fakeIdentity struct {
	row dbgen.DatabaseIdentityRow
	err error
}

func (f fakeIdentity) DatabaseIdentity(context.Context) (dbgen.DatabaseIdentityRow, error) {
	return f.row, f.err
}

const marker = "sbs-marker:5b7c1f0e-0000-4000-8000-000000000001"

var want = Expected{Database: "surebetslips", Role: "sbs_app", Marker: marker}

func good() dbgen.DatabaseIdentityRow {
	return dbgen.DatabaseIdentityRow{DatabaseName: "surebetslips", RoleName: "sbs_app", Marker: marker}
}

func TestGuard(t *testing.T) {
	tests := []struct {
		name    string
		row     func(r *dbgen.DatabaseIdentityRow)
		err     error
		want    Expected
		wantErr string
	}{
		{name: "match", row: func(*dbgen.DatabaseIdentityRow) {}},
		{name: "wrong database", row: func(r *dbgen.DatabaseIdentityRow) { r.DatabaseName = "postgres" }, wantErr: `connected to database "postgres"`},
		{name: "legacy project database", row: func(r *dbgen.DatabaseIdentityRow) { r.DatabaseName = "sbs"; r.Marker = "" }, wantErr: "marker does not match"},
		{name: "wrong role", row: func(r *dbgen.DatabaseIdentityRow) { r.RoleName = "sbs_migrator" }, wantErr: `role "sbs_migrator"`},
		{name: "superuser", row: func(r *dbgen.DatabaseIdentityRow) { r.IsSuperuser = true }, wantErr: "superuser"},
		{name: "marker missing", row: func(r *dbgen.DatabaseIdentityRow) { r.Marker = "" }, wantErr: "marker does not match"},
		{name: "marker different", row: func(r *dbgen.DatabaseIdentityRow) { r.Marker = "sbs-marker:other" }, wantErr: "marker does not match"},
		{name: "connection error fails closed", row: func(*dbgen.DatabaseIdentityRow) {}, err: errors.New("dial tcp: refused"), wantErr: "cannot read database identity"},
		{name: "unconfigured marker", row: func(*dbgen.DatabaseIdentityRow) {}, want: Expected{Database: "surebetslips", Role: "sbs_app", Marker: "x"}, wantErr: "must all be configured"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			row := good()
			tt.row(&row)
			w := want
			if tt.want != (Expected{}) {
				w = tt.want
			}
			err := Guard(context.Background(), fakeIdentity{row: row, err: tt.err}, w)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error %v", err)
				}
				return
			}
			if !errors.Is(err, ErrGuard) || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("want ErrGuard containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestGuardNeverEchoesMarker(t *testing.T) {
	row := good()
	row.Marker = "sbs-marker:attacker-visible"
	err := Guard(context.Background(), fakeIdentity{row: row}, want)
	if err == nil || strings.Contains(err.Error(), marker) || strings.Contains(err.Error(), "attacker-visible") {
		t.Fatalf("markers must not appear in errors: %v", err)
	}
}

type fakeVersion struct {
	dbgen.Querier
	v   int64
	err error
}

func (f fakeVersion) MigrationVersion(context.Context) (int64, error) { return f.v, f.err }

func TestProbe(t *testing.T) {
	ctx := context.Background()
	if err := Probe(fakeVersion{v: 1}, 1)(ctx); err != nil {
		t.Fatal(err)
	}
	if err := Probe(fakeVersion{v: 0}, 1)(ctx); err == nil {
		t.Fatal("unmigrated database must not be ready")
	}
	if err := Probe(fakeVersion{err: errors.New("x")}, 1)(ctx); err == nil {
		t.Fatal("query error must not be ready")
	}
}
