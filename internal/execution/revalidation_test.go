package execution_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Aparnap2/agenrail/internal/execution"
)

// C07: immediate pre-dispatch revalidation blocks dispatch when any checked
// input changed after approval: policy, budget, secret, token/tenant,
// tool registry, and expiry.
func TestC07PreDispatchRevalidationBlocks(t *testing.T) {
	ctx := context.Background()

	approvedStep := func(t *testing.T, f *fakes, svc *execution.Service, key string) execution.Outcome {
		t.Helper()
		outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
			ToolName: "send_message", Args: sensArgs(), IdempotencyKey: key,
		})
		if err != nil {
			t.Fatalf("ExecuteTool() error = %v", err)
		}
		if _, err := svc.Approve(ctx, actorA, outcome.ApprovalID); err != nil {
			t.Fatalf("Approve() error = %v", err)
		}
		return outcome
	}
	assertBlocked := func(t *testing.T, svc *execution.Service, f *fakes, outcome execution.Outcome) {
		t.Helper()
		if _, err := svc.Dispatch(ctx, actorA, outcome.StepID); err == nil {
			t.Fatal("Dispatch() error = nil, want revalidation block")
		}
		if got := f.sensitive.Calls(); got != 0 {
			t.Fatalf("provider calls = %d, want 0 when revalidation blocks", got)
		}
	}

	t.Run("policy flips to deny", func(t *testing.T) {
		f := newFakes()
		svc, _ := openService(t, f)
		outcome := approvedStep(t, f, svc, "idem-c07-policy")
		f.policy.Set("send_message", execution.PolicyDecision{Outcome: execution.PolicyDeny, PolicyVersion: "policy/v1", Reason: "now denied"})
		assertBlocked(t, svc, f, outcome)
	})

	t.Run("budget exhausted", func(t *testing.T) {
		f := newFakes()
		svc, _ := openService(t, f)
		outcome := approvedStep(t, f, svc, "idem-c07-budget")
		f.budgets.SetExhausted(true)
		assertBlocked(t, svc, f, outcome)
		step, err := svc.GetStep(ctx, "tenant-a", outcome.StepID)
		if err != nil || step.Status != execution.StatusFailed {
			t.Fatalf("step after budget block = %+v err=%v, want failed (pre-dispatch)", step, err)
		}
	})

	t.Run("secret revoked", func(t *testing.T) {
		f := newFakes()
		svc, _ := openService(t, f)
		outcome := approvedStep(t, f, svc, "idem-c07-secret")
		f.secrets.Set(execution.SecretInfo{Slot: "provider_key", Version: "kv1", Status: "revoked", Value: secretSentinel})
		assertBlocked(t, svc, f, outcome)
	})

	t.Run("tool deregistered", func(t *testing.T) {
		f := newFakes()
		svc, _ := openService(t, f)
		outcome := approvedStep(t, f, svc, "idem-c07-tool")
		f.registry.Remove("send_message")
		assertBlocked(t, svc, f, outcome)
	})

	t.Run("wrong tenant actor", func(t *testing.T) {
		f := newFakes()
		svc, _ := openService(t, f)
		outcome := approvedStep(t, f, svc, "idem-c07-tenant")
		if _, err := svc.Dispatch(ctx, actorB, outcome.StepID); err == nil {
			t.Fatal("Dispatch(wrong tenant) error = nil, want block")
		}
		if f.sensitive.Calls() != 0 {
			t.Fatalf("calls = %d, want 0", f.sensitive.Calls())
		}
		// The rightful owner can still dispatch afterwards.
		if _, err := svc.Dispatch(ctx, actorA, outcome.StepID); err != nil {
			t.Fatalf("Dispatch(right tenant) after wrong-tenant attempt error = %v", err)
		}
		if f.sensitive.Calls() != 1 {
			t.Fatalf("calls = %d, want 1", f.sensitive.Calls())
		}
	})

	t.Run("empty tenant context", func(t *testing.T) {
		f := newFakes()
		svc, _ := openService(t, f)
		if _, err := svc.ExecuteTool(ctx, execution.TenantContext{}, execution.Request{
			ToolName: "low_echo", Args: map[string]any{"text": "x"}, IdempotencyKey: "idem-c07-notenant",
		}); !errors.Is(err, execution.ErrMissingTenant) {
			t.Fatalf("ExecuteTool(no tenant) error = %v, want ErrMissingTenant", err)
		}
		if f.low.Calls() != 0 {
			t.Fatalf("calls = %d, want 0", f.low.Calls())
		}
	})

	t.Run("approval expired before dispatch", func(t *testing.T) {
		f := newFakes()
		clock := testClock()
		svc, _ := openService(t, f, execution.WithClock(clock.now))
		outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
			ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-c07-expire",
		})
		if err != nil {
			t.Fatalf("ExecuteTool() error = %v", err)
		}
		if _, err := svc.Approve(ctx, actorA, outcome.ApprovalID); err != nil {
			t.Fatalf("Approve() error = %v", err)
		}
		clock.advance(2 * timeHour)
		assertBlocked(t, svc, f, outcome)
		step, err := svc.GetStep(ctx, "tenant-a", outcome.StepID)
		if err != nil {
			t.Fatalf("GetStep() error = %v", err)
		}
		if step.Status != execution.StatusExpired {
			t.Fatalf("step status = %q, want expired", step.Status)
		}
	})

	t.Run("schema requires new arg", func(t *testing.T) {
		f := newFakes()
		svc, _ := openService(t, f)
		outcome := approvedStep(t, f, svc, "idem-c07-schema")
		def := sensTool
		def.RequiredArgs = []string{"to", "body", "channel"}
		f.registry.Set(def)
		assertBlocked(t, svc, f, outcome)
	})
}
