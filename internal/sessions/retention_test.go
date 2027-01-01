package sessions_test

import (
	"context"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/sessions"
	"google.golang.org/adk/v2/session"
)

// B08: retention deletes only terminal+old (and orphan+old) sessions; recent,
// boundary-exact, protected-status, and unknown-status sessions survive.
func TestB08RetentionCleanupBoundariesAndProtection(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t, t.TempDir())
	user := "cleanup-user"

	mustCreate := func(sessionID, runID, status string) sessions.Ref {
		t.Helper()
		ref := testRef(user, sessionID)
		req := sessions.CreateRequest{Ref: ref, TenantID: "tenant-a", Status: status}
		if runID != "" {
			req.RunID = runID
		}
		if _, err := store.CreateSession(ctx, req); err != nil {
			t.Fatalf("CreateSession(%s) error = %v", sessionID, err)
		}
		return ref
	}
	lastUpdate := func(ref sessions.Ref) time.Time {
		t.Helper()
		info, err := store.GetSession(ctx, ref)
		if err != nil {
			t.Fatalf("GetSession(%s) error = %v", ref.SessionID, err)
		}
		return info.LastUpdateTime
	}

	completedOld := mustCreate("sess-completed-old", "run-completed-old", sessions.StatusCompleted)
	completedBoundary := mustCreate("sess-completed-boundary", "run-completed-boundary", sessions.StatusCompleted)
	protected := map[string]sessions.Ref{}
	for _, status := range []string{
		sessions.StatusActive, sessions.StatusPendingApproval,
		sessions.StatusExecuting, sessions.StatusUncertain,
		sessions.StatusInterrupted, sessions.StatusApproved,
		sessions.StatusWaitingApproval,
	} {
		protected[status] = mustCreate("sess-protected-"+status, "run-protected-"+status, status)
	}
	unknown := mustCreate("sess-unknown-status", "run-unknown-status", "some_future_status")
	orphanOld := mustCreate("sess-orphan-old", "", sessions.StatusActive)
	orphanRecent := mustCreate("sess-orphan-recent", "", sessions.StatusActive)

	// All sessions were created within milliseconds, so sweep order matters:
	// check the exact-boundary and recent cases first (their ages are
	// computed from each session's own LastUpdateTime), then the old sweep.
	sweepBase := lastUpdate(completedOld)

	// Boundary: exactly MaxAge old must be kept.
	boundaryNow := lastUpdate(completedBoundary).Add(time.Hour)
	deleted, err := store.Cleanup(ctx, sessions.RetentionPolicy{
		MaxAge: time.Hour,
		Now:    boundaryNow,
		Scopes: []sessions.Scope{{AppName: sessions.AppName, UserID: user}},
	})
	if err != nil {
		t.Fatalf("Cleanup(boundary) error = %v", err)
	}
	boundaryDeleted := deleted
	if containsRef(deleted, completedBoundary) {
		t.Fatal("Cleanup() deleted boundary session, want kept at exactly MaxAge")
	}
	if _, err := store.GetSession(ctx, completedBoundary); err != nil {
		t.Fatalf("boundary session missing: %v", err)
	}

	// Recent (30m < 1h horizon): kept.
	recentDeleted, err := store.Cleanup(ctx, sessions.RetentionPolicy{
		MaxAge: time.Hour,
		Now:    lastUpdate(orphanRecent).Add(30 * time.Minute),
	})
	if err != nil {
		t.Fatalf("Cleanup(recent) error = %v", err)
	}
	if containsRef(recentDeleted, orphanRecent) {
		t.Fatal("Cleanup() deleted recent orphan, want kept")
	}

	// Old sweep at completedOld's update time + 2h with a 1h horizon:
	// terminal-old and orphan-old are eligible; protected items survive.
	deleted, err = store.Cleanup(ctx, sessions.RetentionPolicy{
		MaxAge: time.Hour,
		Now:    sweepBase.Add(2 * time.Hour),
		Scopes: []sessions.Scope{{AppName: sessions.AppName, UserID: user}},
	})
	if err != nil {
		t.Fatalf("Cleanup() error = %v", err)
	}
	// completedOld/orphanOld may already have been swept by the boundary
	// sweep (both predate the boundary session); accept deletion by either.
	if !containsRef(deleted, completedOld) && !containsRef(boundaryDeleted, completedOld) {
		t.Fatalf("Cleanup() deleted = %v (boundary sweep %v), want completedOld %v deleted", deleted, boundaryDeleted, completedOld)
	}
	if !containsRef(deleted, orphanOld) && !containsRef(boundaryDeleted, orphanOld) {
		t.Fatalf("Cleanup() deleted = %v (boundary sweep %v), want orphanOld %v deleted", deleted, boundaryDeleted, orphanOld)
	}
	if _, err := store.GetSession(ctx, completedOld); err == nil {
		t.Fatal("completedOld session still exists after cleanup, want deleted")
	}
	if _, err := store.GetLinkByRun(ctx, "run-completed-old"); err == nil {
		t.Fatal("completedOld link still exists after cleanup, want deleted")
	}

	// Protected and unknown statuses survive even a far-future sweep.
	farFuture := sweepBase.Add(24 * time.Hour)
	deleted, err = store.Cleanup(ctx, sessions.RetentionPolicy{
		MaxAge: time.Hour,
		Now:    farFuture,
		Scopes: []sessions.Scope{{AppName: sessions.AppName, UserID: user}},
	})
	if err != nil {
		t.Fatalf("Cleanup(far future) error = %v", err)
	}
	for status, ref := range protected {
		if containsRef(deleted, ref) {
			t.Fatalf("Cleanup() deleted protected status %q (%v)", status, ref)
		}
		if _, err := store.GetSession(ctx, ref); err != nil {
			t.Fatalf("protected session %q missing after cleanup: %v", status, err)
		}
	}
	if containsRef(deleted, unknown) {
		t.Fatal("Cleanup() deleted unknown-status session, want kept (fail closed)")
	}
	if _, err := store.GetSession(ctx, unknown); err != nil {
		t.Fatalf("unknown-status session missing after cleanup: %v", err)
	}
	// The boundary session is a terminal completed session; by +24h it is
	// legitimately old and may be deleted. Assert it is gone or kept
	// consistently with its link.
	if _, err := store.GetSession(ctx, completedBoundary); err == nil {
		if _, linkErr := store.GetLinkByRun(ctx, "run-completed-boundary"); linkErr != nil {
			t.Fatalf("boundary session exists without link after cleanup: %v", linkErr)
		}
	}
}

