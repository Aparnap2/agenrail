//go:build unix

package execution_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/execution"
)

type crashPanic struct{ point string }

func hookPanicAt(target string) func(point string) {
	return func(point string) {
		if point == target {
			panic(crashPanic{point: point})
		}
	}
}

func runExpectCrashPanic(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("expected fault-hook panic, got none")
		}
		if _, ok := r.(crashPanic); !ok {
			t.Fatalf("panic = %T %v, want crashPanic", r, r)
		}
	}()
	fn()
}

func pendingSensitive(t *testing.T, svc *execution.Service, key string) execution.Outcome {
	t.Helper()
	outcome, err := svc.ExecuteTool(context.Background(), ctxA, execution.Request{
		ToolName: "send_message", Args: sensArgs(), IdempotencyKey: key,
	})
	if err != nil {
		t.Fatalf("ExecuteTool(sensitive) error = %v", err)
	}
	if outcome.Status != execution.StatusWaitingApproval {
		t.Fatalf("status = %q, want waiting_approval", outcome.Status)
	}
	return outcome
}

// C09 fault matrix (deterministic fault points): each window recovers to a
// safe state with at most one provider side effect. Plus a real SIGKILL
// subprocess test proving a pending approval survives process death.
func TestC09CrashFaultMatrix(t *testing.T) {
	ctx := context.Background()

	t.Run("crash after pending persisted before approval", func(t *testing.T) {
		f := newFakes()
		svc, path := openService(t, f, execution.WithFaultHook(hookPanicAt("after_request_persisted")))
		runExpectCrashPanic(t, func() {
			_, _ = svc.ExecuteTool(ctx, ctxA, execution.Request{
				ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-c09-w1",
			})
		})
		_ = svc.Close()

		reopened := openServiceAt(t, path, f)
		stepID := queryStepIDByKey(t, path, "tenant-a", "idem-c09-w1")
		step, err := reopened.GetStep(ctx, "tenant-a", stepID)
		if err != nil {
			t.Fatalf("GetStep() error = %v", err)
		}
		if step.Status != execution.StatusWaitingApproval || f.sensitive.Calls() != 0 {
			t.Fatalf("after crash step=%q calls=%d, want waiting_approval/0", step.Status, f.sensitive.Calls())
		}
		if _, err := reopened.Approve(ctx, actorA, step.ApprovalID); err != nil {
			t.Fatalf("Approve() after crash error = %v", err)
		}
		if _, err := reopened.Dispatch(ctx, actorA, stepID); err != nil {
			t.Fatalf("Dispatch() after crash error = %v", err)
		}
		if f.sensitive.Calls() != 1 {
			t.Fatalf("calls = %d, want 1", f.sensitive.Calls())
		}
	})

	t.Run("crash after approval before claim", func(t *testing.T) {
		f := newFakes()
		svc, path := openService(t, f, execution.WithFaultHook(hookPanicAt("after_approval_decided")))
		outcome := pendingSensitive(t, svc, "idem-c09-w3")
		runExpectCrashPanic(t, func() {
			_, _ = svc.Approve(ctx, actorA, outcome.ApprovalID)
		})
		_ = svc.Close()

		reopened := openServiceAt(t, path, f)
		step, err := reopened.GetStep(ctx, "tenant-a", outcome.StepID)
		if err != nil {
			t.Fatalf("GetStep() error = %v", err)
		}
		if step.Status != execution.StatusApproved || f.sensitive.Calls() != 0 {
			t.Fatalf("after crash step=%q calls=%d, want approved/0", step.Status, f.sensitive.Calls())
		}
		if _, err := reopened.Dispatch(ctx, actorA, outcome.StepID); err != nil {
			t.Fatalf("Dispatch() error = %v", err)
		}
		if _, err := reopened.Dispatch(ctx, actorA, outcome.StepID); err != nil {
			t.Fatalf("second Dispatch() error = %v", err)
		}
		if f.sensitive.Calls() != 1 {
			t.Fatalf("calls = %d, want exactly 1 (no duplicate after crash)", f.sensitive.Calls())
		}
	})

	t.Run("crash after claim before provider", func(t *testing.T) {
		f := newFakes()
		svc, path := openService(t, f, execution.WithFaultHook(hookPanicAt("after_claim")))
		outcome := pendingSensitive(t, svc, "idem-c09-w4")
		if _, err := svc.Approve(ctx, actorA, outcome.ApprovalID); err != nil {
			t.Fatalf("Approve() error = %v", err)
		}
		runExpectCrashPanic(t, func() {
			_, _ = svc.Dispatch(ctx, actorA, outcome.StepID)
		})
		_ = svc.Close()

		reopened := openServiceAt(t, path, f)
		step, err := reopened.GetStep(ctx, "tenant-a", outcome.StepID)
		if err != nil {
			t.Fatalf("GetStep() error = %v", err)
		}
		if step.Status != execution.StatusExecuting || f.sensitive.Calls() != 0 {
			t.Fatalf("after crash step=%q calls=%d, want executing/0", step.Status, f.sensitive.Calls())
		}
		// Reconcile marks the stuck executing step uncertain (provider
		// unknown), then same-key redispatch executes exactly once.
		reconciled, err := reopened.Reconcile(ctx, actorA, outcome.StepID)
		if err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		if reconciled.Status != execution.StatusUncertain {
			t.Fatalf("reconciled status = %q, want uncertain", reconciled.Status)
		}
		result, err := reopened.RedispatchUncertain(ctx, actorA, outcome.StepID)
		if err != nil {
			t.Fatalf("RedispatchUncertain() error = %v", err)
		}
		if result.Status != execution.StatusSucceeded || f.sensitive.Calls() != 1 || f.sensitive.SideEffectCount("idem-c09-w4") != 1 {
			t.Fatalf("after recovery status=%q calls=%d sideEffects=%d, want succeeded/1/1",
				result.Status, f.sensitive.Calls(), f.sensitive.SideEffectCount("idem-c09-w4"))
		}
	})

	t.Run("crash after provider success before recording", func(t *testing.T) {
		f := newFakes()
		svc, path := openService(t, f, execution.WithFaultHook(hookPanicAt("after_provider_before_record")))
		outcome := pendingSensitive(t, svc, "idem-c09-w5")
		if _, err := svc.Approve(ctx, actorA, outcome.ApprovalID); err != nil {
			t.Fatalf("Approve() error = %v", err)
		}
		runExpectCrashPanic(t, func() {
			_, _ = svc.Dispatch(ctx, actorA, outcome.StepID)
		})
		_ = svc.Close()

		reopened := openServiceAt(t, path, f)
		if f.sensitive.Calls() != 1 || f.sensitive.SideEffectCount("idem-c09-w5") != 1 {
			t.Fatalf("after crash calls=%d sideEffects=%d, want 1/1 (provider already acted)",
				f.sensitive.Calls(), f.sensitive.SideEffectCount("idem-c09-w5"))
		}
		reconciled, err := reopened.Reconcile(ctx, actorA, outcome.StepID)
		if err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		if reconciled.Status != execution.StatusSucceeded {
			t.Fatalf("reconciled status = %q, want succeeded adopted from provider status", reconciled.Status)
		}
		if f.sensitive.Calls() != 1 {
			t.Fatalf("calls = %d after reconcile, want still 1 (no blind retry)", f.sensitive.Calls())
		}
	})

	t.Run("crash after ambiguous provider response before recording", func(t *testing.T) {
		f := newFakes()
		f.sensitive.SetBehavior(execution.MockAmbiguousAfterSideEffect)
		svc, path := openService(t, f, execution.WithFaultHook(hookPanicAt("after_provider_before_record")))
		outcome := pendingSensitive(t, svc, "idem-c09-w6")
		if _, err := svc.Approve(ctx, actorA, outcome.ApprovalID); err != nil {
			t.Fatalf("Approve() error = %v", err)
		}
		runExpectCrashPanic(t, func() {
			_, _ = svc.Dispatch(ctx, actorA, outcome.StepID)
		})
		_ = svc.Close()

		reopened := openServiceAt(t, path, f)
		reconciled, err := reopened.Reconcile(ctx, actorA, outcome.StepID)
		if err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		if reconciled.Status != execution.StatusSucceeded || f.sensitive.Calls() != 1 {
			t.Fatalf("reconciled=%q calls=%d, want succeeded/1 (uncertain-window recovered via status)", reconciled.Status, f.sensitive.Calls())
		}
	})

	t.Run("crash after recording before delivery replays stored result", func(t *testing.T) {
		f := newFakes()
		svc, path := openService(t, f, execution.WithFaultHook(hookPanicAt("after_record")))
		outcome := pendingSensitive(t, svc, "idem-c09-w7")
		if _, err := svc.Approve(ctx, actorA, outcome.ApprovalID); err != nil {
			t.Fatalf("Approve() error = %v", err)
		}
		runExpectCrashPanic(t, func() {
			_, _ = svc.Dispatch(ctx, actorA, outcome.StepID)
		})
		_ = svc.Close()

		reopened := openServiceAt(t, path, f)
		replay, err := reopened.ExecuteTool(ctx, ctxA, execution.Request{
			ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-c09-w7",
		})
		if err != nil {
			t.Fatalf("replay ExecuteTool() error = %v", err)
		}
		if replay.Status != execution.StatusSucceeded || replay.StepID != outcome.StepID {
			t.Fatalf("replay = %+v, want stored succeeded/%s", replay, outcome.StepID)
		}
		if f.sensitive.Calls() != 1 {
			t.Fatalf("calls = %d, want 1 (replay must not redispatch)", f.sensitive.Calls())
		}
	})
}

