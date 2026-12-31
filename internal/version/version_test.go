package version

import (
	"strings"
	"testing"
)

func TestGet(t *testing.T) {
	info := Get()
	if info.Name != ProductName {
		t.Errorf("Name = %q, want %q", info.Name, ProductName)
	}
	if info.Version == "" {
		t.Error("Version is empty")
	}
	if info.GoVersion == "" || !strings.HasPrefix(info.GoVersion, "go1.") {
		t.Errorf("GoVersion = %q, want go1.x", info.GoVersion)
	}
	if info.PocketBaseVersion != PocketBasePinnedVersion {
		t.Errorf("PocketBaseVersion = %q, want %q", info.PocketBaseVersion, PocketBasePinnedVersion)
	}
}

func TestStringContainsAllFields(t *testing.T) {
	got := String()
	for _, want := range []string{"agenrail ", "commit:", "build_date:", "go:", "pocketbase:"} {
		if !strings.Contains(got, want) {
			t.Errorf("String() = %q, missing %q", got, want)
		}
	}
}
