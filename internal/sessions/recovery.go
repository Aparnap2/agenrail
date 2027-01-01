package sessions

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/adk/v2/session"
)

// ReconcileRun checks one prototype run against the ADK session store.
//
// Outcomes are reported in ReconcileResult.Status; only infrastructure
// failures (closed store, database errors other than not-found) return a
// non-nil error. A missing ADK session is a controlled outcome
// (ReconcileSessionMissing): the caller must not silently create a fresh
// session and continue.
func (s *Store) ReconcileRun(ctx context.Context, runID string) (ReconcileResult, error) {
	if s == nil {
		return ReconcileResult{}, errors.New("sessions: store is not open")
	}
	link, err := s.GetLinkByRun(ctx, runID)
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
		return ReconcileResult{}, fmt.Errorf("sessions: reconcile run %s: %w", runID, err)
	}
	if info.Ref != link.Ref {
		result.Status = ReconcileMismatch
		return result, nil
	}
	result.Status = ReconcileOK
	return result, nil
}

// ReconcileSession checks one ADK session reference against the run links.
// An existing session with no link is an orphan: flagged, never executable.
func (s *Store) ReconcileSession(ctx context.Context, ref Ref) (ReconcileResult, error) {
	if s == nil {
		return ReconcileResult{}, errors.New("sessions: store is not open")
	}
	if ref.AppName == "" {
		ref.AppName = AppName
	}
	result := ReconcileResult{Ref: ref}

	info, err := s.GetSession(ctx, ref)
	if errors.Is(err, session.ErrNotFound) {
		result.Status = ReconcileSessionMissing
		return result, nil
	}
	if err != nil {
		return ReconcileResult{}, fmt.Errorf("sessions: reconcile session %s: %w", ref.SessionID, err)
	}
	result.Ref = info.Ref

	link, err := s.GetLinkBySession(ctx, ref)
	if errors.Is(err, ErrLinkNotFound) {
		result.Status = ReconcileOrphanSession
		return result, nil
	}
	if err != nil {
		return ReconcileResult{}, err
	}
	result.RunID = link.RunID
	result.LinkStatus = link.Status
	result.Status = ReconcileOK
	return result, nil
}

// RequiresReconciliation reports whether a recorded run status must be
// reconciled before any redispatch. Executing/interrupted/uncertain work may
// already have produced an external side effect, so blind retry is forbidden.
func RequiresReconciliation(status string) bool {
	switch status {
	case StatusExecuting, StatusInterrupted, StatusUncertain:
		return true
	}
	return false
}
