package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Aparnap2/agenrail/internal/version"
)

func TestRunVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"version"}, &stdout, &stderr, nil)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), version.ProductName) {
		t.Errorf("version output = %q, want product name", stdout.String())
	}
	if !strings.Contains(stdout.String(), version.PocketBasePinnedVersion) {
		t.Errorf("version output = %q, want PocketBase version", stdout.String())
	}
}

func TestRunHelpAndUnknown(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		wantCode int
		wantOut  string
	}{
		{name: "no args", args: nil, wantCode: 2, wantOut: "Usage:"},
		{name: "help", args: []string{"--help"}, wantCode: 0, wantOut: "Usage:"},
		{name: "unknown", args: []string{"bogus"}, wantCode: 2, wantOut: "unknown command"},
		{name: "serve extra args", args: []string{"serve", "--dir", "/tmp/x"}, wantCode: 2, wantOut: "unexpected arguments"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(tc.args, &stdout, &stderr, nil)
			if code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d", code, tc.wantCode)
			}
			combined := stdout.String() + stderr.String()
			if !strings.Contains(combined, tc.wantOut) {
				t.Errorf("output = %q, want substring %q", combined, tc.wantOut)
			}
		})
	}
}

func TestRunServeRejectsInvalidConfig(t *testing.T) {
	var stdout, stderr bytes.Buffer
	lookup := func(key string) string {
		if key == "AGENRAIL_LISTEN_ADDR" {
			return "not-an-address"
		}
		return ""
	}
	code := run([]string{"serve"}, &stdout, &stderr, lookup)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "AGENRAIL_LISTEN_ADDR") {
		t.Errorf("stderr = %q, want variable name", stderr.String())
	}
}
