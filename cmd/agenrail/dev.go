package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Aparnap2/agenrail/internal/agent"
	"github.com/Aparnap2/agenrail/internal/app"
	"github.com/Aparnap2/agenrail/internal/config"
	"github.com/Aparnap2/agenrail/internal/security"
	"github.com/Aparnap2/agenrail/internal/vault"
	adkagent "google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/artifact"
	"google.golang.org/adk/v2/cmd/launcher"
	"google.golang.org/adk/v2/cmd/launcher/full"
)

// runDoctor reports installation health without starting the server.
func runDoctor(stdout, stderr io.Writer, lookup config.LookupFunc) int {
	cfg, err := config.Load(lookup)
	if err != nil {
		fmt.Fprintf(stderr, "configuration error: %v\n", err)
		return 2
	}
	failures := 0
	check := func(name string, err error) {
		if err != nil {
			fmt.Fprintf(stdout, "FAIL %s: %v\n", name, err)
			failures++
		} else {
			fmt.Fprintf(stdout, "ok   %s\n", name)
		}
	}

	info, statErr := os.Stat(cfg.DataDir)
	check("data directory exists", statErr)
	if statErr == nil && !info.IsDir() {
		check("data directory is a directory", fmt.Errorf("not a directory"))
		failures++
	}
	if statErr == nil && info.IsDir() {
		probe := filepath.Join(cfg.DataDir, ".doctor-probe")
		if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
			check("data directory writable", err)
		} else {
			_ = os.Remove(probe)
			check("data directory writable", nil)
		}
	}

	if strings.TrimSpace(cfg.MasterKey) != "" {
		_, keyErr := vault.ParseMasterKey(cfg.MasterKey)
		check("master key from AGENRAIL_MASTER_KEY", keyErr)
	} else {
		keyPath := filepath.Join(cfg.DataDir, vault.MasterKeyFileName)
		keyInfo, keyErr := os.Stat(keyPath)
		if keyErr != nil {
			check("master key file present (or set AGENRAIL_MASTER_KEY)", keyErr)
		} else if keyInfo.Mode().Perm()&0o077 != 0 {
			check("master key file permissions 0600", fmt.Errorf("mode %o too open", keyInfo.Mode().Perm()))
		} else {
			check("master key file present with 0600", nil)
		}
	}
	ownerPath := filepath.Join(cfg.DataDir, ".owner-token")
	if ownerInfo, err := os.Stat(ownerPath); err != nil {
		check("owner token file present (created on first serve)", err)
	} else if ownerInfo.Mode().Perm()&0o077 != 0 {
		check("owner token file permissions 0600", fmt.Errorf("mode %o too open", ownerInfo.Mode().Perm()))
	} else {
		check("owner token file present with 0600", nil)
	}
	for _, name := range []string{"data.db", "auxiliary.db", vault.DBFileName} {
		if _, err := os.Stat(filepath.Join(cfg.DataDir, name)); err != nil {
			fmt.Fprintf(stdout, "warn %s not present yet (created on first serve)\n", name)
		} else {
			fmt.Fprintf(stdout, "ok   %s present\n", name)
		}
	}
	_, _, splitErr := net.SplitHostPort(cfg.ListenAddr)
	check("listen address parses", splitErr)
	if failures > 0 {
		return 1
	}
	return 0
}

