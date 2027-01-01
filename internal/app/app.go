// Package app wires the Agenrail PocketBase application lifecycle and server.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Aparnap2/agenrail/internal/agent"
	"github.com/Aparnap2/agenrail/internal/clients"
	"github.com/Aparnap2/agenrail/internal/config"
	"github.com/Aparnap2/agenrail/internal/execution"
	"github.com/Aparnap2/agenrail/internal/gateway"
	"github.com/Aparnap2/agenrail/internal/httpapi"
	"github.com/Aparnap2/agenrail/internal/knowledge"
	"github.com/Aparnap2/agenrail/internal/migrations"
	"github.com/Aparnap2/agenrail/internal/sessions"
	"github.com/Aparnap2/agenrail/internal/vault"
	"github.com/Aparnap2/agenrail/internal/vectors"
	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

// App owns a bootstrapped PocketBase application and its HTTP server lifecycle.
type App struct {
	cfg    config.Config
	logger *slog.Logger
	pb     *pocketbase.PocketBase

	vaultStore     *vault.Store
	clientsStore   *clients.Store
	sessionsStore  *sessions.Store
	knowledgeSvc   *knowledge.Service
	gatewaySvc     *gateway.Service
	agentRuntime   *agent.Runtime
	ownerToken     string
	gatewayHandler http.Handler

	mu     sync.Mutex
	closed bool
	addr   string
}

