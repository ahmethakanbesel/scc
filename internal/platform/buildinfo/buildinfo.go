// Package buildinfo reports which commit a binary was built from.
package buildinfo

import (
	"runtime"
	"runtime/debug"
)

// Set at build time with -ldflags "-X <module>/internal/platform/buildinfo.commit=<sha> ...".
var (
	commit  = ""
	builtAt = ""
)

// Info describes the running binary.
type Info struct {
	Service   string `json:"service"`
	Commit    string `json:"commit"`
	BuiltAt   string `json:"built_at,omitempty"`
	GoVersion string `json:"go_version"`
	Modified  bool   `json:"modified,omitempty"`
}

// Get returns the build information of the running binary. Values set with -ldflags win; otherwise the
// VCS information recorded by the Go toolchain is used.
func Get(service string) Info {
	info := Info{Service: service, Commit: commit, BuiltAt: builtAt, GoVersion: runtime.Version()}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				if info.Commit == "" {
					info.Commit = s.Value
				}
			case "vcs.time":
				if info.BuiltAt == "" {
					info.BuiltAt = s.Value
				}
			case "vcs.modified":
				info.Modified = s.Value == "true"
			}
		}
	}
	if info.Commit == "" {
		info.Commit = "unknown"
	}
	return info
}

// Short returns the first 12 characters of the commit, the form used in image tags.
func (i Info) Short() string {
	if len(i.Commit) > 12 {
		return i.Commit[:12]
	}
	return i.Commit
}