// parseDevAgentAddr extracts -host/-port (or --host=/--port=) from dev-agent
// args, defaulting to loopback, and validates loopback-only binding.
func parseDevAgentAddr(args []string) (host string, port int, err error) {
	host, port = "127.0.0.1", 8080
	if envAddr := strings.TrimSpace(os.Getenv("AGENRAIL_DEV_AGENT_ADDR")); envAddr != "" {
		h, p, splitErr := net.SplitHostPort(envAddr)
		if splitErr != nil {
			return "", 0, fmt.Errorf("invalid AGENRAIL_DEV_AGENT_ADDR: %w", splitErr)
		}
		host = h
		if parsed, atoiErr := strconv.Atoi(p); atoiErr == nil {
			port = parsed
		}
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-host" || arg == "--host":
			if i+1 < len(args) {
				host = args[i+1]
				i++
			}
		case strings.HasPrefix(arg, "-host="):
			host = strings.TrimPrefix(arg, "-host=")
		case strings.HasPrefix(arg, "--host="):
			host = strings.TrimPrefix(arg, "--host=")
		case arg == "-port" || arg == "--port":
			if i+1 < len(args) {
				if parsed, atoiErr := strconv.Atoi(args[i+1]); atoiErr == nil {
					port = parsed
				}
				i++
			}
		case strings.HasPrefix(arg, "-port="):
			if parsed, atoiErr := strconv.Atoi(strings.TrimPrefix(arg, "-port=")); atoiErr == nil {
				port = parsed
			}
		case strings.HasPrefix(arg, "--port="):
			if parsed, atoiErr := strconv.Atoi(strings.TrimPrefix(arg, "--port=")); atoiErr == nil {
				port = parsed
			}
		}
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	if err := security.ValidateADKWebAddr(addr, false); err != nil {
		return "", 0, fmt.Errorf("dev-agent binds loopback only: %w", err)
	}
	return host, port, nil
}

// runDevAgent starts the local-only ADK Web launcher (never used by serve).
func runDevAgent(args []string, stdout, stderr io.Writer, lookup config.LookupFunc) int {
	cfg, err := config.Load(lookup)
	if err != nil {
		fmt.Fprintf(stderr, "configuration error: %v\n", err)
		return 2
	}
	host, _, err := parseDevAgentAddr(args)
	if err != nil {
		fmt.Fprintf(stderr, "dev-agent: %v\n", err)
		return 2
	}
	plainToken := strings.TrimSpace(os.Getenv("AGENRAIL_DEV_AGENT_TOKEN"))
	if plainToken == "" {
		fmt.Fprintln(stderr, "dev-agent: AGENRAIL_DEV_AGENT_TOKEN (agent token) is required")
		return 2
	}
	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: cfg.SlogLevel()}))
	application, err := app.New(cfg, logger)
	if err != nil {
		fmt.Fprintf(stderr, "dev-agent: initialize: %v\n", err)
		return 1
	}
	defer func() { _ = application.Close() }()

	ctx := context.Background()
	tctx, err := application.Clients().Verify(ctx, plainToken)
	if err != nil {
		fmt.Fprintf(stderr, "dev-agent: verify token: %v\n", err)
		return 2
	}
	m, err := agent.DefaultModel(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "dev-agent: model: %v\n", err)
		return 1
	}
	built, err := application.AgentRuntime().BuildAgent(ctx, tctx, plainToken, "run-dev-agent", m)
	if err != nil {
		fmt.Fprintf(stderr, "dev-agent: build agent: %v\n", err)
		return 1
	}
	loader, err := adkagent.NewMultiLoader(built.Agent)
	if err != nil {
		fmt.Fprintf(stderr, "dev-agent: agent loader: %v\n", err)
		return 1
	}

	launcherArgs := append([]string(nil), args...)
	hasSubcommand := false
	for _, arg := range launcherArgs {
		if arg == "web" || arg == "console" || arg == "api" {
			hasSubcommand = true
			break
		}
	}
	if !hasSubcommand {
		launcherArgs = append([]string{"web"}, launcherArgs...)
	}
	hasHostFlag := false
	for _, arg := range launcherArgs {
		if strings.HasPrefix(arg, "-host") || strings.HasPrefix(arg, "--host") {
			hasHostFlag = true
		}
	}
	if !hasHostFlag {
		launcherArgs = append(launcherArgs, "-host", host)
	}
	l := full.NewLauncher()
	if err := l.Execute(ctx, &launcher.Config{
		SessionService:  application.Sessions().ADKService(),
		ArtifactService: artifact.InMemoryService(),
		AgentLoader:     loader,
	}, launcherArgs); err != nil {
		fmt.Fprintf(stderr, "dev-agent: %v\n%s\n", err, l.CommandLineSyntax())
		return 1
	}
	return 0
}
