//go:build unix

package sessions_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/sessions"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

// crashHelperFatal exits immediately with a distinctive code and message.
func crashHelperFatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "crash helper: "+format+"\n", args...)
	os.Exit(3)
}

// TestCrashHelperProcess runs only as a subprocess (env gate): it creates a
// session linked to a run in executing state, signals readiness, appends one
// durable event, then sleeps so the parent can SIGKILL it mid-execution.
func TestCrashHelperProcess(t *testing.T) {
	if os.Getenv("AGENRAIL_GATE2_CRASH") != "1" {
		t.Skip("crash helper process only")
	}
	dir := os.Getenv("AGENRAIL_GATE2_CRASH_DATA_DIR")
	readyPath := os.Getenv("AGENRAIL_GATE2_CRASH_READY")
	if dir == "" || readyPath == "" {
		t.Skip("crash helper environment is incomplete")
	}

	store, err := sessions.Open(filepath.Join(dir, "adk_sessions.db"))
	if err != nil {
		crashHelperFatal("open store: %v", err)
	}
	ctx := context.Background()
	ref := sessions.Ref{AppName: sessions.AppName, UserID: "owner", SessionID: "sess-crash-b05"}
	if _, err := store.CreateSession(ctx, sessions.CreateRequest{
		Ref: ref, TenantID: "tenant-a", RunID: "run-crash-b05", Status: sessions.StatusExecuting,
	}); err != nil {
		crashHelperFatal("create session: %v", err)
	}
	// One durable event before the crash point.
	got, err := store.ADKService().Get(ctx, &session.GetRequest{
		AppName: ref.AppName, UserID: ref.UserID, SessionID: ref.SessionID,
	})
	if err != nil {
		crashHelperFatal("get session: %v", err)
	}
	ev := session.NewEvent(ctx, "inv-crash-b05")
	ev.Author = "user"
	ev.Content = genai.NewContentFromText("before crash", genai.RoleUser)
	if err := store.ADKService().AppendEvent(ctx, got.Session, ev); err != nil {
		crashHelperFatal("append event: %v", err)
	}
	if err := os.WriteFile(readyPath, []byte("ready"), 0o644); err != nil {
		crashHelperFatal("write ready: %v", err)
	}
	// Simulate being stuck in provider execution; the parent SIGKILLs us.
	for {
		time.Sleep(time.Hour)
	}
}
