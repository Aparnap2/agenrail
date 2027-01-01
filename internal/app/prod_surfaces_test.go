package app_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// D11 (production absence): the production handler mounts neither the
// Gate 2 prototype execution handler nor any ADK Web surface. (This test
// lives in internal/app because the glebarez-backed fixture packages in
// internal/security register a conflicting "sqlite" driver name in the
// same test binary as PocketBase's modernc driver.)
func TestProductionExcludesGate2Surfaces(t *testing.T) {
	application := newTestApp(t, testConfig(t))

	handler, err := application.Handler()
	if err != nil {
		t.Fatalf("Handler() error = %v", err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	// Prototype execution handler must not be mounted.
	resp, err := http.Post(server.URL+"/proto/execute", "application/json",
		strings.NewReader(`{"tool":"low_echo","args":{"text":"x"}}`))
	if err != nil {
		t.Fatalf("POST /proto/execute error = %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatal("production app POST /proto/execute = 200, want not mounted")
	}

	// ADK Web / dev surfaces must not be mounted (SPA fallback for unknown
	// client routes is fine, but no ADK web content may be served).
	for _, path := range []string{"/dev-ui", "/api/adk/web", "/_dev", "/adk/web"} {
		resp, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatalf("GET %s error = %v", path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		body := strings.ToLower(string(raw))
		if strings.Contains(body, "adk") && strings.Contains(body, "web") && !strings.Contains(body, "agenrail") {
			t.Fatalf("GET %s unexpectedly serves ADK web surface (status %d)", path, resp.StatusCode)
		}
	}

	// Sanity: the real product routes still work.
	resp, err = http.Get(server.URL + "/health")
	if err != nil {
		t.Fatalf("GET /health error = %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /health status = %d, want 200", resp.StatusCode)
	}
}
