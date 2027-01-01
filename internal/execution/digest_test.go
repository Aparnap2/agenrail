package execution_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"

	"github.com/Aparnap2/agenrail/internal/execution"
)

// C05 (canonicalization half): determinism across key order, int/float
// representation, and null-vs-absent spelling; sensitivity to order,
// content, and UTF-8 bytes.
func TestC05CanonicalizeDeterminism(t *testing.T) {
	equal := []struct {
		name string
		a, b any
	}{
		{"key order", map[string]any{"b": 2, "a": 1}, map[string]any{"a": 1, "b": 2}},
		{"int vs float", map[string]any{"n": 1}, map[string]any{"n": 1.0}},
		{"json numbers", map[string]any{"n": json.Number("1.0")}, map[string]any{"n": 1}},
		{"null vs absent", map[string]any{"a": nil, "b": 1}, map[string]any{"b": 1}},
		{"nested reorder", map[string]any{"x": map[string]any{"y": 1, "z": []any{1, 2}}}, map[string]any{"x": map[string]any{"z": []any{1, 2}, "y": 1}}},
		{"unicode stable", map[string]any{"s": "héllo-数据"}, map[string]any{"s": "héllo-数据"}},
	}
	for _, tt := range equal {
		t.Run(tt.name, func(t *testing.T) {
			ca, err := execution.Canonicalize(tt.a)
			if err != nil {
				t.Fatalf("Canonicalize(a) error = %v", err)
			}
			cb, err := execution.Canonicalize(tt.b)
			if err != nil {
				t.Fatalf("Canonicalize(b) error = %v", err)
			}
			if ca != cb {
				t.Fatalf("canonical forms differ: %q vs %q", ca, cb)
			}
		})
	}

	different := []struct {
		name string
		a, b any
	}{
		{"array order", map[string]any{"v": []any{1, 2}}, map[string]any{"v": []any{2, 1}}},
		{"value change", map[string]any{"v": 1}, map[string]any{"v": 2}},
		{"present vs absent", map[string]any{"v": 1}, map[string]any{}},
		{"unicode bytes", map[string]any{"s": "héllo"}, map[string]any{"s": "hello"}},
		{"string vs number", map[string]any{"v": "1"}, map[string]any{"v": 1}},
	}
	for _, tt := range different {
		t.Run(tt.name, func(t *testing.T) {
			ca, _ := execution.Canonicalize(tt.a)
			cb, _ := execution.Canonicalize(tt.b)
			if ca == cb {
				t.Fatalf("canonical forms unexpectedly equal: %q", ca)
			}
		})
	}

	if _, err := execution.Canonicalize(map[string]any{"n": math.NaN()}); err == nil {
		t.Fatal("Canonicalize(NaN) error = nil, want error")
	}
	if _, err := execution.Canonicalize(map[string]any{"s": string([]byte{0xff, 0xfe})}); err == nil {
		t.Fatal("Canonicalize(invalid UTF-8) error = nil, want error")
	}
}

// C05 (digest half): the digest covers tenant, tool+version, connector,
// secret slot+version, policy version, canonical args, and exec params.
func TestC05DigestCoversAllExecutionFields(t *testing.T) {
	base := execution.DigestInput{
		TenantID: "tenant-a", ToolName: "send_message", ToolVersion: "v1",
		ConnectorID: "mock-sensitive", ArgsCanonical: `{"body":"hi","to":"x"}`,
		SecretSlot: "provider_key", SecretVersion: "kv1", PolicyVersion: "policy/v1",
		ExecParams: map[string]any{"timeout_ms": int64(5000)},
	}
	baseDigest, err := execution.ComputeDigest(base)
	if err != nil {
		t.Fatalf("ComputeDigest(base) error = %v", err)
	}
	if len(baseDigest) != 64 {
		t.Fatalf("digest length = %d, want 64 hex chars", len(baseDigest))
	}

	mutations := map[string]func(*execution.DigestInput){
		"tenant":       func(d *execution.DigestInput) { d.TenantID = "tenant-b" },
		"tool name":    func(d *execution.DigestInput) { d.ToolName = "other" },
		"tool version": func(d *execution.DigestInput) { d.ToolVersion = "v2" },
		"connector":    func(d *execution.DigestInput) { d.ConnectorID = "other-conn" },
		"args":         func(d *execution.DigestInput) { d.ArgsCanonical = `{"body":"bye","to":"x"}` },
		"secret slot":  func(d *execution.DigestInput) { d.SecretSlot = "other_slot" },
		"secret ver":   func(d *execution.DigestInput) { d.SecretVersion = "kv2" },
		"policy ver":   func(d *execution.DigestInput) { d.PolicyVersion = "policy/v2" },
		"exec params":  func(d *execution.DigestInput) { d.ExecParams = map[string]any{"timeout_ms": int64(9000)} },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			changed := base
			mutate(&changed)
			d, err := execution.ComputeDigest(changed)
			if err != nil {
				t.Fatalf("ComputeDigest() error = %v", err)
			}
			if d == baseDigest {
				t.Fatalf("digest unchanged after %s mutation", name)
			}
		})
	}
}

