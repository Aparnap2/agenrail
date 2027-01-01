// Package execution is the Gate 2 POC 3 prototype of Agenrail's unified
// tool-execution seam (ADR-0004).
//
// PROTOTYPE ONLY: this package proves the execution/approval contract with
// deterministic mocks. It is not mounted on the production serve route set,
// uses no real credentials or providers, and its policy/secret/budget/token
// providers are test fakes behind interfaces. Gate 3 replaces the fakes and
// the storage wiring; the service seam (one ExecuteTool path for ADK-native
// and external callers) is the part intended to carry forward.
//
// Guarantees proved here are deliberately narrow: exactly-once within
// Agenrail's own state transitions, at-most-once dispatch where the provider
// dedupes by idempotency key, and explicit uncertain/reconciliation for
// ambiguous outcomes. No exactly-once external side-effect claim is made.
package execution

import (
	"errors"
	"time"
)

// Step statuses (the ADR-0004 state machine, plus requested/denied).
const (
	StatusRequested       = "requested"
	StatusWaitingApproval = "waiting_approval"
	StatusApproved        = "approved"
	StatusExecuting       = "executing"
	StatusSucceeded       = "succeeded"
	StatusFailed          = "failed"
	StatusUncertain       = "uncertain"
	StatusDenied          = "denied"
	StatusRejected        = "rejected"
	StatusExpired         = "expired"
)

// Approval statuses.
const (
	ApprovalPending     = "pending"
	ApprovalApproved    = "approved"
	ApprovalRejected    = "rejected"
	ApprovalExpired     = "expired"
	ApprovalInvalidated = "invalidated"
)

// Sentinel errors. Error strings never carry secret material or payloads.
var (
	ErrMissingTenant              = errors.New("execution: tenant context is required")
	ErrTenantMismatch             = errors.New("execution: tenant mismatch")
	ErrInvalidToken               = errors.New("execution: invalid token")
	ErrToolNotFound               = errors.New("execution: tool not found")
	ErrConnectorNotFound          = errors.New("execution: connector not found")
	ErrIdempotencyConflict        = errors.New("execution: idempotency key reused with different payload")
	ErrStepNotFound               = errors.New("execution: step not found")
	ErrApprovalNotFound           = errors.New("execution: approval not found")
	ErrNotDispatchable            = errors.New("execution: step is not dispatchable in its current state")
	ErrAlreadyExecuting           = errors.New("execution: step is already executing")
	ErrAlreadyDecided             = errors.New("execution: approval already decided")
	ErrApprovalExpired            = errors.New("execution: approval expired")
	ErrDigestMismatch             = errors.New("execution: canonical digest mismatch")
	ErrRevalidationFailed         = errors.New("execution: pre-dispatch revalidation failed")
	ErrUncertainRequiresReconcile = errors.New("execution: step is uncertain and requires reconciliation")
	ErrSecretMaterial             = errors.New("execution: secret material detected in request")
	ErrInvalidArgs                = errors.New("execution: invalid tool arguments")
	ErrTokenExpired               = errors.New("execution: token expired")
	ErrTokenRevoked               = errors.New("execution: token revoked")
	ErrTokenScope                 = errors.New("execution: token scope insufficient")
)

// TenantContext is server-derived identity. It is built only by a token
// verifier (or, in tests, by fixture code acting as the server). Agent-
// supplied identifiers never populate it.
type TenantContext struct {
	TenantID string
	UserID   string
	TokenID  string
	Scopes   []string
}

// ActorContext identifies an owner/operator performing approve/reject/
// dispatch/reconcile actions. TenantID must match the step's tenant.
type ActorContext struct {
	TenantID string
	UserID   string
}

// Request is one tool execution request. ClientID is agent-supplied and is
// deliberately ignored by the service; tenant identity always comes from
// TenantContext.
type Request struct {
	RunID          string
	SessionID      string
	ToolName       string
	Args           map[string]any
	IdempotencyKey string
	// ClientID is accepted only so tests can prove it is ignored.
	ClientID string
}

// Outcome is the sanitized result surface returned to callers/agents.
type Outcome struct {
	StepID     string
	RunID      string
	Status     string
	ApprovalID string
	Summary    string
	Error      string
}

// Step is a sanitized read view of a persisted tool step.
type Step struct {
	ID             string
	RunID          string
	TenantID       string
	TokenID        string
	ToolName       string
	ToolVersion    string
	ConnectorID    string
	Status         string
	Digest         string
	DigestVersion  string
	SecretSlot     string
	SecretVersion  string
	PolicyVersion  string
	PolicyOutcome  string
	IdempotencyKey string
	ApprovalID     string
	ReservationID  string
	ArgsCanonical  string
	ResultSummary  string
	Error          string
	ExpiresAt      *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// AuditEvent is one append-only ledger audit record (sanitized detail).
type AuditEvent struct {
	ID        int64
	TenantID  string
	RunID     string
	StepID    string
	EventType string
	Detail    string
	CreatedAt time.Time
}
