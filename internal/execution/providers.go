package execution

import (
	"context"
	"errors"
)

// ---- Tool definitions -------------------------------------------------

// ToolDef describes one registered tool. Version is part of the approval
// digest snapshot: bumping it after approval invalidates the approval.
type ToolDef struct {
	Name        string
	Version     string
	ConnectorID string
	// SecretSlot names the credential the connector needs ("" if none).
	SecretSlot string
	// RequiredArgs lists argument keys that must be present and non-null.
	RequiredArgs     []string
	TimeoutMs        int64
	MaxResponseBytes int
}

// ExecParams returns the execution parameters frozen into the digest.
func (d ToolDef) ExecParams() map[string]any {
	return map[string]any{
		"timeout_ms":         d.TimeoutMs,
		"max_response_bytes": d.MaxResponseBytes,
	}
}

// ToolRegistry resolves the current definition of a tool.
type ToolRegistry interface {
	Get(ctx context.Context, name string) (ToolDef, error)
}

// ---- Policy -----------------------------------------------------------

// PolicyOutcome is a policy decision kind.
type PolicyOutcome string

const (
	PolicyAllow           PolicyOutcome = "allow"
	PolicyRequireApproval PolicyOutcome = "require_approval"
	PolicyDeny            PolicyOutcome = "deny"
)

// PolicyInput carries the identity/tool facts policy may use. It never
// carries agent-supplied tenant claims; TenantID comes from TenantContext.
type PolicyInput struct {
	TenantID    string
	UserID      string
	ToolName    string
	ToolVersion string
	ConnectorID string
}

// PolicyDecision includes the policy version frozen into the digest.
type PolicyDecision struct {
	Outcome       PolicyOutcome
	PolicyVersion string
	Reason        string
}

// PolicyProvider evaluates one request. Prototype implementations are fakes.
type PolicyProvider interface {
	Evaluate(ctx context.Context, input PolicyInput) (PolicyDecision, error)
}

// ---- Secrets ----------------------------------------------------------

// SecretInfo is a non-value view of a secret slot, plus the value itself for
// the connector call. The value must never be persisted by Agenrail (Gate 3
// connectors fetch it from the vault at call time; POC 3 passes it in-memory
// only). Only slot + version are frozen into the digest.
type SecretInfo struct {
	Slot    string
	Version string
	Status  string // "active" | "revoked" | "expired" | ...
	Value   string
}

// SecretProvider resolves secret slot metadata/values.
type SecretProvider interface {
	Lookup(ctx context.Context, tenantID, slot string) (SecretInfo, error)
}

// ---- Budget -----------------------------------------------------------

// stepCostResolver is an optional BudgetProvider extension (Gate 3 spend
// ledger): when implemented, dispatch reserves with tool-aware pricing via
// ReserveForStep instead of the amount-less Reserve.
type stepCostResolver interface {
	ReserveForStep(ctx context.Context, tenantID, stepID, toolName string) (reservationID string, err error)
}

// BudgetProvider reserves spend before dispatch. Prototype implementations
// are in-memory fakes; the production ledger is Gate 3.
type BudgetProvider interface {
	Reserve(ctx context.Context, tenantID, stepID string) (reservationID string, err error)
	Check(ctx context.Context, tenantID, reservationID string) error
	Settle(ctx context.Context, reservationID string) error
	Release(ctx context.Context, reservationID string) error
}

// ---- Tokens (prototype minimal seam; hardened in G2-4) -----------------

// TokenVerifier turns an opaque bearer token into server-derived identity.
type TokenVerifier interface {
	Verify(ctx context.Context, token string) (TenantContext, error)
}

// StaticTokenVerifier is a PROTOTYPE fixture verifier over a fixed token
// map. It exists only so POC 3/G2-4 have a server-derived tenant seam to
// test; production token issuance/verification is Gate 3.
type StaticTokenVerifier struct {
	Tokens map[string]TenantContext
}

// Verify implements TokenVerifier.
func (v StaticTokenVerifier) Verify(_ context.Context, token string) (TenantContext, error) {
	ctx, ok := v.Tokens[token]
	if !ok || ctx.TenantID == "" {
		return TenantContext{}, ErrInvalidToken
	}
	return ctx, nil
}

// ---- Connectors -------------------------------------------------------

// Call is one provider invocation. IdempotencyKey is the step's durable key;
// providers that support dedupe must honor it. SecretValue is in-memory
// only and must never be logged or persisted by the connector.
type Call struct {
	TenantID       string
	StepID         string
	IdempotencyKey string
	ToolName       string
	Args           map[string]any
	SecretValue    string
}

// Result is a provider success payload (sanitized before persistence).
type Result struct {
	Summary string
	Data    map[string]any
}

// ProviderError classifies provider failures. Exactly one of Deterministic
// or Ambiguous should be set: deterministic means the provider definitively
// did not (or will not) perform the operation; ambiguous means the outcome
// is unknown and the step must go to uncertain, never blind retry.
type ProviderError struct {
	Deterministic bool
	Ambiguous     bool
	Message       string
}

func (e *ProviderError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message == "" {
		return "provider error"
	}
	return e.Message
}

// ProviderStatus is the outcome of a provider status lookup by idempotency key.
type ProviderStatus string

const (
	ProviderSucceeded ProviderStatus = "succeeded"
	ProviderFailed    ProviderStatus = "failed"
	ProviderUnknown   ProviderStatus = "unknown"
)

// Connector is the provider boundary (mock in POC 3, real in Gate 3).
type Connector interface {
	ID() string
	Call(ctx context.Context, call Call) (Result, error)
	Status(ctx context.Context, idempotencyKey string) (ProviderStatus, error)
}

// IsDeterministicProviderError reports whether err is a deterministic
// provider rejection.
func IsDeterministicProviderError(err error) bool {
	var perr *ProviderError
	return errors.As(err, &perr) && perr.Deterministic
}

// IsAmbiguousProviderError reports whether err leaves the outcome unknown
// (ambiguous provider errors AND context timeouts count as ambiguous).
func IsAmbiguousProviderError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var perr *ProviderError
	return errors.As(err, &perr) && perr.Ambiguous
}

// Compile-time check.
var _ TokenVerifier = StaticTokenVerifier{}
