// Package version exposes build and dependency metadata for the Agenrail binary.
package version

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
)

const (
	// ProductName is the canonical product binary name.
	ProductName = "agenrail"
	// PocketBasePinnedVersion is the approved PocketBase dependency (ADR-0001).
	PocketBasePinnedVersion = "v0.40.6"
)

// Build metadata, overridden via -ldflags at release time.
var (
	Version   = "dev"
	Commit    = "unknown"
	BuildDate = "unknown"
)

// Info is the safe-to-expose version payload.
type Info struct {
	Name              string `json:"name"`
	Version           string `json:"version"`
	Commit            string `json:"commit"`
	BuildDate         string `json:"build_date"`
	GoVersion         string `json:"go_version"`
	PocketBaseVersion string `json:"pocketbase_version"`
}

// Get returns the current build and dependency metadata.
func Get() Info {
	return Info{
		Name:              ProductName,
		Version:           Version,
		Commit:            Commit,
		BuildDate:         BuildDate,
		GoVersion:         runtime.Version(),
		PocketBaseVersion: pocketBaseVersion(),
	}
}

// String returns a stable human-readable multi-line version report.
func String() string {
	info := Get()
	return fmt.Sprintf("%s %s\ncommit: %s\nbuild_date: %s\ngo: %s\npocketbase: %s",
		info.Name, info.Version, info.Commit, info.BuildDate, info.GoVersion, info.PocketBaseVersion)
}

func pocketBaseVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return PocketBasePinnedVersion
	}
	const modulePath = "github.com/pocketbase/pocketbase"
	for _, dep := range info.Deps {
		if dep.Path != modulePath {
			continue
		}
		if dep.Replace != nil && dep.Replace.Version != "" {
			return dep.Replace.Version
		}
		if dep.Version != "" && !strings.HasPrefix(dep.Version, "(") {
			return dep.Version
		}
	}
	return PocketBasePinnedVersion
}
