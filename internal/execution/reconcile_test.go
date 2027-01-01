package execution_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/execution"
)

// C10 + C15: ambiguous provider outcomes become uncertain (never blind
// retry); reconciliation resolves them from provider status; redispatch
// with the same idempotency key produces at most one side effect;
// deterministic errors become failed with sanitized errors.
func TestC10AmbiguousTimeoutReconcilesWithoutDuplicate(t *testing.T) {
	ctx := context.Background()
	f := newFakes()
	f.low.SetBehavior(execution.MockAmbiguousAfterSideEffect)
	svc, _ := openService(t, f)

	outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
		ToolName: "low_echo", Args: map[string]any{"text": "x"}, IdempotencyKey: "idem-c10-amb",
	})
	if err != nil {
		t.Fatalf("ExecuteTool() error = %v", err)
	}
	if outcome.Status != execution.StatusUncertain {
		t.Fatalf("status = %q, want uncertain after ambiguous timeout", outcome.Status)
	}
	if f.low.Calls() != 1 || f.low.SideEffectCount("idem-c10-amb") != 1 {
		t.Fatalf("calls=%d sideEffects=%d, want 1/1", f.low.Calls(), f.low.SideEffectCount("idem-c10-amb"))
	}

	// Blind redispatch is refused.
	if _, err := svc.Dispatch(ctx, actorA, outcome.StepID); !errors.Is(err, execution.ErrUncertainRequiresReconcile) {
		t.Fatalf("Dispatch(uncertain) error = %v, want ErrUncertainRequiresReconcile", err)
	}
	if f.low.Calls() != 1 {
		t.Fatalf("calls = %d after refused redispatch, want 1", f.low.Calls())
	}

	// Reconciliation from provider status resolves succeeded.
	reconciled, err := svc.Reconcile(ctx, actorA, outcome.StepID)
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if reconciled.Status != execution.StatusSucceeded {
		t.Fatalf("reconciled status = %q, want succeeded", reconciled.Status)
	}
	if f.low.Calls() != 1 {
		t.Fatalf("calls = %d after reconcile, want 1", f.low.Calls())
	}
}

func TestC10UnknownOutcomeStaysUncertainThenSameKeyRedispatchDedupes(t *testing.T) {
	ctx := context.Background()
	f := newFakes()
	f.low.SetBehavior(execution.MockAmbiguousNoSideEffect)
	svc, _ := openService(t, f)

	outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
		ToolName: "low_echo", Args: map[string]any{"text": "x"}, IdempotencyKey: "idem-c10-unknown",
	})
	if err != nil {
		t.Fatalf("ExecuteTool() error = %v", err)
	}
	if outcome.Status != execution.StatusUncertain {
		t.Fatalf("status = %q, want uncertain", outcome.Status)
	}

	reconciled, err := svc.Reconcile(ctx, actorA, outcome.StepID)
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if reconciled.Status != execution.StatusUncertain {
		t.Fatalf("reconciled status = %q, want still uncertain (provider unknown)", reconciled.Status)
	}

	// Same-key redispatch while the provider still faults ambiguously:
	// another call, zero side effects, back to uncertain. No duplicate.
	if _, err := svc.RedispatchUncertain(ctx, actorA, outcome.StepID); err != nil {
		t.Fatalf("RedispatchUncertain() error = %v", err)
	}
	step, err := svc.GetStep(ctx, "tenant-a", outcome.StepID)
	if err != nil || step.Status != execution.StatusUncertain {
		t.Fatalf("step after ambiguous redispatch = %+v err=%v, want uncertain", step, err)
	}
	if f.low.SideEffectCount("idem-c10-unknown") != 0 {
		t.Fatalf("side effects = %d, want 0", f.low.SideEffectCount("idem-c10-unknown"))
	}

	// Provider recovers: same-key redispatch succeeds with one side effect.
	f.low.SetBehavior(execution.MockSuccess)
	result, err := svc.RedispatchUncertain(ctx, actorA, outcome.StepID)
	if err != nil {
		t.Fatalf("RedispatchUncertain(recovered) error = %v", err)
	}
	if result.Status != execution.StatusSucceeded {
		t.Fatalf("status = %q, want succeeded", result.Status)
	}
	if got := f.low.SideEffectCount("idem-c10-unknown"); got != 1 {
		t.Fatalf("side effects = %d, want exactly 1", got)
	}
}

func TestC15DeterministicErrorBecomesFailedSanitized(t *testing.T) {
	ctx := context.Background()
	f := newFakes()
	f.low.SetBehavior(execution.MockDeterministicError)
	svc, _ := openService(t, f)

	outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
		ToolName: "low_echo", Args: map[string]any{"text": "x"}, IdempotencyKey: "idem-c15-det",
	})
	if err != nil {
		t.Fatalf("ExecuteTool() error = %v", err)
	}
	if outcome.Status != execution.StatusFailed {
		t.Fatalf("status = %q, want failed for deterministic provider error", outcome.Status)
	}
	if f.low.SideEffectCount("idem-c15-det") != 0 {
		t.Fatal("deterministic failure recorded a side effect, want 0")
	}

	// Terminal: replay returns the failed outcome without another call.
	replay, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
		ToolName: "low_echo", Args: map[string]any{"text": "x"}, IdempotencyKey: "idem-c15-det",
	})
	if err != nil || replay.Status != execution.StatusFailed || f.low.Calls() != 1 {
		t.Fatalf("replay = %+v err=%v calls=%d, want failed/nil/1", replay, err, f.low.Calls())
	}
}

func TestC15ContextTimeoutBecomesUncertain(t *testing.T) {
	ctx := context.Background()
	f := newFakes()
	f.low.SetBehavior(execution.MockBlock)
	svc, _ := openService(t, f)

	callCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	outcome, err := svc.ExecuteTool(callCtx, ctxA, execution.Request{
		ToolName: "low_echo", Args: map[string]any{"text": "x"}, IdempotencyKey: "idem-c15-timeout",
	})
	if err != nil {
		t.Fatalf("ExecuteTool() error = %v", err)
	}
	if outcome.Status != execution.StatusUncertain {
		t.Fatalf("status = %q, want uncertain after provider timeout", outcome.Status)
	}
	if f.low.Calls() != 1 {
		t.Fatalf("calls = %d, want 1", f.low.Calls())
	}
}
