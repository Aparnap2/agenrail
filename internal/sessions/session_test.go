package sessions_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Aparnap2/agenrail/internal/sessions"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/genai"
)

// B01: a deterministic fake-model turn with a custom tool persists; after
// close/reopen the session/events are intact and the run link resolves.
func TestB01FakeModelTurnPersistsAcrossReopen(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "adk_sessions.db")

	store := openTestStore(t, dir)
	ref := testRef("owner", "sess-b01")
	if _, err := store.CreateSession(ctx, sessions.CreateRequest{
		Ref: ref, TenantID: "tenant-a", RunID: "run-b01",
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

	events := 0
	functionResponses := 0
	for ev, err := range r.Run(ctx, "owner", "sess-b01", genai.NewContentFromText("say hello", genai.RoleUser), agent.RunConfig{}) {
		if err != nil {
			t.Fatalf("run error = %v", err)
		}
		events++
		if ev.Content != nil {
			for _, p := range ev.Content.Parts {
				if p.FunctionResponse != nil {
					functionResponses++
				}
			}
		}
	}
	if events == 0 || toolCalls != 1 || functionResponses != 1 {
		t.Fatalf("events=%d toolCalls=%d functionResponses=%d, want >0/1/1", events, toolCalls, functionResponses)
	}

	before, err := store.GetSession(ctx, ref)
	if err != nil {
		t.Fatalf("GetSession() before reopen error = %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	reopened, err := sessions.Open(path)
	if err != nil {
		t.Fatalf("reopen sessions.Open() error = %v", err)
	}
	defer func() { _ = reopened.Close() }()

	after, err := reopened.GetSession(ctx, ref)
	if err != nil {
		t.Fatalf("GetSession() after reopen error = %v", err)
	}
	if after.EventCount != before.EventCount || after.EventCount == 0 {
		t.Fatalf("event count before=%d after=%d, want equal and >0", before.EventCount, after.EventCount)
	}

	link, err := reopened.GetLinkByRun(ctx, "run-b01")
	if err != nil {
		t.Fatalf("GetLinkByRun() after reopen error = %v", err)
	}
	if link.Ref != ref || link.TenantID != "tenant-a" {
		t.Fatalf("link after reopen = %+v, want ref %+v tenant-a", link, ref)
	}
	result, err := reopened.ReconcileRun(ctx, "run-b01")
	if err != nil {
		t.Fatalf("ReconcileRun() error = %v", err)
	}
	if result.Status != sessions.ReconcileOK {
		t.Fatalf("ReconcileRun() status = %q, want %q", result.Status, sessions.ReconcileOK)
	}
}

// B03: an ADK session with no Agenrail run link is flagged as an orphan and
// must not be treated as executable; an unknown run reports run_missing.
func TestB03OrphanSessionAndMissingRunDetected(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t, t.TempDir())

	orphan := testRef("owner", "sess-orphan")
	if _, err := store.CreateSession(ctx, sessions.CreateRequest{Ref: orphan}); err != nil {
		t.Fatalf("CreateSession(orphan) error = %v", err)
	}

	result, err := store.ReconcileSession(ctx, orphan)
	if err != nil {
		t.Fatalf("ReconcileSession() error = %v", err)
	}
	if result.Status != sessions.ReconcileOrphanSession {
		t.Fatalf("ReconcileSession() status = %q, want %q", result.Status, sessions.ReconcileOrphanSession)
	}

	result, err = store.ReconcileRun(ctx, "run-does-not-exist")
	if err != nil {
		t.Fatalf("ReconcileRun() error = %v", err)
	}
	if result.Status != sessions.ReconcileRunMissing {
		t.Fatalf("ReconcileRun() status = %q, want %q", result.Status, sessions.ReconcileRunMissing)
	}
}

// B04: a run link whose ADK session is missing (or deleted underneath it)
// reconciles as session_missing and no fresh session is auto-created.
func TestB04RunWithoutSessionFailsClosed(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t, t.TempDir())

	// Link to a session that was never created in ADK.
	missing := testRef("owner", "sess-never-created")
	if err := store.LinkRun(ctx, sessions.Link{
		RunID: "run-b04a", TenantID: "tenant-a", Ref: missing, Status: sessions.StatusActive,
	}); err != nil {
		t.Fatalf("LinkRun() error = %v", err)
	}
	result, err := store.ReconcileRun(ctx, "run-b04a")
	if err != nil {
		t.Fatalf("ReconcileRun() error = %v", err)
	}
	if result.Status != sessions.ReconcileSessionMissing {
		t.Fatalf("ReconcileRun() status = %q, want %q", result.Status, sessions.ReconcileSessionMissing)
	}
	sessionsList, err := store.ListSessions(ctx, sessions.AppName, "owner")
	if err != nil {
		t.Fatalf("ListSessions() error = %v", err)
	}
	if len(sessionsList) != 0 {
		t.Fatalf("ListSessions() = %v, want empty (no silent fresh session)", sessionsList)
	}

	// Create then delete the ADK session underneath a live link.
	ref := testRef("owner", "sess-b04b")
	if _, err := store.CreateSession(ctx, sessions.CreateRequest{
		Ref: ref, TenantID: "tenant-a", RunID: "run-b04b",
	}); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	if err := store.ADKService().Delete(ctx, &session.DeleteRequest{
		AppName: ref.AppName, UserID: ref.UserID, SessionID: ref.SessionID,
	}); err != nil {
		t.Fatalf("ADK Delete() error = %v", err)
	}
	result, err = store.ReconcileRun(ctx, "run-b04b")
	if err != nil {
		t.Fatalf("ReconcileRun() after ADK delete error = %v", err)
	}
	if result.Status != sessions.ReconcileSessionMissing {
		t.Fatalf("ReconcileRun() after ADK delete status = %q, want %q", result.Status, sessions.ReconcileSessionMissing)
	}
}

// B06: an unavailable/corrupt/locked session DB fails closed at Open; there
// is no in-memory fallback.
func TestB06OpenFailsClosedOnBadDatabase(t *testing.T) {
	// Corrupt file.
	dir := t.TempDir()
	path := filepath.Join(dir, "adk_sessions.db")
	if err := writeCorruptFile(path); err != nil {
		t.Fatalf("write corrupt file: %v", err)
	}
	if store, err := sessions.Open(path); err == nil {
		_ = store.Close()
		t.Fatal("Open(corrupt file) error = nil, want fail-closed error")
	}

	// Missing parent directory.
	missing := filepath.Join(t.TempDir(), "no-such-dir", "adk_sessions.db")
	if store, err := sessions.Open(missing); err == nil {
		_ = store.Close()
		t.Fatal("Open(missing dir) error = nil, want fail-closed error")
	}

	// Empty path.
	if store, err := sessions.Open(""); err == nil {
		_ = store.Close()
		t.Fatal("Open(empty path) error = nil, want error")
	}
}

// B09: backup snapshot restores into a fresh store; the restored session
// still maps to its run link and reconciles.
func TestB09BackupRestoreConsistentSnapshot(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store := openTestStore(t, dir)

	ref := testRef("owner", "sess-b09")
	if _, err := store.CreateSession(ctx, sessions.CreateRequest{
		Ref: ref, TenantID: "tenant-a", RunID: "run-b09",
	}); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	// Append one durable event through the ADK service.
	got, err := store.ADKService().Get(ctx, &session.GetRequest{
		AppName: ref.AppName, UserID: ref.UserID, SessionID: ref.SessionID,
	})
	if err != nil {
		t.Fatalf("ADK Get() error = %v", err)
	}
	ev := session.NewEvent(ctx, "inv-b09")
	ev.Author = "user"
	ev.Content = genai.NewContentFromText("hello backup", genai.RoleUser)
	if err := store.ADKService().AppendEvent(ctx, got.Session, ev); err != nil {
		t.Fatalf("AppendEvent() error = %v", err)
	}

	dest := filepath.Join(dir, "backup", "adk_sessions.db")
	if err := store.Backup(ctx, dest); err != nil {
		t.Fatalf("Backup() error = %v", err)
	}
	if err := store.Backup(ctx, dest); err == nil {
		t.Fatal("second Backup() to same destination error = nil, want error")
	}

	restored, err := sessions.Open(dest)
	if err != nil {
		t.Fatalf("Open(restored backup) error = %v", err)
	}
	defer func() { _ = restored.Close() }()

	info, err := restored.GetSession(ctx, ref)
	if err != nil {
		t.Fatalf("GetSession() on restored error = %v", err)
	}
	if info.EventCount != 1 {
		t.Fatalf("restored event count = %d, want 1", info.EventCount)
	}
	result, err := restored.ReconcileRun(ctx, "run-b09")
	if err != nil {
		t.Fatalf("ReconcileRun() on restored error = %v", err)
	}
	if result.Status != sessions.ReconcileOK {
		t.Fatalf("restored reconcile status = %q, want %q", result.Status, sessions.ReconcileOK)
	}
}
