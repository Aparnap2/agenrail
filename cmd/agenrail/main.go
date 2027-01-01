package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/Aparnap2/agenrail/internal/app"
	"github.com/Aparnap2/agenrail/internal/config"
	"github.com/Aparnap2/agenrail/internal/version"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))
}

func run(args []string, stdout, stderr io.Writer, lookup config.LookupFunc) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}

	switch args[0] {
	case "serve":
		if len(args) != 1 {
			fmt.Fprintln(stderr, "agenrail serve: unexpected arguments")
			return 2
		}
		return runServe(stdout, stderr, lookup)
	case "doctor":
		if len(args) != 1 {
			fmt.Fprintln(stderr, "agenrail doctor: unexpected arguments")
			return 2
		}
		return runDoctor(stdout, stderr, lookup)
	case "backup":
		return runBackup(args[1:], stdout, stderr, lookup)
	case "restore":
		return runRestore(args[1:], stdout, stderr, lookup)
	case "dev-agent":
		return runDevAgent(args[1:], stdout, stderr, lookup)
	case "version":
		if len(args) != 1 {
			fmt.Fprintln(stderr, "agenrail version: unexpected arguments")
			return 2
		}
		fmt.Fprintln(stdout, version.String())
		return 0
	case "help", "-h", "--help":
		usage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n", args[0])
		usage(stderr)
		return 2
	}
}

func runServe(_ io.Writer, stderr io.Writer, lookup config.LookupFunc) int {
	cfg, err := config.Load(lookup)
	if err != nil {
		fmt.Fprintf(stderr, "configuration error: %v\n", err)
		return 2
	}

	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{
		Level: cfg.SlogLevel(),
	}))

	application, err := app.New(cfg, logger)
	if err != nil {
		logger.Error("failed to initialize application", "error", err)
		return 1
	}
	defer func() {
		if err := application.Close(); err != nil {
			logger.Error("failed to shut down cleanly", "error", err)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := application.Run(ctx); err != nil {
		logger.Error("server stopped with error", "error", err)
		return 1
	}
	return 0
}

func usage(w io.Writer) {
	fmt.Fprintln(w, `Agenrail — control plane for client AI agents

Usage:
  agenrail serve     Start the self-hosted application
  agenrail doctor    Check data directory, key files, and configuration
  agenrail dev-agent Start local-only ADK Web (loopback; dev only)
  agenrail backup    Snapshot data directory (--dest dir-or-zip.zip)
  agenrail restore   Restore a backup (--from dir --to new-dir)
  agenrail version   Print version and dependency metadata
  agenrail help      Show this help

Configuration (environment):
  AGENRAIL_DATA_DIR      Application data directory (default ./agenrail_data)
  AGENRAIL_LISTEN_ADDR   HTTP listen address (default 127.0.0.1:8090)
  AGENRAIL_LOG_LEVEL     debug|info|warn|error (default info)`)
}
