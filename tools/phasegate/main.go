// Command phasegate fails CI when the repository goes beyond the approved
// phase (plan §8, Readiness §8.2): migrations above ApprovedPhase, tables in
// Rd 0, or product modules before Rd 1.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/tonyifeosame/sbs-backend/internal/platform/migrationlint"
)

// allowedInternal lists the top-level internal/ packages allowed in the
// approved round. Rd 1 adds product modules (identity, ...) with its approval.
var allowedInternal = map[string]bool{"platform": true}

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	problems := check(root)
	for _, p := range problems {
		fmt.Fprintln(os.Stderr, "phasegate:", p)
	}
	if len(problems) > 0 {
		os.Exit(1)
	}
	fmt.Printf("phasegate: ok (approved phase %s)\n", migrationlint.ApprovedPhase)
}

func check(root string) []string {
	var problems []string
	for _, f := range migrationlint.Validate(os.DirFS(filepath.Join(root, "migrations")), migrationlint.ApprovedPhase) {
		problems = append(problems, "migrations/"+f.String())
	}
	entries, err := os.ReadDir(filepath.Join(root, "internal"))
	if err != nil {
		return append(problems, err.Error())
	}
	var extra []string
	for _, e := range entries {
		if e.IsDir() && !allowedInternal[e.Name()] {
			extra = append(extra, e.Name())
		}
	}
	sort.Strings(extra)
	for _, name := range extra {
		problems = append(problems, fmt.Sprintf("internal/%s: product modules are not approved in %s", name, migrationlint.ApprovedPhase))
	}
	return problems
}
