package sessions

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/adk/v2/session"
)

// Tenant-scoped ownership helpers (G2-4 hardening). Every helper requires a
// trusted tenant ID recorded on the link at creation time (server-derived in
// production; see G2-3 token seam). Cross-tenant lookups fail closed with
// the same not-found outcome as missing records, so existence is not leaked.

// GetLinkByRunForTenant returns the link for runID only when it belongs to
// tenantID. A cross-tenant run ID is indistinguishable from a missing one.
func (s *Store) GetLinkByRunForTenant(ctx context.Context, tenantID, runID string) (Link, error) {
	if tenantID == "" {
		return Link{}, errors.New("sessions: tenant id is required")
	}
	link, err := s.GetLinkByRun(ctx, runID)
	if err != nil {
		return Link{}, err
	}
	if link.TenantID != tenantID {
		return Link{}, ErrRunNotFound
	}
	return link, nil
}

// GetSessionForTenant returns a session summary only when its link belongs
// to tenantID. Orphan sessions (no link) and cross-tenant sessions fail
// closed with ErrLinkNotFound.
func (s *Store) GetSessionForTenant(ctx context.Context, tenantID string, ref Ref) (Info, error) {
	if tenantID == "" {
		return Info{}, errors.New("sessions: tenant id is required")
	}
	link, err := s.GetLinkBySession(ctx, ref)
	if err != nil {
		return Info{}, err
	}
	if link.TenantID != tenantID {
		return Info{}, ErrLinkNotFound
	}
	return s.GetSession(ctx, ref)
}

// ReconcileRunForTenant is ReconcileRun scoped to a trusted tenant. A run
// belonging to another tenant reports ReconcileRunMissing.
func (s *Store) ReconcileRunForTenant(ctx context.Context, tenantID, runID string) (ReconcileResult, error) {
	if tenantID == "" {
		return ReconcileResult{}, errors.New("sessions: tenant id is required")
	}
	link, err := s.GetLinkByRunForTenant(ctx, tenantID, runID)
	if errors.Is(err, ErrRunNotFound) {
		return ReconcileResult{Status: ReconcileRunMissing, RunID: runID}, nil
	}
	if err != nil {
		return ReconcileResult{}, err
	}
	result := ReconcileResult{RunID: link.RunID, Ref: link.Ref, LinkStatus: link.Status}
	info, err := s.GetSession(ctx, link.Ref)
	if errors.Is(err, session.ErrNotFound) {
		result.Status = ReconcileSessionMissing
		return result, nil
	}
	if err != nil {
		return ReconcileResult{}, fmt.Errorf("sessions: reconcile run for tenant: %w", err)
	}
	if info.Ref != link.Ref {
		result.Status = ReconcileMismatch
		return result, nil
	}
	result.Status = ReconcileOK
	return result, nil
}

// ReconcileSessionForTenant is ReconcileSession scoped to a trusted tenant:
// another tenant's session reports as missing (never orphan/ok leakage).
func (s *Store) ReconcileSessionForTenant(ctx context.Context, tenantID string, ref Ref) (ReconcileResult, error) {
	if tenantID == "" {
		return ReconcileResult{}, errors.New("sessions: tenant id is required")
	}
	if ref.AppName == "" {
		ref.AppName = AppName
	}
	result := ReconcileResult{Ref: ref}
	link, err := s.GetLinkBySession(ctx, ref)
	if errors.Is(err, ErrLinkNotFound) {
		// Distinguish "session exists but belongs elsewhere / orphan" from
		// "no session" only for the owning tenant; cross-tenant callers get
		// session_missing either way (fail closed, no existence leak).
		if _, getErr := s.GetSession(ctx, ref); getErr == nil {
			// Session exists without a link visible to this tenant. For a
			// tenant with no link at all this is an orphan; the caller
			// cannot tell whether another tenant owns it — which is the
			// point. Report orphan only when the session's user matches
			// no link tenant... simpler and safe: report session_missing
			// for any session not linked to the caller.
			result.Status = ReconcileSessionMissing
			return result, nil
		}
		result.Status = ReconcileSessionMissing
		return result, nil
	}
	if err != nil {
		return ReconcileResult{}, err
	}
	if link.TenantID != tenantID {
		result.Status = ReconcileSessionMissing
		return result, nil
	}
	result.RunID = link.RunID
	result.LinkStatus = link.Status
	if _, err := s.GetSession(ctx, ref); err != nil {
		if errors.Is(err, session.ErrNotFound) {
			result.Status = ReconcileSessionMissing
			return result, nil
		}
		return ReconcileResult{}, fmt.Errorf("sessions: reconcile session for tenant: %w", err)
	}
	result.Status = ReconcileOK
	return result, nil
}