// C09 (real crash): SIGKILL a subprocess holding a pending approval; after
// reopen the approval is still decidable and dispatch happens exactly once.
func TestC09SIGKILLPendingApprovalSurvives(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	readyPath := filepath.Join(dir, "ready")

	cmd := exec.Command(os.Args[0], "-test.run=^TestPoC3CrashHelperProcess$")
	cmd.Env = append(os.Environ(),
		"AGENRAIL_POC3_CRASH=1",
		"AGENRAIL_POC3_CRASH_DATA_DIR="+dir,
		"AGENRAIL_POC3_CRASH_READY="+readyPath,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start crash helper: %v", err)
	}

	var ids []string
	deadline := time.Now().Add(30 * time.Second)
	for {
		data, err := os.ReadFile(readyPath)
		if err == nil {
			ids = strings.Fields(string(data))
			if len(ids) >= 2 {
				break
			}
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatalf("crash helper never ready (stdout=%s stderr=%s)", stdout.String(), stderr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	stepID, approvalID := ids[0], ids[1]

	if err := cmd.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatalf("SIGKILL helper: %v", err)
	}
	waitErr := cmd.Wait()
	exitErr, ok := waitErr.(*exec.ExitError)
	if !ok {
		t.Fatalf("helper wait error = %v, want *exec.ExitError (stderr=%s)", waitErr, stderr.String())
	}
	if ws, ok := exitErr.Sys().(syscall.WaitStatus); !ok || !ws.Signaled() || ws.Signal() != syscall.SIGKILL {
		t.Fatalf("helper wait state = %#v, want SIGKILL", exitErr.Sys())
	}

	f := newFakes()
	svc := openServiceAt(t, filepath.Join(dir, "poc3.db"), f)
	step, err := svc.GetStep(ctx, "tenant-a", stepID)
	if err != nil {
		t.Fatalf("GetStep() after SIGKILL error = %v", err)
	}
	if step.Status != execution.StatusWaitingApproval {
		t.Fatalf("step status after SIGKILL = %q, want waiting_approval", step.Status)
	}
	if _, err := svc.Approve(ctx, actorA, approvalID); err != nil {
		t.Fatalf("Approve() after SIGKILL error = %v", err)
	}
	result, err := svc.Dispatch(ctx, actorA, stepID)
	if err != nil {
		t.Fatalf("Dispatch() after SIGKILL error = %v", err)
	}
	if result.Status != execution.StatusSucceeded || f.sensitive.Calls() != 1 {
		t.Fatalf("after SIGKILL recovery status=%q calls=%d, want succeeded/1", result.Status, f.sensitive.Calls())
	}
}
