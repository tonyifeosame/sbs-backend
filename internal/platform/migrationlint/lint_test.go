package migrationlint

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/tonyifeosame/sbs-backend/migrations"
)

const good = "-- +goose Up\nSET LOCAL lock_timeout = '3s';\nCREATE SCHEMA IF NOT EXISTS platform;\n-- +goose Down\nSELECT 1;\n"

func files(m map[string]string) fstest.MapFS {
	fsys := fstest.MapFS{}
	for k, v := range m {
		fsys[k] = &fstest.MapFile{Data: []byte(v)}
	}
	return fsys
}

func TestEmbeddedMigrationsAreValid(t *testing.T) {
	if f := Validate(migrations.FS, ApprovedPhase); len(f) > 0 {
		t.Fatalf("embedded migrations invalid: %v", f)
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  string // substring of a finding; "" = valid
	}{
		{"valid", map[string]string{"00001_p0_foundation.sql": good}, ""},
		{"bad name", map[string]string{"1_init.sql": good}, "name must match"},
		{"upper case name", map[string]string{"00001_p0_Init.sql": good}, "name must match"},
		{"gap in versions", map[string]string{"00001_p0_a.sql": good, "00003_p0_b.sql": good}, "contiguous"},
		{"phase above approved", map[string]string{"00001_p1_a.sql": good}, "above the approved phase"},
		{"missing up annotation", map[string]string{"00001_p0_a.sql": "SET lock_timeout='1s';"}, "goose Up"},
		{"missing lock timeout", map[string]string{"00001_p0_a.sql": "-- +goose Up\nCREATE SCHEMA x;\n"}, "lock_timeout"},
		{"lock timeout only in down", map[string]string{"00001_p0_a.sql": "-- +goose Up\nCREATE SCHEMA x;\n-- +goose Down\nSET lock_timeout='1s';\n"}, "lock_timeout"},
		{"drop schema", map[string]string{"00001_p0_a.sql": good + "DROP SCHEMA public CASCADE;\n"}, "DROP SCHEMA"},
		{"drop schema mixed case", map[string]string{"00001_p0_a.sql": good + "drop   Schema x;\n"}, "DROP SCHEMA"},
		{"drop database", map[string]string{"00001_p0_a.sql": good + "DROP DATABASE other;\n"}, "databases"},
		{"alter system", map[string]string{"00001_p0_a.sql": good + "ALTER SYSTEM SET x = 1;\n"}, "ALTER SYSTEM"},
		{"reassign owned", map[string]string{"00001_p0_a.sql": good + "REASSIGN OWNED BY a TO b;\n"}, "OWNED"},
		{"create role", map[string]string{"00001_p0_a.sql": good + "CREATE ROLE x;\n"}, "role management"},
		{"copy program", map[string]string{"00001_p0_a.sql": good + "COPY t FROM PROGRAM 'id';\n"}, "PROGRAM"},
		{"inside a function body", map[string]string{"00001_p0_a.sql": good + "DO $$ BEGIN EXECUTE 'x'; DROP SCHEMA y; END $$;\n"}, "DROP SCHEMA"},
		{"create table in rd0", map[string]string{"00001_p0_a.sql": good + "CREATE TABLE platform.t (id int);\n"}, "no tables"},
		{"concurrently in a transaction", map[string]string{"00001_p0_a.sql": good + "CREATE INDEX CONCURRENTLY i ON t (c);\n"}, "NO TRANSACTION"},
		{"forbidden text inside a comment is fine", map[string]string{"00001_p0_a.sql": good + "-- never DROP SCHEMA here\n/* nor CREATE TABLE */\n"}, ""},
		{"forbidden text inside a string is still flagged", map[string]string{"00001_p0_a.sql": good + "SELECT 'DROP SCHEMA x';\n"}, "DROP SCHEMA"},
		{"empty directory", map[string]string{}, "no migrations"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			findings := Validate(files(tt.files), ApprovedPhase)
			if tt.want == "" {
				if len(findings) > 0 {
					t.Fatalf("want valid, got %v", findings)
				}
				return
			}
			for _, f := range findings {
				if strings.Contains(f.String(), tt.want) {
					return
				}
			}
			t.Fatalf("want a finding containing %q, got %v", tt.want, findings)
		})
	}
}

func TestConcurrentlyAllowedWithoutTransaction(t *testing.T) {
	sql := "-- +goose NO TRANSACTION\n-- +goose Up\nSET lock_timeout = '3s';\nCREATE INDEX CONCURRENTLY i ON x.t (c);\n"
	f := Validate(files(map[string]string{"00001_p0_a.sql": sql}), Phase{Code: "p0", Round: 1})
	if len(f) > 0 {
		t.Fatalf("unexpected findings %v", f)
	}
}

func TestCreateTableAllowedAfterRd0(t *testing.T) {
	f := Validate(files(map[string]string{"00001_p0_a.sql": good + "CREATE TABLE identity.users (id int);\n"}), Phase{Code: "p0", Round: 1})
	if len(f) > 0 {
		t.Fatalf("unexpected findings %v", f)
	}
}

func TestFindingLineNumbers(t *testing.T) {
	f := Validate(files(map[string]string{"00001_p0_a.sql": good + "\n\nALTER SYSTEM SET x=1;\n"}), ApprovedPhase)
	if len(f) != 1 || f[0].Line != 8 {
		t.Fatalf("want one finding on line 8, got %v", f)
	}
}
