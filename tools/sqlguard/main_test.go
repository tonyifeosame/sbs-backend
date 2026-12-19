package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRepositoryIsClean(t *testing.T) {
	findings, scanned, err := scan("../..")
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) > 0 {
		t.Fatalf("forbidden SQL in repository: %v", findings)
	}
	if scanned == 0 {
		t.Fatal("expected to scan at least the migrations")
	}
}

func TestDetectsForbiddenSQL(t *testing.T) {
	dir := t.TempDir()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "deploy"), 0o755))
	must(os.WriteFile(filepath.Join(dir, "deploy", "x.sql"), []byte("DROP SCHEMA public CASCADE;"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "old.sql.txt"), []byte("drop database sbs;"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "ok.sql"), []byte("-- DROP SCHEMA in a comment only\nSELECT 1;"), 0o644))
	findings, scanned, err := scan(dir)
	must(err)
	if scanned != 3 || len(findings) != 2 {
		t.Fatalf("scanned=%d findings=%v", scanned, findings)
	}
}

func TestLegacySchemaIsAllowlistedAndExists(t *testing.T) {
	for path := range allowlist {
		if _, err := os.Stat(filepath.Join("../..", filepath.FromSlash(path))); err != nil {
			t.Fatalf("allowlisted file %s must exist (remove stale entries): %v", path, err)
		}
	}
}
