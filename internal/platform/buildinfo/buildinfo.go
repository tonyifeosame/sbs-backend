// Package buildinfo exposes the binary's version and commit. Release builds set
// them with -ldflags "-X .../buildinfo.Version=v1.2.3 -X .../buildinfo.Commit=abc";
// otherwise the commit falls back to the VCS stamp embedded by the Go toolchain.
package buildinfo

import "runtime/debug"

var (
	// Version is the release version, set at link time.
	Version = "dev"
	// Commit is the source commit, set at link time.
	Commit = ""
)

// Get returns the version and a short commit identifier.
func Get() (version, commit string) {
	commit = Commit
	if commit == "" {
		commit = "unknown"
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, s := range info.Settings {
				if s.Key == "vcs.revision" && s.Value != "" {
					commit = s.Value
				}
			}
		}
	}
	if len(commit) > 12 {
		commit = commit[:12]
	}
	return Version, commit
}
