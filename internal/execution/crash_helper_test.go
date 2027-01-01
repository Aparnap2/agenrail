//go:build unix

package execution_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/execution"
)

// poc3CrashHelperFatal exits immediately with a distinctive code.
func poc3CrashHelperFatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "poc3 crash helper: "+format+"\n", args...)
	os.Exit(3)
}

// TestPoC3CrashHelperProcess runs only as a subprocess (env gate): it creates
// a sensitive pending approval, records step/approval IDs to the ready file,
// then sleeps so the parent can SIGKILL it with the approval still pending.
func TestPoC3CrashHelperProcess(t *testing.T) {
	if os.Getenv("AGENRAIL_POC3_CRASH") != "1" {
		t.Skip("poc3 crash helper process only")
	}
	dir := os.Getenv("AGENRAIL_POC3_CRASH_DATA_DIR")
	readyPath := os.Getenv("AGENRAIL_POC3_CRASH_READY")
	if dir == "" || readyPath == "" {
		t.Skip("poc3 crash helper environment is incomplete")
	}

	f := newFakes()
	svc, err := execution.Open(filepath.Join(dir, "poc3.db"), f.deps, execution.WithForbiddenValues(secretSentinel))
	if err != nil {
		poc3CrashHelperFatal("open service: %v", err)
	}
	outcome, err := svc.ExecuteTool(context.Background(), ctxA, execution.Request{
		RunID: "run-c09-sigkill", ToolName: "send_message", Args: sensArgs(),
		IdempotencyKey: "idem-c09-sigkill",
	})
	if err != nil {
		poc3CrashHelperFatal("execute sensitive: %v", err)
	}
	if outcome.Status != execution.StatusWaitingApproval {
		poc3CrashHelperFatal("status = %q, want waiting_approval", outcome.Status)
	}
	content := outcome.StepID + "\n" + outcome.ApprovalID + "\n"
	if err := os.WriteFile(readyPath, []byte(content), 0o644); err != nil {
		poc3CrashHelperFatal("write ready: %v", err)
	}
	for {
		time.Sleep(time.Hour)
	}
}
