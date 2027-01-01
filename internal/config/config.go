// Package config loads and validates Agenrail's canonical environment configuration.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
)

const (
	EnvDataDir    = "AGENRAIL_DATA_DIR"
	EnvListenAddr = "AGENRAIL_LISTEN_ADDR"
	EnvLogLevel   = "AGENRAIL_LOG_LEVEL"
	EnvMasterKey  = "AGENRAIL_MASTER_KEY"

	DefaultDataDir    = "./agenrail_data"
	DefaultListenAddr = "127.0.0.1:8090"
	DefaultLogLevel   = "info"
)

// LookupFunc returns the value for an environment variable, or "" when unset.
type LookupFunc func(key string) string

// Config holds the application configuration.
//
// Gate 3 adds AGENRAIL_MASTER_KEY (hex or base64 32-byte KEK). When unset,
// the vault atomically generates a key file in the data directory.
type Config struct {
	DataDir    string
	ListenAddr string
	LogLevel   string
	MasterKey  string
}

// Load reads configuration through lookup, applies defaults, and validates it.
func Load(lookup LookupFunc) (Config, error) {
	if lookup == nil {
		return Config{}, errors.New("config lookup function is required")
	}

	cfg := Config{
		DataDir:    strings.TrimSpace(lookup(EnvDataDir)),
		ListenAddr: strings.TrimSpace(lookup(EnvListenAddr)),
		LogLevel:   strings.ToLower(strings.TrimSpace(lookup(EnvLogLevel))),
		MasterKey:  strings.TrimSpace(lookup(EnvMasterKey)),
	}

	if cfg.DataDir == "" {
		cfg.DataDir = DefaultDataDir
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = DefaultListenAddr
	}
	if cfg.LogLevel == "" {
		cfg.LogLevel = DefaultLogLevel
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

// Validate checks the configuration values without touching the filesystem.
func (c Config) Validate() error {
	if strings.TrimSpace(c.DataDir) == "" {
		return fmt.Errorf("%s must not be empty", EnvDataDir)
	}
	if strings.ContainsRune(c.DataDir, '\x00') {
		return fmt.Errorf("%s must not contain NUL bytes", EnvDataDir)
	}
	if err := validateListenAddr(c.ListenAddr); err != nil {
		return fmt.Errorf("%s: %w", EnvListenAddr, err)
	}
	if _, err := ParseLogLevel(c.LogLevel); err != nil {
		return err
	}
	return nil
}

// ParseLogLevel validates and converts the configured log level.
func ParseLogLevel(level string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("%s must be one of debug, info, warn, error (got %q)", EnvLogLevel, level)
	}
}

// SlogLevel returns the parsed log level. Callers must validate Config first.
func (c Config) SlogLevel() slog.Level {
	level, _ := ParseLogLevel(c.LogLevel)
	return level
}

func validateListenAddr(addr string) error {
	if strings.TrimSpace(addr) == "" {
		return errors.New("must not be empty")
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("must be a host:port address: %w", err)
	}
	if strings.ContainsAny(host, "\x00\r\n\t ") {
		return errors.New("host contains invalid whitespace or control characters")
	}
	portNum, err := strconv.Atoi(port)
	if err != nil || portNum < 0 || portNum > 65535 {
		return fmt.Errorf("port must be a number between 0 and 65535 (got %q)", port)
	}
	return nil
}
