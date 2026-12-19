package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const mod = "example.com/sbs"

func write(t *testing.T, root, rel, imports string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Base(filepath.Dir(p))
	src := "package " + strings.ReplaceAll(pkg, "-", "") + "\n\nimport (\n" + imports + ")\n"
	if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCheck(t *testing.T) {
	root := t.TempDir()
	// Allowed.
	write(t, root, "internal/platform/db/pool.go", "\t\"fmt\"\n\t\""+mod+"/internal/platform/config\"\n")
	write(t, root, "internal/social/service.go", "\t\""+mod+"/internal/identity\"\n\t\""+mod+"/internal/platform/db\"\n\t\""+mod+"/internal/social/queries\"\n")
	write(t, root, "cmd/api/main.go", "\t\""+mod+"/cmd/internalhelpers\"\n\t\""+mod+"/internal/identity/handler\"\n")
	write(t, root, "internal/identity/testdata/x.go", "\t\""+mod+"/internal/social/repository\"\n") // testdata is skipped
	// Forbidden.
	write(t, root, "internal/platform/httpserver/auth.go", "\t\""+mod+"/internal/identity\"\n")
	write(t, root, "internal/betting/service.go", "\t\""+mod+"/internal/identity/repository\"\n")
	write(t, root, "internal/betting/service_test.go", "\t\""+mod+"/internal/sports/handler\"\n")
	write(t, root, "internal/stats/x.go", "\t\""+mod+"/cmd/api\"\n")
	write(t, root, "tools/gen/main.go", "\t\""+mod+"/cmd/migrate\"\n")

	findings, files, err := Check(root, mod)
	if err != nil {
		t.Fatal(err)
	}
	if files != 8 {
		t.Fatalf("checked %d files, want 8 (testdata skipped)", files)
	}
	got := make([]string, 0, len(findings))
	for _, f := range findings {
		got = append(got, f.File+" -> "+f.Import)
	}
	want := []string{
		"internal/betting/service.go -> " + mod + "/internal/identity/repository",
		"internal/betting/service_test.go -> " + mod + "/internal/sports/handler",
		"internal/platform/httpserver/auth.go -> " + mod + "/internal/identity",
		"internal/stats/x.go -> " + mod + "/cmd/api",
		"tools/gen/main.go -> " + mod + "/cmd/migrate",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("findings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestRepositoryIsClean(t *testing.T) {
	findings, files, err := Check("../..", "github.com/tonyifeosame/sbs-backend")
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 {
		t.Fatal("no Go files found")
	}
	for _, f := range findings {
		t.Error(f)
	}
}

func TestModulePath(t *testing.T) {
	got, err := modulePath("../../go.mod")
	if err != nil || got != "github.com/tonyifeosame/sbs-backend" {
		t.Fatalf("modulePath = %q, %v", got, err)
	}
}
