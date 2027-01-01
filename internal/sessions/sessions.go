// Package sessions is Agenrail's narrow boundary over ADK session persistence.
//
// Production direction (ADR-0003): ADK Go v2.11.0 sessions live in a dedicated
// adk_sessions.db through session/database (glebarez/sqlite + GORM), created
// only through this factory. Application services depend on the types and
// methods in this file, not on GORM or ADK session/database details. The one
// deliberate exception is Store.ADKService, a wiring-only accessor used by the
// composition root (and Gate 2 test harness) to hand a session service to the
// ADK runner; domain services must not call it.
//
// agent_runs/tool_steps remain the operational source of truth (Gate 3). The
// linkage table in this package is a Gate 2 prototype seam that proves
// recovery reconciliation; it does not authorize execution.
package sessions

import (
	"errors"
	"time"
)

// AppName is the ADK application name used for all Agenrail sessions.
const AppName = "agenrail"

// Errors returned by the sessions boundary.
var (
	// ErrSecretMaterial is returned when state or an event appears to carry
	// secret material (a configured forbidden value, a Bearer token, or a
	// secret-like key). The write is rejected fail-closed.
	ErrSecretMaterial = errors.New("sessions: secret material detected")
	// ErrRunNotFound is returned when no prototype link exists for a run ID.
	ErrRunNotFound = errors.New("sessions: run link not found")
	// ErrLinkNotFound is returned when no prototype link exists for a session.
	ErrLinkNotFound = errors.New("sessions: session link not found")
)

// Ref identifies one ADK session.
type Ref struct {
	AppName   string
	UserID    string
	SessionID string
}

// Info is a sanitized summary of a stored ADK session.
type Info struct {
	Ref            Ref
	LastUpdateTime time.Time
	EventCount     int
}

// CreateRequest asks the factory to create a session, optionally linked to a
// prototype run record.
type CreateRequest struct {
	Ref
	// TenantID is recorded on the prototype link for tenant-scoped recovery
	// checks. It is never taken from agent-supplied input in production; the
	// token-to-tenant seam is built in G2-3/G2-4.
	TenantID string
	// RunID, when non-empty, creates a run/session link. Leave empty to
	// create an unlinked (orphan) session, which recovery must flag.
	RunID string
	// Status is the initial link status. Empty defaults to StatusActive.
	Status string
	State  map[string]any
}

// Run status values recorded on prototype links. They mirror the execution
// states the full ledger will use after Gate 2 (see ADR-0004).
const (
	StatusActive          = "active"
	StatusRequested       = "requested"
	StatusWaitingApproval = "waiting_approval"
	StatusPendingApproval = "pending_approval"
	StatusApproved        = "approved"
	StatusExecuting       = "executing"
	StatusUncertain       = "uncertain"
	StatusInterrupted     = "interrupted"
	StatusCompleted       = "completed"
	StatusFailed          = "failed"
	StatusSucceeded       = "succeeded"
	StatusRejected        = "rejected"
	StatusExpired         = "expired"
	StatusCancelled       = "cancelled"
)

// Link is the prototype run/session linkage record.
type Link struct {
	RunID     string
	TenantID  string
	Ref       Ref
	Status    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ProtectedStatus reports whether a link status must never be retention-deleted:
// active, awaiting approval, executing, uncertain, or interrupted work.
func ProtectedStatus(status string) bool {
	switch status {
	case StatusActive, StatusRequested, StatusWaitingApproval,
		StatusPendingApproval, StatusApproved, StatusExecuting,
		StatusUncertain, StatusInterrupted:
		return true
	}
	return false
}

// TerminalStatus reports whether a link status is eligible for retention
// deletion once it is also older than the retention horizon.
func TerminalStatus(status string) bool {
	switch status {
	case StatusCompleted, StatusFailed, StatusSucceeded,
		StatusRejected, StatusExpired, StatusCancelled:
		return true
	}
	return false
}

// ReconcileStatus is the outcome of a run/session consistency check.
type ReconcileStatus string

const (
	// ReconcileOK means the run link and the ADK session both exist and agree.
	ReconcileOK ReconcileStatus = "ok"
	// ReconcileRunMissing means no run link exists for the checked ID.
	ReconcileRunMissing ReconcileStatus = "run_missing"
	// ReconcileSessionMissing means a run link exists but the ADK session
	// does not. Runtime context is unavailable; no fresh session is created.
	ReconcileSessionMissing ReconcileStatus = "session_missing"
	// ReconcileOrphanSession means an ADK session exists with no run link.
	// It is flagged/quarantined and must not authorize execution.
	ReconcileOrphanSession ReconcileStatus = "orphan_session"
	// ReconcileMismatch means the link and the stored session disagree on
	// app/user/session identity.
	ReconcileMismatch ReconcileStatus = "mismatch"
)

// ReconcileResult is the outcome of ReconcileRun or ReconcileSession.
type ReconcileResult struct {
	Status ReconcileStatus
	// RunID is set when a link was found.
	RunID string
	// Ref is the session reference involved, when known.
	Ref Ref
	// LinkStatus is the recorded prototype link status, when a link exists.
	LinkStatus string
}
