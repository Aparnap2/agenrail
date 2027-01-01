package agent_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/agent"
	"github.com/Aparnap2/agenrail/internal/clients"
	"github.com/Aparnap2/agenrail/internal/execution"
	"github.com/Aparnap2/agenrail/internal/gateway"
	"github.com/Aparnap2/agenrail/internal/sessions"
	"github.com/Aparnap2/agenrail/internal/vault"
)

func setupRuntime(t *testing.T) (*agent.Runtime, *gateway.Service, *execution.MockConnector, *execution.MockConnector, string, execution.TenantContext) {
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
	client, err := clientsStore.CreateClient(ctx, "agent-co", "Agent Co", "support-rag", 1_000_000, "USD")
	if err != nil {
		t.Fatalf("CreateClient() error = %v", err)
	}
	for _, to := range []string{clients.StatusBuilding, clients.StatusLive} {
		if _, err := clientsStore.Transition(ctx, client.ID, to); err != nil {
			t.Fatalf("Transition() error = %v", err)
		}
	}
	plain, _, err := clientsStore.IssueToken(ctx, client.ID, "agent", []string{"tools:execute", "tool:send"}, time.Hour)
	if err != nil {
		t.Fatalf("IssueToken() error = %v", err)
	}
	_ = plain
	tctx, err := clientsStore.Verify(ctx, plain)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if _, err := vaultStore.Put(ctx, vault.Ref{ClientID: client.ID, Slot: "provider_key", Purpose: "tool-execution"}, []byte("s3cr3t"), nil); err != nil {
		t.Fatalf("vault.Put() error = %v", err)
	}

	low := execution.NewMockConnector("mock-low", execution.MockSuccess)
	sensitive := execution.NewMockConnector("mock-sensitive", execution.MockSuccess)
	cost := int64(10)
	registry := gateway.NewRegistry()
	registry.Register(gateway.Tool{
		Def:           execution.ToolDef{Name: "low_echo", Version: "v1", ConnectorID: "mock-low", RequiredArgs: []string{"text"}, TimeoutMs: 5000, MaxResponseBytes: 4096},
		PolicyOutcome: execution.PolicyAllow, CostMicros: &cost,
	}, low)
	registry.Register(gateway.Tool{
		Def:           execution.ToolDef{Name: "send_message", Version: "v1", ConnectorID: "mock-sensitive", SecretSlot: "provider_key", RequiredArgs: []string{"to", "body"}, TimeoutMs: 5000, MaxResponseBytes: 4096},
		PolicyOutcome: execution.PolicyRequireApproval, CostMicros: &cost,
		RequiredScopes: []string{"tool:send"},
	}, sensitive)

	gw, err := gateway.NewService(dir, vaultStore, clientsStore, registry)
	if err != nil {
		t.Fatalf("gateway.NewService() error = %v", err)
	}
	t.Cleanup(func() { _ = gw.Close() })

	sessStore, err := sessions.Open(filepath.Join(dir, "adk_sessions.db"))
	if err != nil {
		t.Fatalf("sessions.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = sessStore.Close() })

	runtime := &agent.Runtime{Gateway: gw, Sessions: sessStore}
	return runtime, gw, low, sensitive, plain, tctx
}

// Slice 5: permitted tool runs through gateway once; approval-required tool
// pauses with durable pending IDs, then resumes after owner approval.
func TestAgentRuntimePermittedAndApprovalFlows(t *testing.T) {
	ctx := context.Background()
	runtime, gw, low, sensitive, plain, tctx := setupRuntime(t)

	model := &agent.ScriptedModel{Calls: []agent.ScriptedCall{
		{Name: "low_echo", Args: map[string]any{"text": "hello", "idempotency_key": "idem-agent-1"}},
	}}
	result, err := runtime.Execute(ctx, tctx, plain, model, "say hello")
	if err != nil {
		t.Fatalf("Execute(low) error = %v", err)
	}
	if result.Status != "completed" || result.ToolCalls != 1 || low.Calls() != 1 {
		t.Fatalf("result = %+v lowCalls=%d, want completed/1 toolcall/1 provider", result, low.Calls())
	}
	link, err := runtime.Sessions.GetLinkByRun(ctx, result.RunID)
	if err != nil || link.Status != sessions.StatusCompleted {
		t.Fatalf("session link = %+v err=%v, want completed", link, err)
	}
	reconciled, err := runtime.Sessions.ReconcileRun(ctx, result.RunID)
	if err != nil || reconciled.Status != sessions.ReconcileOK {
		t.Fatalf("reconcile = %+v err=%v, want ok", reconciled, err)
	}

	// Sensitive: pauses pending, zero provider calls.
	model2 := &agent.ScriptedModel{Calls: []agent.ScriptedCall{
		{Name: "send_message", Args: map[string]any{"to": "x@y.test", "body": "hi", "idempotency_key": "idem-agent-2"}},
	}}
	result2, err := runtime.Execute(ctx, tctx, plain, model2, "send it")
	if err != nil {
		t.Fatalf("Execute(sensitive) error = %v", err)
	}
	if result2.Status != "waiting_approval" || result2.PendingApproval == "" || sensitive.Calls() != 0 {
		t.Fatalf("result2 = %+v calls=%d, want waiting_approval with pending id/0", result2, sensitive.Calls())
	}

	actor := execution.ActorContext{TenantID: tctx.TenantID, UserID: "owner"}
	if _, err := gw.Approve(ctx, actor, result2.PendingApproval); err != nil {
		t.Fatalf("Approve() error = %v", err)
	}
	if _, err := gw.Dispatch(ctx, actor, result2.PendingStepID); err != nil {
		t.Fatalf("Dispatch() error = %v", err)
	}
	if sensitive.Calls() != 1 {
		t.Fatalf("sensitive calls = %d, want 1 after approval resume", sensitive.Calls())
	}

	// Replay through a fresh agent run with same idempotency key: provider
	// still called once overall (execution replay by key).
	model3 := &agent.ScriptedModel{Calls: []agent.ScriptedCall{
		{Name: "send_message", Args: map[string]any{"to": "x@y.test", "body": "hi", "idempotency_key": "idem-agent-2"}},
	}}
	result3, err := runtime.Execute(ctx, tctx, plain, model3, "send it again")
	if err != nil {
		t.Fatalf("Execute(replay) error = %v", err)
	}
	if sensitive.Calls() != 1 {
		t.Fatalf("sensitive calls after replay = %d, want still 1 (result3=%+v)", sensitive.Calls(), result3)
	}
}