// New bootstraps PocketBase with the default pure-Go SQLite driver and applies
// Agenrail's app migrations. It does not start listening.
func New(cfg config.Config, logger *slog.Logger) (*App, error) {
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	if logger == nil {
		logger = slog.Default()
	}

	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}

	// Gate 3 product stores (each fail-closed on bad keys/DBs).
	vaultStore, err := vault.Open(cfg.DataDir, cfg.MasterKey)
	if err != nil {
		return nil, fmt.Errorf("open vault: %w", err)
	}
	clientsStore, err := clients.Open(cfg.DataDir)
	if err != nil {
		_ = vaultStore.Close()
		return nil, fmt.Errorf("open clients store: %w", err)
	}
	sessionsStore, err := sessions.Open(filepath.Join(cfg.DataDir, "adk_sessions.db"))
	if err != nil {
		_ = vaultStore.Close()
		_ = clientsStore.Close()
		return nil, fmt.Errorf("open sessions store: %w", err)
	}
	knowledgeSvc, err := knowledge.Open(cfg.DataDir, clientsStore, knowledge.HashEmbedder{})
	if err != nil {
		_ = vaultStore.Close()
		_ = clientsStore.Close()
		_ = sessionsStore.Close()
		return nil, fmt.Errorf("open knowledge service: %w", err)
	}
	ownerToken, err := loadOrCreateOwnerToken(cfg.DataDir)
	if err != nil {
		_ = vaultStore.Close()
		_ = clientsStore.Close()
		_ = sessionsStore.Close()
		_ = knowledgeSvc.Close()
		return nil, err
	}

	registry := gateway.NewRegistry()
	cost := func(v int64) *int64 { return &v }
	registry.Register(gateway.Tool{
		Def:           execution.ToolDef{Name: "knowledge.search", Version: "v1", ConnectorID: "knowledge-connector", RequiredArgs: []string{"query"}, TimeoutMs: 5000, MaxResponseBytes: 65536},
		PolicyOutcome: execution.PolicyAllow, CostMicros: cost(0),
		ArgTypes: map[string]string{"query": "string"},
	}, &knowledge.Connector{Svc: knowledgeSvc})
	registry.Register(gateway.Tool{
		Def:           execution.ToolDef{Name: "messaging.send", Version: "v1", ConnectorID: "mock-messaging", SecretSlot: "messaging_api_key", RequiredArgs: []string{"to", "body"}, TimeoutMs: 5000, MaxResponseBytes: 4096},
		PolicyOutcome: execution.PolicyRequireApproval, CostMicros: cost(25),
		RequiredScopes: []string{"tool:send"},
	}, execution.NewMockConnector("mock-messaging", execution.MockSuccess))
	registry.Register(gateway.Tool{
		Def:           execution.ToolDef{Name: "crm.upsert_lead", Version: "v1", ConnectorID: "mock-crm", SecretSlot: "crm_api_key", RequiredArgs: []string{"email"}, TimeoutMs: 5000, MaxResponseBytes: 4096},
		PolicyOutcome: execution.PolicyRequireApproval, CostMicros: cost(10),
	}, execution.NewMockConnector("mock-crm", execution.MockSuccess))
	registry.Register(gateway.Tool{
		Def:           execution.ToolDef{Name: "sandbox.echo", Version: "v1", ConnectorID: "mock-sandbox", RequiredArgs: []string{"text"}, TimeoutMs: 5000, MaxResponseBytes: 4096},
		PolicyOutcome: execution.PolicyRequireApproval, CostMicros: cost(10),
	}, execution.NewMockConnector("mock-sandbox", execution.MockSuccess))

	gatewaySvc, err := gateway.NewService(cfg.DataDir, vaultStore, clientsStore, registry)
	if err != nil {
		_ = vaultStore.Close()
		_ = clientsStore.Close()
		_ = sessionsStore.Close()
		_ = knowledgeSvc.Close()
		return nil, fmt.Errorf("open gateway: %w", err)
	}
	agentRuntime := &agent.Runtime{Gateway: gatewaySvc, Sessions: sessionsStore}

	migrations.Register()

	// ADR-0002 (Gate 3 wiring): PocketBase runs on the same-DB ncruces
	// driver with sqlite-vec registered. Canonical builds use
	// -tags no_default_driver so glebarez-backed packages can link without
	// a database/sql driver-name collision (see ADR-0006).
	pb := pocketbase.NewWithConfig(pocketbase.Config{
		DefaultDataDir:  cfg.DataDir,
		HideStartBanner: true,
		DBConnect:       vectors.PocketDBConnect,
	})

	a := &App{
		cfg:           cfg,
		logger:        logger,
		pb:            pb,
		vaultStore:    vaultStore,
		clientsStore:  clientsStore,
		sessionsStore: sessionsStore,
		knowledgeSvc:  knowledgeSvc,
		gatewaySvc:    gatewaySvc,
		agentRuntime:  agentRuntime,
		ownerToken:    ownerToken,
	}

	a.gatewayHandler = httpapi.BindGateway(httpapi.GatewayDeps{
		OwnerToken:    ownerToken,
		Gateway:       gatewaySvc,
		Clients:       clientsStore,
		Vault:         vaultStore,
		Knowledge:     knowledgeSvc,
		Sessions:      sessionsStore,
		AgentRuntime:  agentRuntime,
		ModelProvider: agent.DefaultModel,
		MasterKeyInfo: string(vaultStore.KeySource()),
		ExportClient:  a.ExportClient,
		PurgeClient:   a.PurgeClient,
	})

	// Bind our own route set and explicitly disable PocketBase's installer hook.
	pb.OnServe().BindFunc(func(se *core.ServeEvent) error {
		se.InstallerFunc = nil
		httpapi.Bind(se.Router)
		return se.Next()
	})

	if err := pb.Bootstrap(); err != nil {
		a.closeServices()
		return nil, fmt.Errorf("bootstrap PocketBase: %w", err)
	}
	if err := pb.RunAllMigrations(); err != nil {
		_ = pb.ClearBootstrap()
		a.closeServices()
		return nil, fmt.Errorf("run migrations: %w", err)
	}

	return a, nil
}

// PocketBase exposes the underlying app for lifecycle integration tests.
func (a *App) PocketBase() *pocketbase.PocketBase {
	return a.pb
}

