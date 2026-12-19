// Package migrations embeds the goose SQL migrations so that cmd/migrate can
// apply them without reading the filesystem. Go's embed cannot reach parent
// directories, so the FS is declared next to the files.
package migrations

import (
	"embed"
	"fmt"
	"io/fs"
	"regexp"
	"strconv"
)

// FS holds every migration file.
//
//go:embed *.sql
var FS embed.FS

var versionPattern = regexp.MustCompile(`^(\d{5})_p[012]_[a-z0-9_]+\.sql$`)

// LatestVersion returns the highest migration version embedded in the binary.
// Readiness requires the database to be at least at this version.
func LatestVersion() (int64, error) {
	entries, err := fs.ReadDir(FS, ".")
	if err != nil {
		return 0, err
	}
	var latest int64
	for _, e := range entries {
		m := versionPattern.FindStringSubmatch(e.Name())
		if m == nil {
			return 0, fmt.Errorf("unexpected migration file name %q", e.Name())
		}
		v, _ := strconv.ParseInt(m[1], 10, 64)
		latest = max(latest, v)
	}
	return latest, nil
}