// B08 (stale links): a terminal link whose ADK session is already gone is
// removed once old; a protected stale link is preserved.
func TestB08StaleTerminalLinkRemovedByCleanup(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t, t.TempDir())

	stale := testRef("owner", "sess-stale-link")
	if _, err := store.CreateSession(ctx, sessions.CreateRequest{
		Ref: stale, TenantID: "tenant-a", RunID: "run-stale",
		Status: sessions.StatusCompleted,
	}); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	if err := store.ADKService().Delete(ctx, &session.DeleteRequest{
		AppName: stale.AppName, UserID: stale.UserID, SessionID: stale.SessionID,
	}); err != nil {
		t.Fatalf("ADK Delete() error = %v", err)
	}

	deleted, err := store.Cleanup(ctx, sessions.RetentionPolicy{
		MaxAge: time.Hour,
		Now:    time.Now().Add(2 * time.Hour),
	})
	if err != nil {
		t.Fatalf("Cleanup() error = %v", err)
	}
	if !containsRef(deleted, stale) {
		t.Fatalf("Cleanup() deleted = %v, want stale ref %v", deleted, stale)
	}
	if _, err := store.GetLinkByRun(ctx, "run-stale"); err == nil {
		t.Fatal("stale link still exists after cleanup, want removed")
	}
}
