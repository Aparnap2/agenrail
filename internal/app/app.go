// Package app wires the Agenrail PocketBase application lifecycle and server.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/Aparnap2/agenrail/internal/config"
	"github.com/Aparnap2/agenrail/internal/httpapi"
	"github.com/Aparnap2/agenrail/internal/migrations"
	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

// App owns a bootstrapped PocketBase application and its HTTP server lifecycle.
type App struct {
	cfg    config.Config
	logger *slog.Logger
	pb     *pocketbase.PocketBase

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

	migrations.Register()

	pb := pocketbase.NewWithConfig(pocketbase.Config{
		DefaultDataDir:  cfg.DataDir,
		HideStartBanner: true,
	})

	a := &App{
		cfg:    cfg,
		logger: logger,
		pb:     pb,
	}

	// Bind our own route set and explicitly disable PocketBase's installer hook.
	pb.OnServe().BindFunc(func(se *core.ServeEvent) error {
		se.InstallerFunc = nil
		httpapi.Bind(se.Router)
		return se.Next()
	})

	if err := pb.Bootstrap(); err != nil {
		return nil, fmt.Errorf("bootstrap PocketBase: %w", err)
	}
	if err := pb.RunAllMigrations(); err != nil {
		_ = pb.ClearBootstrap()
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
	return handler, nil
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

	event := &core.TerminateEvent{App: a.pb}
	return a.pb.OnTerminate().Trigger(event, func(e *core.TerminateEvent) error {
		return e.App.ClearBootstrap()
	})
}
