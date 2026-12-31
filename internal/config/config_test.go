package config

import (
	"log/slog"
	"strings"
	"testing"
)

func mapLookup(values map[string]string) LookupFunc {
	return func(key string) string {
		return values[key]
	}
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(mapLookup(nil))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.DataDir != DefaultDataDir {
		t.Errorf("DataDir = %q, want %q", cfg.DataDir, DefaultDataDir)
	}
	if cfg.ListenAddr != DefaultListenAddr {
		t.Errorf("ListenAddr = %q, want %q", cfg.ListenAddr, DefaultListenAddr)
	}
	if cfg.LogLevel != DefaultLogLevel {
		t.Errorf("LogLevel = %q, want %q", cfg.LogLevel, DefaultLogLevel)
	}
}

func TestLoadOverridesAndTrims(t *testing.T) {
	cfg, err := Load(mapLookup(map[string]string{
		EnvDataDir:    "  /var/lib/agenrail  ",
		EnvListenAddr: " 0.0.0.0:9090 ",
		EnvLogLevel:   " DEBUG ",
	}))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.DataDir != "/var/lib/agenrail" {
		t.Errorf("DataDir = %q", cfg.DataDir)
	}
	if cfg.ListenAddr != "0.0.0.0:9090" {
		t.Errorf("ListenAddr = %q", cfg.ListenAddr)
	}
	if cfg.LogLevel != "debug" {
		t.Errorf("LogLevel = %q, want debug", cfg.LogLevel)
	}
	if got := cfg.SlogLevel(); got != slog.LevelDebug {
		t.Errorf("SlogLevel() = %v, want %v", got, slog.LevelDebug)
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	cases := []struct {
		name   string
		key    string
		value  string
		errSub string
	}{
		{name: "listen missing port", key: EnvListenAddr, value: "127.0.0.1", errSub: EnvListenAddr},
		{name: "listen bad port", key: EnvListenAddr, value: "127.0.0.1:notaport", errSub: "port"},
		{name: "listen port out of range", key: EnvListenAddr, value: "127.0.0.1:70000", errSub: "port"},
		{name: "unknown log level", key: EnvLogLevel, value: "verbose", errSub: EnvLogLevel},
		{name: "data dir NUL", key: EnvDataDir, value: "bad\x00path", errSub: EnvDataDir},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Load(mapLookup(map[string]string{tc.key: tc.value}))
			if err == nil {
				t.Fatalf("Load() expected error for %s=%q", tc.key, tc.value)
			}
			if !strings.Contains(err.Error(), tc.errSub) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.errSub)
			}
		})
	}
}

func TestLoadNilLookupRejected(t *testing.T) {
	if _, err := Load(nil); err == nil {
		t.Fatal("Load(nil) expected error")
	}
}
