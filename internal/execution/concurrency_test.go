package execution_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/execution"
)

// C04 (dispatch race): concurrent Dispatch on one approved step produces
// exactly one provider call; concurrent duplicate requests replay one step.
func TestC04ConcurrentDispatchAtMostOnce(t *testing.T) {
	ctx := context.Background()
	f := newFakes()
	svc, _ := openService(t, f)

	outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
		ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-c04-dispatch",
	})
	if err != nil {
		t.Fatalf("ExecuteTool() error = %v", err)
	}
	if _, err := svc.Approve(ctx, actorA, outcome.ApprovalID); err != nil {
		t.Fatalf("Approve() error = %v", err)
	}

	const racers = 10
	var wg sync.WaitGroup
	errs := make(chan error, racers)
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.Dispatch(ctx, actorA, outcome.StepID)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	for err := range errs {
		if err == nil {
			successes++
		}
	}
	if got := f.sensitive.Calls(); got != 1 {
		t.Fatalf("provider calls = %d, want exactly 1 under %d concurrent dispatches", got, racers)
	}
	step, err := svc.GetStep(ctx, "tenant-a", outcome.StepID)
	if err != nil || step.Status != execution.StatusSucceeded {
		t.Fatalf("step = %+v err=%v, want succeeded", step, err)
	}
	_ = successes

	// Duplicate low-risk requests (sequential + concurrent) share one step.
	f2 := newFakes()
	svc2, _ := openService(t, f2)
	var wg2 sync.WaitGroup
	stepIDs := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg2.Add(1)
		go func() {
			defer wg2.Done()
			out, err := svc2.ExecuteTool(ctx, ctxA, execution.Request{
				ToolName: "low_echo", Args: map[string]any{"text": "once"},
				IdempotencyKey: "idem-c04-dup",
			})
			if err != nil {
				stepIDs <- "ERR:" + err.Error()
				return
			}
			stepIDs <- out.StepID
		}()
	}
	wg2.Wait()
	close(stepIDs)
	seen := map[string]bool{}
	for id := range stepIDs {
		seen[id] = true
	}
	if len(seen) != 1 {
		t.Fatalf("concurrent duplicate requests produced steps %v, want exactly 1", seen)
	}
	if got := f2.low.Calls(); got != 1 {
		t.Fatalf("low provider calls = %d, want 1", got)
	}
}

// C04 (approve-vs-reject race): exactly one decision wins per approval;
// the step ends consistent with the winning decision.
func TestC04ApproveVsRejectRaceSingleDecision(t *testing.T) {
	ctx := context.Background()
	for trial := 0; trial < 10; trial++ {
		f := newFakes()
		svc, _ := openService(t, f)
		outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
			ToolName: "send_message", Args: sensArgs(),
			IdempotencyKey: fmt.Sprintf("idem-c04-race-%d", trial),
		})
		if err != nil {
			t.Fatalf("trial %d ExecuteTool() error = %v", trial, err)
		}

		var wg sync.WaitGroup
		results := make(chan string, 2)
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, err := svc.Approve(ctx, actorA, outcome.ApprovalID)
			if err == nil {
				results <- "approved"
			} else {
				results <- "approve-err"
			}
		}()
		go func() {
			defer wg.Done()
			_, err := svc.Reject(ctx, actorA, outcome.ApprovalID)
			if err == nil {
				results <- "rejected"
			} else {
				results <- "reject-err"
			}
		}()
		wg.Wait()
		close(results)
		wins := 0
		for r := range results {
			if r == "approved" || r == "rejected" {
				wins++
			}
		}
		if wins != 1 {
			t.Fatalf("trial %d: winning decisions = %d, want exactly 1", trial, wins)
		}

		step, err := svc.GetStep(ctx, "tenant-a", outcome.StepID)
		if err != nil {
			t.Fatalf("trial %d GetStep() error = %v", trial, err)
		}
		switch step.Status {
		case execution.StatusApproved:
			if _, err := svc.Dispatch(ctx, actorA, outcome.StepID); err != nil {
				t.Fatalf("trial %d Dispatch(approved) error = %v", trial, err)
			}
			if f.sensitive.Calls() != 1 {
				t.Fatalf("trial %d calls = %d, want 1 (approved won)", trial, f.sensitive.Calls())
			}
		case execution.StatusRejected:
			if _, err := svc.Dispatch(ctx, actorA, outcome.StepID); !errors.Is(err, execution.ErrNotDispatchable) {
				t.Fatalf("trial %d Dispatch(rejected) error = %v, want ErrNotDispatchable", trial, err)
			}
			if f.sensitive.Calls() != 0 {
				t.Fatalf("trial %d calls = %d, want 0 (rejected won)", trial, f.sensitive.Calls())
			}
		default:
			t.Fatalf("trial %d step status = %q, want approved or rejected only", trial, step.Status)
		}
	}
}