// C06: mutating any covered field after approval invalidates the approval;
// the provider is never called.
func TestC06MutationAfterApprovalInvalidates(t *testing.T) {
	ctx := context.Background()

	setupPending := func(t *testing.T, mutate func(f *fakes, svc *execution.Service, stepID string)) (*execution.Service, *fakes, execution.Outcome) {
		t.Helper()
		f := newFakes()
		svc, path := openService(t, f)
		outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
			ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-c06",
		})
		if err != nil {
			t.Fatalf("ExecuteTool() error = %v", err)
		}
		if outcome.Status != execution.StatusWaitingApproval {
			t.Fatalf("status = %q, want waiting_approval", outcome.Status)
		}
		_ = path
		mutate(f, svc, outcome.StepID)
		return svc, f, outcome
	}

	assertInvalidated := func(t *testing.T, svc *execution.Service, f *fakes, outcome execution.Outcome, wantErr error) {
		t.Helper()
		_, err := svc.Approve(ctx, actorA, outcome.ApprovalID)
		if !errors.Is(err, wantErr) {
			t.Fatalf("Approve() error = %v, want %v", err, wantErr)
		}
		if got := f.sensitive.Calls(); got != 0 {
			t.Fatalf("provider calls = %d, want 0 after mutation", got)
		}
		step, getErr := svc.GetStep(ctx, "tenant-a", outcome.StepID)
		if getErr != nil {
			t.Fatalf("GetStep() error = %v", getErr)
		}
		if step.Status == execution.StatusApproved || step.Status == execution.StatusSucceeded {
			t.Fatalf("step status = %q after mutation, want invalidated terminal (failed/expired)", step.Status)
		}
		// Dispatch after invalidation must also refuse without a call.
		if _, err := svc.Dispatch(ctx, actorA, outcome.StepID); err == nil {
			t.Fatal("Dispatch() after invalidation error = nil, want error")
		}
		if got := f.sensitive.Calls(); got != 0 {
			t.Fatalf("provider calls = %d after invalidated dispatch, want 0", got)
		}
	}

	t.Run("args tampered in ledger", func(t *testing.T) {
		f := newFakes()
		svc, path := openService(t, f)
		outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
			ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-c06-args",
		})
		if err != nil {
			t.Fatalf("ExecuteTool() error = %v", err)
		}
		changed, _ := execution.Canonicalize(map[string]any{"body": "TAMPERED", "to": "client@example.test"})
		tamperStepField(t, path, outcome.StepID, "args_canonical", changed)
		assertInvalidated(t, svc, f, outcome, execution.ErrDigestMismatch)
	})

	t.Run("tool version bumped", func(t *testing.T) {
		svc, f, outcome := setupPending(t, func(f *fakes, _ *execution.Service, _ string) {
			def := sensTool
			def.Version = "v2"
			f.registry.Set(def)
		})
		assertInvalidated(t, svc, f, outcome, execution.ErrDigestMismatch)
	})

	t.Run("policy version bumped", func(t *testing.T) {
		svc, f, outcome := setupPending(t, func(f *fakes, _ *execution.Service, _ string) {
			f.policy.Set("send_message", execution.PolicyDecision{Outcome: execution.PolicyRequireApproval, PolicyVersion: "policy/v2"})
		})
		assertInvalidated(t, svc, f, outcome, execution.ErrDigestMismatch)
	})

	t.Run("secret version bumped", func(t *testing.T) {
		svc, f, outcome := setupPending(t, func(f *fakes, _ *execution.Service, _ string) {
			f.secrets.Set(execution.SecretInfo{Slot: "provider_key", Version: "kv2", Status: "active", Value: secretSentinel})
		})
		assertInvalidated(t, svc, f, outcome, execution.ErrDigestMismatch)
	})

	t.Run("exec params changed", func(t *testing.T) {
		svc, f, outcome := setupPending(t, func(f *fakes, _ *execution.Service, _ string) {
			def := sensTool
			def.TimeoutMs = 9000
			f.registry.Set(def)
		})
		assertInvalidated(t, svc, f, outcome, execution.ErrDigestMismatch)
	})
}