// Handler builds the product HTTP handler by triggering PocketBase's OnServe
// hook against a fresh router. No default PocketBase routes are mounted.
func (a *App) Handler() (http.Handler, error) {
	pbRouter := router.NewRouter(func(w http.ResponseWriter, r *http.Request) (*core.RequestEvent, router.EventCleanupFunc) {
		event := new(core.RequestEvent)
		event.Response = w
		event.Request = r
		event.App = a.pb
		return event, nil
	})

	server := &http.Server{ReadHeaderTimeout: 5 * time.Second}
	serveEvent := &core.ServeEvent{
		App:    a.pb,
		Router: pbRouter,
		Server: server,
	}

	if err := a.pb.OnServe().Trigger(serveEvent, func(e *core.ServeEvent) error {
		return e.Next()
	}); err != nil {
		return nil, fmt.Errorf("bind routes: %w", err)
	}

	handler, err := pbRouter.BuildMux()
	if err != nil {
		return nil, fmt.Errorf("build router: %w", err)
	}
	if a.gatewayHandler != nil {
		gatewayHandler := a.gatewayHandler
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path := r.URL.Path
			if strings.HasPrefix(path, "/api/agent/") || strings.HasPrefix(path, "/api/agenrail/v1/") || strings.HasPrefix(path, "/api/intake/") {
				gatewayHandler.ServeHTTP(w, r)
				return
			}
			handler.ServeHTTP(w, r)
		}), nil
	}
	return handler, nil
}

// Vault exposes the secret vault (composition/tests).
func (a *App) Vault() *vault.Store { return a.vaultStore }

// Clients exposes the clients store (composition/tests).
func (a *App) Clients() *clients.Store { return a.clientsStore }

// Sessions exposes the ADK session store (composition/tests).
func (a *App) Sessions() *sessions.Store { return a.sessionsStore }

// Knowledge exposes the knowledge service (composition/tests).
func (a *App) Knowledge() *knowledge.Service { return a.knowledgeSvc }

// Gateway exposes the gateway service (composition/tests).
func (a *App) Gateway() *gateway.Service { return a.gatewaySvc }

// AgentRuntime exposes the ADK runtime (dev-agent/tests).
func (a *App) AgentRuntime() *agent.Runtime { return a.agentRuntime }

// OwnerToken returns the persisted owner API token.
func (a *App) OwnerToken() string { return a.ownerToken }

func (a *App) closeServices() {
	if a.gatewaySvc != nil {
		_ = a.gatewaySvc.Close()
	}
	if a.knowledgeSvc != nil {
		_ = a.knowledgeSvc.Close()
	}
	if a.sessionsStore != nil {
		_ = a.sessionsStore.Close()
	}
	if a.clientsStore != nil {
		_ = a.clientsStore.Close()
	}
	if a.vaultStore != nil {
		_ = a.vaultStore.Close()
	}
}

// Run starts the HTTP server and blocks until ctx is cancelled or the server
// fails. Shutdown is graceful; callers should still call Close to release
// PocketBase resources.
func (a *App) Run(ctx context.Context) error {
	handler, err := a.Handler()
	if err != nil {
		return err
	}

	listener, err := net.Listen("tcp", a.cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", a.cfg.ListenAddr, err)
	}
	a.mu.Lock()
	a.addr = listener.Addr().String()
	a.mu.Unlock()

	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- server.Serve(listener)
	}()
	go a.startMaintenance(ctx)

	a.logger.Info("Agenrail server started",
		"listen_addr", listener.Addr().String(),
		"data_dir", a.cfg.DataDir,
		"log_level", a.cfg.LogLevel,
	)

	select {
	case err := <-serveErr:
		if err == nil || errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			_ = server.Close()
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve HTTP: %w", err)
		}
		a.logger.Info("Agenrail server stopped")
		return nil
	}
}

// Addr returns the bound listener address once Run has started, or "".
func (a *App) Addr() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.addr
}

// Close triggers PocketBase's terminate hooks and releases DB resources.
func (a *App) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return nil
	}
	a.closed = true
	a.closeServices()

	event := &core.TerminateEvent{App: a.pb}
	return a.pb.OnTerminate().Trigger(event, func(e *core.TerminateEvent) error {
		return e.App.ClearBootstrap()
	})
}
