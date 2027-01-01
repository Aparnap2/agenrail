//go:build unix

package sessions_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/sessions"
)

// B05: a real SIGKILL during execution (session linked, status executing, one
// durable event appended) recovers cleanly: the link and session survive,
// reconcile reports ok with the executing status preserved, reconciliation
// is required before any redispatch, and retention protects the session.
func TestB05CrashDuringExecutionRecovers(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	readyPath := filepath.Join(dir, "ready")

	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashHelperProcess$")
	cmd.Env = append(os.Environ(),
		"AGENRAIL_GATE2_CRASH=1",
		"AGENRAIL_GATE2_CRASH_DATA_DIR="+dir,
		"AGENRAIL_GATE2_CRASH_READY="+readyPath,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start crash helper: %v", err)
	}

	deadline := time.Now().Add(30 * time.Second)
	for {
		if _, err := os.Stat(readyPath); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatalf("crash helper did not signal ready (stdout=%s stderr=%s)", stdout.String(), stderr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}

	if err := cmd.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatalf("SIGKILL crash helper: %v", err)
	}
	waitErr := cmd.Wait()
	exitErr, ok := waitErr.(*exec.ExitError)
	if !ok {
		t.Fatalf("crash helper wait error = %v, want *exec.ExitError (stderr=%s)", waitErr, stderr.String())
	}
	if ws, ok := exitErr.Sys().(syscall.WaitStatus); !ok || !ws.Signaled() || ws.Signal() != syscall.SIGKILL {
		t.Fatalf("crash helper wait state = %#v, want SIGKILL", exitErr.Sys())
	}

	store, err := sessions.Open(filepath.Join(dir, "adk_sessions.db"))
	if err != nil {
		t.Fatalf("reopen after SIGKILL error = %v", err)
	}
	defer func() { _ = store.Close() }()

	ref := sessions.Ref{AppName: sessions.AppName, UserID: "owner", SessionID: "sess-crash-b05"}
	info, err := store.GetSession(ctx, ref)
	if err != nil {
		t.Fatalf("GetSession() after crash error = %v", err)
	}
	if info.EventCount != 1 {
		t.Fatalf("event count after crash = %d, want 1 (durable pre-crash event)", info.EventCount)
	}

	link, err := store.GetLinkByRun(ctx, "run-crash-b05")
	if err != nil {
		t.Fatalf("GetLinkByRun() after crash error = %v", err)
	}
	if link.Status != sessions.StatusExecuting {
		t.Fatalf("link status after crash = %q, want %q preserved", link.Status, sessions.StatusExecuting)
	}
	if !sessions.RequiresReconciliation(link.Status) {
		t.Fatalf("RequiresReconciliation(%q) = false, want true after crash during execution", link.Status)
	}

	result, err := store.ReconcileRun(ctx, "run-crash-b05")
	if err != nil {
		t.Fatalf("ReconcileRun() after crash error = %v", err)
	}
	if result.Status != sessions.ReconcileOK || result.LinkStatus != sessions.StatusExecuting {
		t.Fatalf("reconcile after crash = %+v, want ok/executing", result)
	}

	// Retention must protect the crashed (executing) session even when old.
	deleted, err := store.Cleanup(ctx, sessions.RetentionPolicy{
		MaxAge: time.Hour,
		Now:    time.Now().Add(48 * time.Hour),
	})
	if err != nil {
		t.Fatalf("Cleanup() error = %v", err)
	}
	if containsRef(deleted, ref) {
		t.Fatal("Cleanup() deleted crashed executing session, want protected")
	}
	if _, err := store.GetSession(ctx, ref); err != nil {
		t.Fatalf("crashed session missing after cleanup: %v", err)
	}
}
