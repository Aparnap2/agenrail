package sessions_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Aparnap2/agenrail/internal/sessions"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/genai"
)

// B02: an interrupted (detached) run recovers its existing session after
// reopen; it is marked interrupted and flagged for reconciliation instead of
// being silently recreated or blindly resumed.
func TestB02InterruptedRunRecoversExistingSession(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "adk_sessions.db")

	store := openTestStore(t, dir)
	ref := testRef("owner", "sess-b02")
	if _, err := store.CreateSession(ctx, sessions.CreateRequest{
		Ref: ref, TenantID: "tenant-a", RunID: "run-b02", Status: sessions.StatusActive,
	}); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}

	toolCalls := 0
	a, err := llmagent.New(llmagent.Config{
		Name:        "test_agent",
		Description: "gate2 test agent",
		Model:       &fakeModel{},
		Tools:       []tool.Tool{newEchoTool(t, &toolCalls)},
	})
	if err != nil {
		t.Fatalf("llmagent.New() error = %v", err)
	}
	r, err := runner.New(runner.Config{
		AppName: sessions.AppName, Agent: a,
		SessionService: store.ADKService(), AutoCreateSession: true,
	})
	if err != nil {
		t.Fatalf("runner.New() error = %v", err)
	}
	for ev, err := range r.Run(ctx, "owner", "sess-b02", genai.NewContentFromText("hi", genai.RoleUser), agent.RunConfig{}) {
		if err != nil {
			t.Fatalf("run error = %v", err)
		}
		_ = ev
	}
	before, err := store.GetSession(ctx, ref)
	if err != nil {
		t.Fatalf("GetSession() error = %v", err)
	}
	// Simulate detach/crash: close with the link still active.
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	reopened, err := sessions.Open(path)
	if err != nil {
		t.Fatalf("reopen sessions.Open() error = %v", err)
	}
	defer func() { _ = reopened.Close() }()

	result, err := reopened.ReconcileRun(ctx, "run-b02")
	if err != nil {
		t.Fatalf("ReconcileRun() error = %v", err)
	}
	if result.Status != sessions.ReconcileOK {
		t.Fatalf("reconcile status = %q, want %q (existing session recovered, not recreated)", result.Status, sessions.ReconcileOK)
	}

	after, err := reopened.GetSession(ctx, ref)
	if err != nil {
		t.Fatalf("GetSession() after reopen error = %v", err)
	}
	if after.Ref.SessionID != "sess-b02" || after.EventCount != before.EventCount {
		t.Fatalf("recovered session = %+v (before events=%d), want same session/events", after, before.EventCount)
	}

	if err := reopened.MarkInterrupted(ctx, "run-b02"); err != nil {
		t.Fatalf("MarkInterrupted() error = %v", err)
	}
	link, err := reopened.GetLinkByRun(ctx, "run-b02")
	if err != nil {
		t.Fatalf("GetLinkByRun() error = %v", err)
	}
	if link.Status != sessions.StatusInterrupted {
		t.Fatalf("link status = %q, want %q", link.Status, sessions.StatusInterrupted)
	}
	if !sessions.RequiresReconciliation(link.Status) {
		t.Fatalf("RequiresReconciliation(%q) = false, want true", link.Status)
	}
}

// B05 (in-process part): executing/uncertain links require reconciliation
// and are protected from retention. The real SIGKILL subprocess crash is in
// crash_test.go (TestB05CrashDuringExecutionRecovers).
func TestB05ExecutingStateRequiresReconciliation(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t, t.TempDir())

	ref := testRef("owner", "sess-b05-state")
	if _, err := store.CreateSession(ctx, sessions.CreateRequest{
		Ref: ref, TenantID: "tenant-a", RunID: "run-b05-state", Status: sessions.StatusExecuting,
	}); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	link, err := store.GetLinkByRun(ctx, "run-b05-state")
	if err != nil {
		t.Fatalf("GetLinkByRun() error = %v", err)
	}
	if !sessions.RequiresReconciliation(link.Status) {
		t.Fatalf("RequiresReconciliation(%q) = false, want true for executing", link.Status)
	}
	if !sessions.ProtectedStatus(link.Status) {
		t.Fatalf("ProtectedStatus(%q) = false, want true for executing", link.Status)
	}
	if sessions.RequiresReconciliation(sessions.StatusCompleted) {
		t.Fatal("RequiresReconciliation(completed) = true, want false")
	}
}