// C08: no database write transaction is held during the provider call. The
// provider blocks; a write from a separate connection must commit meanwhile.
func TestC08NoTransactionHeldDuringProviderCall(t *testing.T) {
	ctx := context.Background()
	f := newFakes()
	f.sensitive.SetBehavior(execution.MockBlock)
	svc, path := openService(t, f)

	outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
		ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-c08",
	})
	if err != nil {
		t.Fatalf("ExecuteTool() error = %v", err)
	}
	if _, err := svc.Approve(ctx, actorA, outcome.ApprovalID); err != nil {
		t.Fatalf("Approve() error = %v", err)
	}

	dispatchDone := make(chan error, 1)
	go func() {
		_, err := svc.Dispatch(ctx, actorA, outcome.StepID)
		dispatchDone <- err
	}()

	// Wait until the provider call is in flight.
	select {
	case <-f.sensitive.Entered():
	case <-time.After(10 * time.Second):
		t.Fatal("provider call never entered")
	}

	// A separate connection must be able to write and commit while the
	// provider call is blocked.
	writeDone := make(chan error, 1)
	go func() {
		db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
		if err != nil {
			writeDone <- err
			return
		}
		defer func() { _ = db.Close() }()
		_, err = db.Exec(
			"INSERT INTO audit_events_proto (tenant_id, run_id, step_id, event_type, detail, created_at) VALUES (?, ?, ?, ?, ?, ?)",
			"tenant-a", outcome.RunID, outcome.StepID, "concurrent_probe", `{"probe":true}`, time.Now().UTC(),
		)
		writeDone <- err
	}()
	select {
	case err := <-writeDone:
		if err != nil {
			t.Fatalf("concurrent write while provider blocked error = %v (transaction held?)", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("concurrent write blocked for 10s while provider call in flight — transaction held during provider call")
	}

	f.sensitive.Release()
	if err := <-dispatchDone; err != nil {
		t.Fatalf("Dispatch() error = %v", err)
	}
	step, err := svc.GetStep(ctx, "tenant-a", outcome.StepID)
	if err != nil || step.Status != execution.StatusSucceeded {
		t.Fatalf("step = %+v err=%v, want succeeded", step, err)
	}
}

// C14: state-machine invariants — illegal transitions are rejected and
// terminal/uncertain states follow the rules.
func TestC14StateMachineInvariants(t *testing.T) {
	ctx := context.Background()
	f := newFakes()
	svc, _ := openService(t, f)

	// Denied tool: terminal, never dispatchable, no approval exists.
	denied, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
		ToolName: "admin_delete", Args: map[string]any{"id": "42"}, IdempotencyKey: "idem-c14-deny",
	})
	if err != nil {
		t.Fatalf("ExecuteTool(denied) error = %v", err)
	}
	if denied.Status != execution.StatusDenied {
		t.Fatalf("denied status = %q, want denied", denied.Status)
	}
	if _, err := svc.Dispatch(ctx, actorA, denied.StepID); !errors.Is(err, execution.ErrNotDispatchable) {
		t.Fatalf("Dispatch(denied) error = %v, want ErrNotDispatchable", err)
	}
	if _, err := svc.Approve(ctx, actorA, "appr-missing"); !errors.Is(err, execution.ErrApprovalNotFound) {
		t.Fatalf("Approve(missing) error = %v, want ErrApprovalNotFound", err)
	}

	// Waiting approval cannot dispatch before a decision.
	pending, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
		ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-c14-pending",
	})
	if err != nil {
		t.Fatalf("ExecuteTool(pending) error = %v", err)
	}
	if _, err := svc.Dispatch(ctx, actorA, pending.StepID); !errors.Is(err, execution.ErrNotDispatchable) {
		t.Fatalf("Dispatch(waiting) error = %v, want ErrNotDispatchable", err)
	}

	// Double decision: second decision loses.
	if _, err := svc.Approve(ctx, actorA, pending.ApprovalID); err != nil {
		t.Fatalf("Approve() error = %v", err)
	}
	if _, err := svc.Reject(ctx, actorA, pending.ApprovalID); !errors.Is(err, execution.ErrAlreadyDecided) {
		t.Fatalf("Reject(after approve) error = %v, want ErrAlreadyDecided", err)
	}
	if _, err := svc.Approve(ctx, actorA, pending.ApprovalID); err != nil {
		t.Fatalf("Approve(again, idempotent) error = %v, want nil", err)
	}

	// Succeed, then terminal invariants: no re-execution via any API.
	if _, err := svc.Dispatch(ctx, actorA, pending.StepID); err != nil {
		t.Fatalf("Dispatch() error = %v", err)
	}
	callsAfterSuccess := f.sensitive.Calls()
	if out, err := svc.Dispatch(ctx, actorA, pending.StepID); err != nil || out.Status != execution.StatusSucceeded {
		t.Fatalf("Dispatch(succeeded) = %+v err=%v, want idempotent succeeded", out, err)
	}
	if out, err := svc.Reconcile(ctx, actorA, pending.StepID); err != nil || out.Status != execution.StatusSucceeded {
		t.Fatalf("Reconcile(succeeded) = %+v err=%v, want succeeded no-op", out, err)
	}
	if f.sensitive.Calls() != callsAfterSuccess {
		t.Fatalf("calls changed after terminal replay: %d -> %d", callsAfterSuccess, f.sensitive.Calls())
	}

	// Uncertain requires reconciliation before any redispatch.
	f2 := newFakes()
	f2.low.SetBehavior(execution.MockAmbiguousAfterSideEffect)
	svc2, _ := openService(t, f2)
	uncertain, err := svc2.ExecuteTool(ctx, ctxA, execution.Request{
		ToolName: "low_echo", Args: map[string]any{"text": "x"}, IdempotencyKey: "idem-c14-uncertain",
	})
	if err != nil {
		t.Fatalf("ExecuteTool(uncertain) error = %v", err)
	}
	if uncertain.Status != execution.StatusUncertain {
		t.Fatalf("status = %q, want uncertain", uncertain.Status)
	}
	if _, err := svc2.Dispatch(ctx, actorA, uncertain.StepID); !errors.Is(err, execution.ErrUncertainRequiresReconcile) {
		t.Fatalf("Dispatch(uncertain) error = %v, want ErrUncertainRequiresReconcile", err)
	}
	if f2.low.Calls() != 1 {
		t.Fatalf("calls = %d, want 1 (no blind retry)", f2.low.Calls())
	}
}
