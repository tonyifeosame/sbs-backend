package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const ok = "-- +goose Up\nSET LOCAL lock_timeout = '3s';\nCREATE SCHEMA platform;\n"

func TestRepositoryPassesPhaseGate(t *testing.T) {
	if p := check("../.."); len(p) > 0 {
		t.Fatalf("repository fails its own phase gate: %v", p)
	}
}

func TestPhaseGateFailures(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "migrations", "00001_p0_a.sql"), ok)
	write(t, filepath.Join(dir, "migrations", "00002_p1_feed.sql"), ok)
	write(t, filepath.Join(dir, "migrations", "00003_p0_t.sql"), ok+"CREATE TABLE x.t (id int);\n")
	write(t, filepath.Join(dir, "internal", "platform", "x.go"), "package x")
	write(t, filepath.Join(dir, "internal", "identity", "x.go"), "package x")
	got := strings.Join(check(dir), "\n")
	for _, want := range []string{"above the approved phase", "no tables", "internal/identity"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}
