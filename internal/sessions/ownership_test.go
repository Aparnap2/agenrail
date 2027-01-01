package sessions_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Aparnap2/agenrail/internal/sessions"
)

// D04/D03 (sessions): a stored session maps to exactly one tenant/run;
// cross-tenant and mismatched lookups fail closed without leaking existence.
func TestD04SessionOwnershipTenantScoped(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t, t.TempDir())

	refA := testRef("owner-a", "sess-d04-a")
	if _, err := store.CreateSession(ctx, sessions.CreateRequest{
		Ref: refA, TenantID: "tenant-a", RunID: "run-d04-a", Status: sessions.StatusActive,
	}); err != nil {
		t.Fatalf("CreateSession(tenant-a) error = %v", err)
	}
	refB := testRef("owner-b", "sess-d04-b")
	if _, err := store.CreateSession(ctx, sessions.CreateRequest{
		Ref: refB, TenantID: "tenant-b", RunID: "run-d04-b", Status: sessions.StatusActive,
	}); err != nil {
		t.Fatalf("CreateSession(tenant-b) error = %v", err)
	}
	orphan := testRef("owner-a", "sess-d04-orphan")
	if _, err := store.CreateSession(ctx, sessions.CreateRequest{Ref: orphan}); err != nil {
		t.Fatalf("CreateSession(orphan) error = %v", err)
	}

	// Owning tenant resolves.
	if _, err := store.GetSessionForTenant(ctx, "tenant-a", refA); err != nil {
		t.Fatalf("GetSessionForTenant(owner) error = %v", err)
	}
	if _, err := store.GetLinkByRunForTenant(ctx, "tenant-a", "run-d04-a"); err != nil {
		t.Fatalf("GetLinkByRunForTenant(owner) error = %v", err)
	}
	result, err := store.ReconcileRunForTenant(ctx, "tenant-a", "run-d04-a")
	if err != nil || result.Status != sessions.ReconcileOK {
		t.Fatalf("ReconcileRunForTenant(owner) = %+v err=%v, want ok", result, err)
	}
	result, err = store.ReconcileSessionForTenant(ctx, "tenant-a", refA)
	if err != nil || result.Status != sessions.ReconcileOK {
		t.Fatalf("ReconcileSessionForTenant(owner) = %+v err=%v, want ok", result, err)
	}

	// Cross-tenant: every lookup fails closed as missing.
	if _, err := store.GetSessionForTenant(ctx, "tenant-b", refA); !errors.Is(err, sessions.ErrLinkNotFound) {
		t.Fatalf("GetSessionForTenant(cross) error = %v, want ErrLinkNotFound", err)
	}
	if _, err := store.GetLinkByRunForTenant(ctx, "tenant-b", "run-d04-a"); !errors.Is(err, sessions.ErrRunNotFound) {
		t.Fatalf("GetLinkByRunForTenant(cross) error = %v, want ErrRunNotFound", err)
	}
	result, err = store.ReconcileRunForTenant(ctx, "tenant-b", "run-d04-a")
	if err != nil || result.Status != sessions.ReconcileRunMissing {
		t.Fatalf("ReconcileRunForTenant(cross) = %+v err=%v, want run_missing (no leak)", result, err)
	}
	result, err = store.ReconcileSessionForTenant(ctx, "tenant-b", refA)
	if err != nil || result.Status != sessions.ReconcileSessionMissing {
		t.Fatalf("ReconcileSessionForTenant(cross) = %+v err=%v, want session_missing (no leak)", result, err)
	}
	// Tenant-b's own session is invisible to tenant-a and vice versa.
	if _, err := store.GetSessionForTenant(ctx, "tenant-a", refB); !errors.Is(err, sessions.ErrLinkNotFound) {
		t.Fatalf("GetSessionForTenant(reverse cross) error = %v, want ErrLinkNotFound", err)
	}

	// Mismatched run: refA exists but under a different run link than asked.
	// Reconciling run-d04-b as tenant-a must report run_missing (the link
	// exists globally but not for this tenant), and vice versa.
	result, err = store.ReconcileRunForTenant(ctx, "tenant-a", "run-d04-b")
	if err != nil || result.Status != sessions.ReconcileRunMissing {
		t.Fatalf("ReconcileRunForTenant(mismatched) = %+v err=%v, want run_missing", result, err)
	}

	// Orphan session: unscoped reconcile flags it; tenant-scoped lookups by
	// any tenant fail closed (no tenant owns it).
	unscoped, err := store.ReconcileSession(ctx, orphan)
	if err != nil || unscoped.Status != sessions.ReconcileOrphanSession {
		t.Fatalf("ReconcileSession(orphan) = %+v err=%v, want orphan_session", unscoped, err)
	}
	if _, err := store.GetSessionForTenant(ctx, "tenant-a", orphan); !errors.Is(err, sessions.ErrLinkNotFound) {
		t.Fatalf("GetSessionForTenant(orphan) error = %v, want ErrLinkNotFound", err)
	}

	// Missing tenant context fails closed everywhere.
	if _, err := store.GetSessionForTenant(ctx, "", refA); err == nil {
		t.Fatal("GetSessionForTenant(empty tenant) error = nil, want error")
	}
	if _, err := store.GetLinkByRunForTenant(ctx, "", "run-d04-a"); err == nil {
		t.Fatal("GetLinkByRunForTenant(empty tenant) error = nil, want error")
	}
	if _, err := store.ReconcileRunForTenant(ctx, "", "run-d04-a"); err == nil {
		t.Fatal("ReconcileRunForTenant(empty tenant) error = nil, want error")
	}
}
