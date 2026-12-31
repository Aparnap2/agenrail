package app_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/app"
	"github.com/Aparnap2/agenrail/internal/config"
	"github.com/Aparnap2/agenrail/internal/migrations"
	"github.com/Aparnap2/agenrail/internal/version"
)

func testConfig(t *testing.T) config.Config {
	t.Helper()
	return config.Config{
		DataDir:    t.TempDir(),
		ListenAddr: "127.0.0.1:0",
		LogLevel:   "debug",
	}
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestApp(t *testing.T, cfg config.Config) *app.App {
	t.Helper()
	a, err := app.New(cfg, discardLogger())
	if err != nil {
		t.Fatalf("app.New() error = %v", err)
	}
	t.Cleanup(func() {
		if err := a.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	return a
}

func TestNewBootstrapsAndMigrates(t *testing.T) {
	cfg := testConfig(t)
	a := newTestApp(t, cfg)

	if !a.PocketBase().IsBootstrapped() {
		t.Fatal("PocketBase app not bootstrapped")
	}

	var tableName string
	err := a.PocketBase().DB().NewQuery(`SELECT name FROM sqlite_master WHERE type='table' AND name='agenrail_meta'`).Row(&tableName)
	if err != nil {
		t.Fatalf("query agenrail_meta: %v", err)
	}
	if tableName != "agenrail_meta" {
		t.Fatalf("table name = %q, want agenrail_meta", tableName)
	}

	var applied int
	err = a.PocketBase().DB().NewQuery(`SELECT COUNT(*) FROM _migrations WHERE file = {:file} AND applied IS NOT NULL`).
		Bind(map[string]any{"file": migrations.InitialFile}).Row(&applied)
	if err != nil {
		t.Fatalf("query _migrations: %v", err)
	}
	if applied != 1 {
		t.Fatalf("applied count for %s = %d, want 1", migrations.InitialFile, applied)
	}
}

func TestPersistenceAndMigrationIdempotencyAcrossRestart(t *testing.T) {
	cfg := testConfig(t)
	cfg.ListenAddr = "127.0.0.1:0"

	first, err := app.New(cfg, discardLogger())
	if err != nil {
		t.Fatalf("first app.New() error = %v", err)
	}
	_, err = first.PocketBase().DB().NewQuery(`INSERT INTO agenrail_meta ([[key]], [[value]]) VALUES ({:key}, {:value})`).
		Bind(map[string]any{"key": "persistence", "value": "survives-restart"}).Execute()
	if err != nil {
		t.Fatalf("insert meta: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("first Close() error = %v", err)
	}

	second, err := app.New(cfg, discardLogger())
	if err != nil {
		t.Fatalf("second app.New() error = %v", err)
	}
	t.Cleanup(func() {
		if err := second.Close(); err != nil {
			t.Errorf("second Close() error = %v", err)
		}
	})

	var value string
	err = second.PocketBase().DB().NewQuery(`SELECT [[value]] FROM agenrail_meta WHERE [[key]] = {:key}`).
		Bind(map[string]any{"key": "persistence"}).Row(&value)
	if err != nil {
		t.Fatalf("query persisted meta: %v", err)
	}
	if value != "survives-restart" {
		t.Errorf("persisted value = %q, want survives-restart", value)
	}

	var applied int
	err = second.PocketBase().DB().NewQuery(`SELECT COUNT(*) FROM _migrations WHERE file = {:file} AND applied IS NOT NULL`).
		Bind(map[string]any{"file": migrations.InitialFile}).Row(&applied)
	if err != nil {
		t.Fatalf("query _migrations after restart: %v", err)
	}
	if applied != 1 {
		t.Errorf("applied count after restart = %d, want 1", applied)
	}
}

func TestRoutesExposeProductSurfaceOnly(t *testing.T) {
	a := newTestApp(t, testConfig(t))
	handler, err := a.Handler()
	if err != nil {
		t.Fatalf("Handler() error = %v", err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	client := server.Client()

	t.Run("health", func(t *testing.T) {
		resp, err := client.Get(server.URL + "/health")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
		}
		if got := resp.Header.Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("X-Frame-Options = %q, want DENY", got)
		}
		if got := resp.Header.Get("Content-Security-Policy"); got == "" {
			t.Error("Content-Security-Policy header is empty")
		}

		var body struct {
			Status  string `json:"status"`
			Service string `json:"service"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("decode health: %v", err)
		}
		if body.Status != "ok" || body.Service != "agenrail" {
			t.Errorf("health body = %+v, want status=ok service=agenrail", body)
		}
	})

	t.Run("version", func(t *testing.T) {
		resp, err := client.Get(server.URL + "/api/agenrail/v1/version")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		var body version.Info
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("decode version: %v", err)
		}
		if body.Name != version.ProductName {
			t.Errorf("name = %q, want %q", body.Name, version.ProductName)
		}
		if body.PocketBaseVersion != version.PocketBasePinnedVersion {
			t.Errorf("pocketbase_version = %q, want %q", body.PocketBaseVersion, version.PocketBasePinnedVersion)
		}
		if body.GoVersion == "" {
			t.Error("go_version is empty")
		}
	})

	t.Run("embedded SPA", func(t *testing.T) {
		resp, err := client.Get(server.URL + "/")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		raw, _ := io.ReadAll(resp.Body)
		html := string(raw)
		for _, want := range []string{"<title>Agenrail</title>", `<div id="app">`, "/assets/"} {
			if !strings.Contains(html, want) {
				t.Errorf("index missing %q in %s", want, html)
			}
		}

		// Client-side routes fall back to the embedded shell.
		resp2, err := client.Get(server.URL + "/clients/example")
		if err != nil {
			t.Fatal(err)
		}
		defer resp2.Body.Close()
		if resp2.StatusCode != http.StatusOK {
			t.Fatalf("SPA fallback status = %d, want 200", resp2.StatusCode)
		}

		resp3, err := client.Get(server.URL + "/favicon.svg")
		if err != nil {
			t.Fatal(err)
		}
		defer resp3.Body.Close()
		if resp3.StatusCode != http.StatusOK {
			t.Fatalf("favicon status = %d, want 200", resp3.StatusCode)
		}
	})

	t.Run("PocketBase admin and default API unavailable", func(t *testing.T) {
		paths := []string{
			"/_/",
			"/_/#/pbinstall/token",
			"/api/collections",
			"/api/settings",
			"/api/health",
			"/api/files/test",
			"/api/backups",
			"/api/logs",
			"/assets/missing.js",
		}
		for _, path := range paths {
			resp, err := client.Get(server.URL + path)
			if err != nil {
				t.Fatalf("GET %s: %v", path, err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusNotFound {
				t.Errorf("GET %s status = %d, want 404", path, resp.StatusCode)
			}
		}
	})
}

func TestRunServesAndShutsDownGracefully(t *testing.T) {
	cfg := testConfig(t)
	a := newTestApp(t, cfg)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- a.Run(ctx)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for a.Addr() == "" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if a.Addr() == "" {
		t.Fatal("server did not bind an address in time")
	}

	resp, err := http.Get("http://" + a.Addr() + "/health")
	if err != nil {
		t.Fatalf("GET /health: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run() did not return after context cancellation")
	}

	if _, err := http.Get("http://" + a.Addr() + "/health"); err == nil {
		t.Error("server still accepts connections after shutdown")
	}
}
