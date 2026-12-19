// Command modboundary enforces the backend's import boundaries (v3 §14.1 rule
// 3; plan Task 0.3) on every .go file, tests included:
//
//  1. internal/platform/... never imports internal/<module>/... (any module
//     other than platform). depguard checks this too; this tool also covers it
//     so `task guards` needs no linter installed.
//  2. A module, internal/<a>/..., may import another module internal/<b> only
//     through its root package (api.go: service interface and DTOs), never
//     internal/<b>/<anything> (repository, handler, generated code).
//  3. Nothing outside cmd/ imports cmd/... .
//
// It parses import declarations only, so it runs without building anything.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

var skipDirs = map[string]bool{".git": true, "node_modules": true, "testdata": true, "bin": true, "vendor": true}

// Finding is one forbidden import.
type Finding struct {
	File   string // repository-relative, forward slashes
	Line   int
	Import string
	Reason string
}

func (f Finding) String() string {
	return fmt.Sprintf("%s:%d: imports %s: %s", f.File, f.Line, f.Import, f.Reason)
}

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	mod, err := modulePath(filepath.Join(root, "go.mod"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "modboundary:", err)
		os.Exit(2)
	}
	findings, files, err := Check(root, mod)
	if err != nil {
		fmt.Fprintln(os.Stderr, "modboundary:", err)
		os.Exit(2)
	}
	for _, f := range findings {
		fmt.Fprintln(os.Stderr, "modboundary:", f)
	}
	if len(findings) > 0 {
		os.Exit(1)
	}
	fmt.Printf("modboundary: ok (%d Go file(s) checked)\n", files)
}

// modulePath reads the module line of go.mod.
func modulePath(goMod string) (string, error) {
	f, err := os.Open(goMod) //nolint:gosec // path is the repository's go.mod
	if err != nil {
		return "", err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "module "); ok {
			return strings.TrimSpace(rest), nil
		}
	}
	return "", errors.New("go.mod has no module line")
}

// Check walks root and returns every boundary violation.
func Check(root, mod string) ([]Finding, int, error) {
	var findings []Finding
	files := 0
	fset := token.NewFileSet()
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
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		af, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		files++
		for _, spec := range af.Imports {
			imp, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return fmt.Errorf("%s: bad import %s", rel, spec.Path.Value)
			}
			if reason := violation(rel, imp, mod); reason != "" {
				findings = append(findings, Finding{File: rel, Line: fset.Position(spec.Pos()).Line, Import: imp, Reason: reason})
			}
		}
		return nil
	})
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		return findings[i].Line < findings[j].Line
	})
	return findings, files, err
}

// violation returns why file (repository-relative) may not import imp, or "".
func violation(file, imp, mod string) string {
	rest, ok := strings.CutPrefix(imp, mod+"/")
	if !ok {
		return "" // standard library or third party
	}
	if (rest == "cmd" || strings.HasPrefix(rest, "cmd/")) && !strings.HasPrefix(file, "cmd/") {
		return "only commands may import cmd/..."
	}
	target, targetSub, ok := moduleOf(rest)
	if !ok || target == "platform" {
		return ""
	}
	src, _, inInternal := moduleOf(file)
	if !inInternal || src == target {
		return ""
	}
	if src == "platform" {
		return "internal/platform must not depend on product modules"
	}
	if targetSub != "" {
		return fmt.Sprintf("module %s may use module %s only through its root package internal/%s (its api.go), never internal/%s/%s",
			src, target, target, target, targetSub)
	}
	return ""
}

// moduleOf splits "internal/<m>/<sub...>" (an import path tail or a file
// path) into the module name and the rest. ok is false outside internal/.
// For a file path, the file name itself counts as part of the rest.
func moduleOf(p string) (module, sub string, ok bool) {
	tail, found := strings.CutPrefix(p, "internal/")
	if !found || tail == "" {
		return "", "", false
	}
	module, sub, _ = strings.Cut(tail, "/")
	return module, sub, true
}
