// Command sqlguard scans every .sql file in the repository for statements that
// must never be committed (DROP SCHEMA, DROP DATABASE, role changes, ALTER
// SYSTEM, ...). Two files are allowlisted, each with its reason: the
// quarantined legacy schema (evidence renamed so it cannot be run, Task 0.2)
// and the reviewed database bootstrap (run by an operator under AP-6).
package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/tonyifeosame/sbs-backend/internal/platform/migrationlint"
)

// allowlist holds repository-relative paths (forward slashes) that may contain
// forbidden statements. Every entry needs a reason.
var allowlist = map[string]string{
	"docs/legacy/2025-11/schema.legacy-DO-NOT-RUN.sql.txt": "quarantined legacy evidence; never executed",
	"deploy/db/bootstrap/bootstrap.sql":                    "reviewed bootstrap: creates roles and the database; run manually under AP-6 only",
}

var skipDirs = map[string]bool{".git": true, "node_modules": true, "testdata": true, "bin": true, "dist": true}

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	findings, scanned, err := scan(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "sqlguard:", err)
		os.Exit(2)
	}
	for _, f := range findings {
		fmt.Fprintln(os.Stderr, "sqlguard:", f)
	}
	if len(findings) > 0 {
		os.Exit(1)
	}
	fmt.Printf("sqlguard: ok (%d SQL file(s) scanned)\n", scanned)
}

// isSQL matches .sql files and disguised SQL such as *.sql.txt.
func isSQL(name string) bool {
	n := strings.ToLower(name)
	return strings.HasSuffix(n, ".sql") || strings.Contains(n, ".sql.")
}

func scan(root string) ([]migrationlint.Finding, int, error) {
	var findings []migrationlint.Finding
	scanned := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !isSQL(d.Name()) {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if _, ok := allowlist[rel]; ok {
			return nil
		}
		data, err := os.ReadFile(path) //nolint:gosec // repository files found by WalkDir; read-only scan
		if err != nil {
			return err
		}
		scanned++
		findings = append(findings, migrationlint.Forbidden(rel, string(data))...)
		return nil
	})
	return findings, scanned, err
}
