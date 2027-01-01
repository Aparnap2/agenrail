package gateway_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/clients"
	"github.com/Aparnap2/agenrail/internal/execution"
	"github.com/Aparnap2/agenrail/internal/gateway"
	"github.com/Aparnap2/agenrail/internal/vault"
)

type harness struct {
	svc       *gateway.Service
	clients   *clients.Store
	vault     *vault.Store
	low       *execution.MockConnector
	sensitive *execution.MockConnector
	failing   *execution.MockConnector
	clientID  string
	token     string
}

func int64p(v int64) *int64 { return &v }

func newHarness(t *testing.T, capMicros int64) *harness {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	vaultStore, err := vault.Open(dir, "")
	if err != nil {
		t.Fatalf("vault.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = vaultStore.Close() })
	clientsStore, err := clients.Open(dir)
	if err != nil {
		t.Fatalf("clients.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = clientsStore.Close() })

	client, err := clientsStore.CreateClient(ctx, "gw-co", "Gateway Co", "support-rag", capMicros, "USD")
	if err != nil {
		t.Fatalf("CreateClient() error = %v", err)
	}
	for _, to := range []string{clients.StatusBuilding, clients.StatusLive} {
		if _, err := clientsStore.Transition(ctx, client.ID, to); err != nil {
			t.Fatalf("Transition() error = %v", err)
		}
	}
	plain, _, err := clientsStore.IssueToken(ctx, client.ID, "gw", []string{"tools:execute", "tool:send"}, time.Hour)
	if err != nil {
		t.Fatalf("IssueToken() error = %v", err)
	}
	if _, err := vaultStore.Put(ctx, vault.Ref{ClientID: client.ID, Slot: "provider_key", Purpose: "tool-execution"}, []byte("connector-secret"), nil); err != nil {
		t.Fatalf("vault.Put() error = %v", err)
	}

	h := &harness{
		clients:   clientsStore,
		vault:     vaultStore,
		low:       execution.NewMockConnector("mock-low", execution.MockSuccess),
		sensitive: execution.NewMockConnector("mock-sensitive", execution.MockSuccess),
		failing:   execution.NewMockConnector("mock-failing", execution.MockDeterministicError),
		clientID:  client.ID,
		token:     plain,
	}
	registry := gateway.NewRegistry()
	registry.Register(gateway.Tool{
		Def:           execution.ToolDef{Name: "low_echo", Version: "v1", ConnectorID: "mock-low", RequiredArgs: []string{"text"}, TimeoutMs: 5000, MaxResponseBytes: 4096},
		PolicyOutcome: execution.PolicyAllow, CostMicros: int64p(100),
		ArgTypes: map[string]string{"text": "string"},
	}, h.low)
	registry.Register(gateway.Tool{
		Def:           execution.ToolDef{Name: "send_message", Version: "v1", ConnectorID: "mock-sensitive", SecretSlot: "provider_key", RequiredArgs: []string{"to", "body"}, TimeoutMs: 5000, MaxResponseBytes: 4096},
		PolicyOutcome: execution.PolicyRequireApproval, CostMicros: int64p(50),
		RequiredScopes: []string{"tool:send"},
	}, h.sensitive)
	registry.Register(gateway.Tool{
		Def:           execution.ToolDef{Name: "always_fails", Version: "v1", ConnectorID: "mock-failing", RequiredArgs: []string{"text"}, TimeoutMs: 5000, MaxResponseBytes: 4096},
		PolicyOutcome: execution.PolicyAllow, CostMicros: int64p(10),
	}, h.failing)

	svc, err := gateway.NewService(dir, vaultStore, clientsStore, registry)
	if err != nil {
		t.Fatalf("gateway.NewService() error = %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	h.svc = svc
	return h
}

func TestGatewayAllowPathSpendAndScopes(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, 1_000_000)

	outcome, err := h.svc.ExecuteTool(ctx, h.token, execution.Request{
		ToolName: "low_echo", Args: map[string]any{"text": "hi"}, IdempotencyKey: "idem-gw-1",
	})
	if err != nil {
		t.Fatalf("ExecuteTool() error = %v", err)
	}
	if outcome.Status != execution.StatusSucceeded {
		t.Fatalf("status = %q, want succeeded", outcome.Status)
	}
	summary, err := h.svc.Ledger.Summary(ctx, h.clientID)
	if err != nil {
		t.Fatalf("Summary() error = %v", err)
	}
	if summary.ActualMicros != 100 || summary.ReservedMicros != 0 || summary.UsedMicros != 100 {
		t.Fatalf("summary = %+v, want actual/used 100 settled", summary)
	}

	// Scope enforcement: token without tool:send cannot use send_message.
	noscope, _, err := h.clients.IssueToken(ctx, h.clientID, "noscope", []string{"tools:execute"}, time.Hour)
	if err != nil {
		t.Fatalf("IssueToken(noscope) error = %v", err)
	}
	if _, err := h.svc.ExecuteTool(ctx, noscope, execution.Request{
		ToolName: "send_message", Args: map[string]any{"to": "x", "body": "y"}, IdempotencyKey: "idem-gw-noscope",
	}); !errors.Is(err, execution.ErrTokenScope) {
		t.Fatalf("ExecuteTool(no scope) error = %v, want ErrTokenScope", err)
	}
	if h.sensitive.Calls() != 0 {
		t.Fatalf("sensitive calls = %d, want 0", h.sensitive.Calls())
	}

	// Schema validation before execution.
	if _, err := h.svc.ExecuteTool(ctx, h.token, execution.Request{
		ToolName: "low_echo", Args: map[string]any{"text": 42}, IdempotencyKey: "idem-gw-schema",
	}); !errors.Is(err, execution.ErrInvalidArgs) {
		t.Fatalf("ExecuteTool(bad type) error = %v, want ErrInvalidArgs", err)
	}
	// Unknown tool: default deny at gateway layer.
	if _, err := h.svc.ExecuteTool(ctx, h.token, execution.Request{
		ToolName: "rm_rf", Args: map[string]any{}, IdempotencyKey: "idem-gw-unknown",
	}); !errors.Is(err, execution.ErrToolNotFound) {
		t.Fatalf("ExecuteTool(unknown) error = %v, want ErrToolNotFound", err)
	}
}

// Approval flow through production providers + vault secret reaches mock.
func TestGatewayApprovalFlowWithVaultSecret(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, 1_000_000)

	outcome, err := h.svc.ExecuteTool(ctx, h.token, execution.Request{
		ToolName: "send_message", Args: map[string]any{"to": "x", "body": "y"}, IdempotencyKey: "idem-gw-appr",
	})
	if err != nil {
		t.Fatalf("ExecuteTool() error = %v", err)
	}
	if outcome.Status != execution.StatusWaitingApproval || h.sensitive.Calls() != 0 {
		t.Fatalf("outcome=%+v calls=%d, want waiting/0", outcome, h.sensitive.Calls())
	}
	actor := execution.ActorContext{TenantID: h.clientID, UserID: "owner"}
	if _, err := h.svc.Approve(ctx, actor, outcome.ApprovalID); err != nil {
		t.Fatalf("Approve() error = %v", err)
	}
	result, err := h.svc.Dispatch(ctx, actor, outcome.StepID)
	if err != nil {
		t.Fatalf("Dispatch() error = %v", err)
	}
	if result.Status != execution.StatusSucceeded || h.sensitive.Calls() != 1 {
		t.Fatalf("result=%+v calls=%d, want succeeded/1", result, h.sensitive.Calls())
	}
	if got := h.sensitive.LastCall().SecretValue; got != "connector-secret" {
		t.Fatalf("connector secret = %q, want vault value delivered in-memory only", got)
	}
	summary, _ := h.svc.Ledger.Summary(ctx, h.clientID)
	if summary.ActualMicros != 50 {
		t.Fatalf("spend actual = %d, want 50 settled", summary.ActualMicros)
	}
}

// Budget cap: second priced execution beyond cap fails without provider call;
// concurrent reservations cannot overspend.
func TestGatewayBudgetCapAndConcurrentReserve(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, 150)

	if _, err := h.svc.ExecuteTool(ctx, h.token, execution.Request{
		ToolName: "low_echo", Args: map[string]any{"text": "one"}, IdempotencyKey: "idem-gw-cap-1",
	}); err != nil {
		t.Fatalf("ExecuteTool(first) error = %v", err)
	}
	outcome, err := h.svc.ExecuteTool(ctx, h.token, execution.Request{
		ToolName: "low_echo", Args: map[string]any{"text": "two"}, IdempotencyKey: "idem-gw-cap-2",
	})
	if !errors.Is(err, execution.ErrRevalidationFailed) {
		t.Fatalf("ExecuteTool(second) = %+v err=%v, want budget-denied failure", outcome, err)
	}
	if outcome.Status != execution.StatusFailed {
		t.Fatalf("second status = %q, want failed (budget reserve denied)", outcome.Status)
	}
	if h.low.Calls() != 1 {
		t.Fatalf("provider calls = %d, want 1 (cap blocked second)", h.low.Calls())
	}

	// Direct concurrent reservations against a fresh ledger client cap.
	ledger, err := gateway.OpenSpendLedger(t.TempDir(), func(_ context.Context, _ string) (int64, string, error) {
		return 100, "USD", nil
	})
	if err != nil {
		t.Fatalf("OpenSpendLedger() error = %v", err)
	}
	defer func() { _ = ledger.Close() }()
	var wg sync.WaitGroup
	results := make(chan error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cost := int64(30)
			_, err := ledger.Reserve(ctx, "client-x", fmt.Sprintf("step-%d", i), &cost, "")
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		}
	}
	if successes != 3 {
		t.Fatalf("concurrent reservations succeeded = %d, want 3 (3*30<=100<4*30)", successes)
	}
}

// Loop breaker: 3 identical failures in a run, 4th refused before provider.
func TestGatewayLoopBreaker(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, 1_000_000)

	for i := 0; i < 3; i++ {
		outcome, err := h.svc.ExecuteTool(ctx, h.token, execution.Request{
			RunID: "run-loop", ToolName: "always_fails", Args: map[string]any{"text": "same"},
			IdempotencyKey: fmt.Sprintf("idem-loop-%d", i),
		})
		if err != nil {
			t.Fatalf("ExecuteTool(failure %d) error = %v", i, err)
		}
		if outcome.Status != execution.StatusFailed {
			t.Fatalf("failure %d status = %q, want failed", i, outcome.Status)
		}
	}
	if _, err := h.svc.ExecuteTool(ctx, h.token, execution.Request{
		RunID: "run-loop", ToolName: "always_fails", Args: map[string]any{"text": "same"},
		IdempotencyKey: "idem-loop-3",
	}); !errors.Is(err, gateway.ErrLoopBreaker) {
		t.Fatalf("4th identical ExecuteTool error = %v, want ErrLoopBreaker", err)
	}
	if h.failing.Calls() != 3 {
		t.Fatalf("provider calls = %d, want 3 (breaker stopped 4th)", h.failing.Calls())
	}
	// Different arguments are not blocked.
	if _, err := h.svc.ExecuteTool(ctx, h.token, execution.Request{
		RunID: "run-loop", ToolName: "always_fails", Args: map[string]any{"text": "different"},
		IdempotencyKey: "idem-loop-diff",
	}); err != nil {
		t.Fatalf("ExecuteTool(different args) error = %v", err)
	}
}

// HTTP connector SSRF: allowlisted loopback sandbox works; metadata IP and
// redirect-to-evil are blocked; oversized responses deterministic-fail.
func TestHTTPConnectorSSRFHardening(t *testing.T) {
	var hits int
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.Header.Get("Authorization") != "Bearer sekret" {
			t.Errorf("connector did not inject secret header: %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"answer":42}`))
	})
	mux.HandleFunc("/redirect-evil", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://169.254.169.254/latest/meta-data", http.StatusFound)
	})
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", 5000)))
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	mk := func(path string, maxResp int64) *gateway.HTTPConnector {
		connector, err := gateway.NewHTTPConnector(gateway.HTTPConnectorConfig{
			ID: "sandbox", BaseURL: server.URL, Method: http.MethodPost, Path: path,
			AllowedHosts: []string{"127.0.0.1"}, MaxResponseBytes: maxResp, AllowLoopback: true,
		})
		if err != nil {
			t.Fatalf("NewHTTPConnector(%s) error = %v", path, err)
		}
		return connector
	}
	ctx := context.Background()
	call := execution.Call{TenantID: "t", IdempotencyKey: "k1", ToolName: "x", Args: map[string]any{"a": 1}, SecretValue: "sekret"}

	result, err := mk("/ok", 4096).Call(ctx, call)
	if err != nil {
		t.Fatalf("Call(/ok) error = %v", err)
	}
	if result.Data["answer"] != float64(42) {
		t.Fatalf("result data = %+v, want answer 42", result.Data)
	}

	if _, err := mk("/redirect-evil", 4096).Call(ctx, call); err == nil {
		t.Fatal("Call(redirect to metadata IP) error = nil, want blocked")
	} else if !execution.IsAmbiguousProviderError(err) {
		t.Fatalf("redirect error = %v, want ambiguous transport classification", err)
	}

	if _, err := mk("/big", 1024).Call(ctx, call); !execution.IsDeterministicProviderError(err) {
		t.Fatalf("Call(oversized) error = %v, want deterministic size-bound failure", err)
	}

	// Metadata IP literal with loopback not allowed: dial must be refused
	// before any connection (no real network traffic to metadata service).
	metadataConnector, err := gateway.NewHTTPConnector(gateway.HTTPConnectorConfig{
		ID: "meta", BaseURL: "https://169.254.169.254", Method: http.MethodGet, Path: "/latest/meta-data",
		AllowedHosts: []string{"169.254.169.254"},
	})
	if err != nil {
		t.Fatalf("NewHTTPConnector(metadata) error = %v", err)
	}
	if _, err := metadataConnector.Call(ctx, call); err == nil {
		t.Fatal("Call(metadata IP) error = nil, want SSRF block")
	}
	if hits != 1 {
		t.Fatalf("sandbox hits = %d, want exactly 1 (only /ok)", hits)
	}

	// Plain http without explicit loopback opt-in is refused at construction.
	if _, err := gateway.NewHTTPConnector(gateway.HTTPConnectorConfig{
		ID: "plain", BaseURL: "http://127.0.0.1:9999", Method: http.MethodGet, Path: "/x",
	}); err == nil {
		t.Fatal("NewHTTPConnector(plain http, no opt-in) error = nil, want refusal")
	}
}

func TestGatewayHeartbeat(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t, 0)
	if _, overdue, err := h.svc.Ledger.HeartbeatStatus(ctx, h.clientID, time.Hour); err != nil || !overdue {
		t.Fatalf("status before heartbeat overdue=%v err=%v, want true/nil", overdue, err)
	}
	if err := h.svc.RecordHeartbeat(ctx, h.clientID); err != nil {
		t.Fatalf("RecordHeartbeat() error = %v", err)
	}
	if _, overdue, err := h.svc.Ledger.HeartbeatStatus(ctx, h.clientID, time.Hour); err != nil || overdue {
		t.Fatalf("status after heartbeat overdue=%v err=%v, want false/nil", overdue, err)
	}
}
