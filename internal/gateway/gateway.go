// Package gateway is Agenrail's production tool gateway (Gate 3): connector
// registry, default-deny policy engine, durable spend ledger, and the
// adapters that bind them to the shared execution service. ADK-native tools
// and external REST agents both execute through this layer into the same
// execution.Service — there is no second policy engine.
package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"sync"

	"github.com/Aparnap2/agenrail/internal/clients"
	"github.com/Aparnap2/agenrail/internal/execution"
	"github.com/Aparnap2/agenrail/internal/vault"
)

// PolicyVersion is the current gateway policy version (frozen into digests).
const PolicyVersion = "policy/v1"

// Unknown-cost policies for tools without a quoted cost.
const (
	UnknownCostDeny            = "deny"
	UnknownCostRequireApproval = "require_approval"
	UnknownCostAllowUnmetered  = "allow_unmetered"
)

// Tool is a registered gateway tool: execution definition plus gateway
// policy/cost/schema metadata.
type Tool struct {
	Def execution.ToolDef
	// PolicyOutcome is allow | require_approval | deny (empty = deny).
	PolicyOutcome execution.PolicyOutcome
	// CostMicros is the quoted maximum cost; nil means unknown cost.
	CostMicros *int64
	// UnknownCostPolicy: deny | require_approval | allow_unmetered.
	UnknownCostPolicy string
	// ArgTypes validates argument types before execution (POL-03):
	// values are "string" | "number" | "bool" | "object" | "array".
	ArgTypes map[string]string
	// RequiredScopes: token must carry at least one (empty = tools:execute).
	RequiredScopes []string
}

// Registry holds tools and their connectors.
type Registry struct {
	mu         sync.Mutex
	tools      map[string]Tool
	connectors map[string]execution.Connector
}

// NewRegistry creates an empty registry.
func NewRegistry() *Registry {
	return &Registry{tools: map[string]Tool{}, connectors: map[string]execution.Connector{}}
}

// Register adds a tool and its connector (idempotent by name+connector id;
// re-registering replaces deterministically for embedding/tests).
func (r *Registry) Register(tool Tool, connector execution.Connector) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tools[tool.Def.Name] = tool
	if connector != nil {
		r.connectors[tool.Def.ConnectorID] = connector
	}
}

// GetTool returns a gateway tool by name.
func (r *Registry) GetTool(name string) (Tool, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	tool, ok := r.tools[name]
	return tool, ok
}

// Tools returns all tools sorted by name.
func (r *Registry) Tools() []Tool {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Tool, 0, len(r.tools))
	for _, tool := range r.tools {
		out = append(out, tool)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Def.Name < out[j].Def.Name })
	return out
}

// Connectors returns the connector map for execution.Deps.
func (r *Registry) Connectors() map[string]execution.Connector {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]execution.Connector, len(r.connectors))
	for id, connector := range r.connectors {
		out[id] = connector
	}
	return out
}

// Get implements execution.ToolRegistry.
func (r *Registry) Get(_ context.Context, name string) (execution.ToolDef, error) {
	tool, ok := r.GetTool(name)
	if !ok {
		return execution.ToolDef{}, fmt.Errorf("%w: %s", execution.ErrToolNotFound, name)
	}
	return tool.Def, nil
}

var _ execution.ToolRegistry = (*Registry)(nil)

// --- policy engine --------------------------------------------------------

// PolicyEngine evaluates gateway policy. Default-deny for unconfigured
// tools, non-live clients, and unknown-cost tools per their policy.
type PolicyEngine struct {
	registry *Registry
	clients  *clients.Store
	ledger   *SpendLedger
}

// NewPolicyEngine binds the engine to its collaborators.
func NewPolicyEngine(registry *Registry, clientsStore *clients.Store, ledger *SpendLedger) *PolicyEngine {
	return &PolicyEngine{registry: registry, clients: clientsStore, ledger: ledger}
}

// Evaluate implements execution.PolicyProvider.
func (p *PolicyEngine) Evaluate(ctx context.Context, in execution.PolicyInput) (execution.PolicyDecision, error) {
	tool, ok := p.registry.GetTool(in.ToolName)
	if !ok {
		return execution.PolicyDecision{Outcome: execution.PolicyDeny, PolicyVersion: PolicyVersion, Reason: "tool not configured (default deny)"}, nil
	}
	client, err := p.clients.GetClient(ctx, in.TenantID)
	if err != nil {
		return execution.PolicyDecision{Outcome: execution.PolicyDeny, PolicyVersion: PolicyVersion, Reason: "client unknown"}, nil
	}
	if client.Status != clients.StatusLive {
		return execution.PolicyDecision{Outcome: execution.PolicyDeny, PolicyVersion: PolicyVersion, Reason: "client not live"}, nil
	}
	outcome := tool.PolicyOutcome
	if outcome == "" {
		outcome = execution.PolicyDeny
	}
	if tool.CostMicros == nil && outcome == execution.PolicyAllow {
		switch tool.UnknownCostPolicy {
		case UnknownCostDeny:
			return execution.PolicyDecision{Outcome: execution.PolicyDeny, PolicyVersion: PolicyVersion, Reason: "unknown cost denied by policy"}, nil
		case UnknownCostRequireApproval:
			outcome = execution.PolicyRequireApproval
		case UnknownCostAllowUnmetered, "":
			// acknowledged unmetered execution
		default:
			return execution.PolicyDecision{Outcome: execution.PolicyDeny, PolicyVersion: PolicyVersion, Reason: "invalid unknown-cost policy"}, nil
		}
	}
	if p.ledger != nil {
		summary, err := p.ledger.Summary(ctx, in.TenantID)
		if err == nil && summary.CapReached {
			return execution.PolicyDecision{Outcome: execution.PolicyDeny, PolicyVersion: PolicyVersion, Reason: "budget cap reached"}, nil
		}
	}
	return execution.PolicyDecision{Outcome: outcome, PolicyVersion: PolicyVersion}, nil
}

var _ execution.PolicyProvider = (*PolicyEngine)(nil)

// --- adapters -------------------------------------------------------------

// SecretAdapter exposes vault secrets to the execution service. Purpose is
// fixed to "tool-execution"; only slot+version reach the digest snapshot.
type SecretAdapter struct {
	vault *vault.Store
}

// NewSecretAdapter binds the vault.
func NewSecretAdapter(v *vault.Store) *SecretAdapter { return &SecretAdapter{vault: v} }

// Lookup implements execution.SecretProvider.
func (a *SecretAdapter) Lookup(ctx context.Context, tenantID, slot string) (execution.SecretInfo, error) {
	plain, view, err := a.vault.Get(ctx, vault.Ref{ClientID: tenantID, Slot: slot, Purpose: "tool-execution"})
	if err != nil {
		return execution.SecretInfo{}, err
	}
	info := execution.SecretInfo{
		Slot:    slot,
		Version: fmt.Sprintf("v%d", view.Version),
		Status:  "active",
		Value:   string(plain),
	}
	return info, nil
}

var _ execution.SecretProvider = (*SecretAdapter)(nil)

// BudgetAdapter binds the spend ledger to execution dispatch pricing.
type BudgetAdapter struct {
	ledger   *SpendLedger
	registry *Registry
}

// NewBudgetAdapter binds ledger + registry.
func NewBudgetAdapter(ledger *SpendLedger, registry *Registry) *BudgetAdapter {
	return &BudgetAdapter{ledger: ledger, registry: registry}
}

// ReserveForStep implements the execution stepCostResolver extension.
func (a *BudgetAdapter) ReserveForStep(ctx context.Context, tenantID, stepID, toolName string) (string, error) {
	tool, ok := a.registry.GetTool(toolName)
	if !ok {
		return "", fmt.Errorf("%w: %s", execution.ErrToolNotFound, toolName)
	}
	return a.ledger.Reserve(ctx, tenantID, stepID, tool.CostMicros, tool.UnknownCostPolicy)
}

// Reserve implements execution.BudgetProvider (fallback; dispatch prefers
// ReserveForStep). Without a tool name it cannot price, so it reserves as
// unmetered only when the step cannot be priced — gateway dispatch always
// uses ReserveForStep.
func (a *BudgetAdapter) Reserve(ctx context.Context, tenantID, stepID string) (string, error) {
	return a.ledger.Reserve(ctx, tenantID, stepID, nil, UnknownCostAllowUnmetered)
}

// Check implements execution.BudgetProvider.
func (a *BudgetAdapter) Check(ctx context.Context, tenantID, reservationID string) error {
	return a.ledger.Check(ctx, tenantID, reservationID)
}

// Settle implements execution.BudgetProvider.
func (a *BudgetAdapter) Settle(ctx context.Context, reservationID string) error {
	return a.ledger.Settle(ctx, reservationID)
}

// Release implements execution.BudgetProvider.
func (a *BudgetAdapter) Release(ctx context.Context, reservationID string) error {
	return a.ledger.Release(ctx, reservationID)
}

var _ execution.BudgetProvider = (*BudgetAdapter)(nil)

// --- service facade ---------------------------------------------------------

// Service is the production gateway facade over the execution service.
type Service struct {
	Exec     *execution.Service
	Registry *Registry
	Policy   *PolicyEngine
	Ledger   *SpendLedger
	Clients  *clients.Store
	Vault    *vault.Store
}

// ExecuteTool authenticates (token + scopes), validates schema, applies
// the loop breaker, and delegates to the shared execution service.
func (s *Service) ExecuteTool(ctx context.Context, plainToken string, req execution.Request) (execution.Outcome, error) {
	tool, ok := s.Registry.GetTool(req.ToolName)
	if !ok {
		return execution.Outcome{}, fmt.Errorf("%w: %s", execution.ErrToolNotFound, req.ToolName)
	}
	tctx, err := s.verifyAnyScope(ctx, plainToken, tool.RequiredScopes)
	if err != nil {
		return execution.Outcome{}, err
	}
	if err := validateArgTypes(req.Args, tool); err != nil {
		return execution.Outcome{}, err
	}

	loopKey := ""
	if req.RunID != "" {
		loopKey = argsDigestHex(req.Args)
		count, err := s.Ledger.LoopFailedCount(ctx, req.RunID, req.ToolName, loopKey)
		if err != nil {
			return execution.Outcome{}, err
		}
		if count >= 3 {
			return execution.Outcome{}, fmt.Errorf("%w: tool %s failed %d times with identical arguments in run %s", ErrLoopBreaker, req.ToolName, count, req.RunID)
		}
	}

	outcome, err := s.Exec.ExecuteTool(ctx, tctx, req)
	if err == nil && outcome.Status == execution.StatusFailed && req.RunID != "" {
		_, _ = s.Ledger.RecordLoopFailure(ctx, outcome.RunID, req.ToolName, loopKey)
	}
	return outcome, err
}

func (s *Service) verifyAnyScope(ctx context.Context, plain string, required []string) (execution.TenantContext, error) {
	if len(required) == 0 {
		required = []string{"tools:execute"}
	}
	var lastErr error
	for _, scope := range required {
		tctx, err := s.Clients.VerifyScope(ctx, plain, scope)
		if err == nil {
			return tctx, nil
		}
		lastErr = err
	}
	return execution.TenantContext{}, lastErr
}

func validateArgTypes(args map[string]any, tool Tool) error {
	for key, want := range tool.ArgTypes {
		value, present := args[key]
		if !present || value == nil {
			continue // required-arg validation happens in execution service
		}
		if !typeMatches(value, want) {
			return fmt.Errorf("%w: argument %q must be %s", execution.ErrInvalidArgs, key, want)
		}
	}
	return nil
}

func typeMatches(value any, want string) bool {
	switch want {
	case "string":
		_, ok := value.(string)
		return ok
	case "number":
		switch value.(type) {
		case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
			return true
		}
		return false
	case "bool":
		_, ok := value.(bool)
		return ok
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	}
	return true
}

func argsDigestHex(args map[string]any) string {
	canonical, err := execution.Canonicalize(args)
	if err != nil {
		canonical = fmt.Sprintf("%v", args)
	}
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}

// Owner passthroughs (HTTP layer authenticates the owner and supplies the
// client tenant as ActorContext).

// Approve delegates to execution approval.
func (s *Service) Approve(ctx context.Context, actor execution.ActorContext, approvalID string) (execution.Outcome, error) {
	return s.Exec.Approve(ctx, actor, approvalID)
}

// Reject delegates to execution rejection.
func (s *Service) Reject(ctx context.Context, actor execution.ActorContext, approvalID string) (execution.Outcome, error) {
	return s.Exec.Reject(ctx, actor, approvalID)
}

// Dispatch delegates to execution dispatch.
func (s *Service) Dispatch(ctx context.Context, actor execution.ActorContext, stepID string) (execution.Outcome, error) {
	return s.Exec.Dispatch(ctx, actor, stepID)
}

// Reconcile delegates to execution reconciliation.
func (s *Service) Reconcile(ctx context.Context, actor execution.ActorContext, stepID string) (execution.Outcome, error) {
	return s.Exec.Reconcile(ctx, actor, stepID)
}

// GetStep returns a tenant-scoped step.
func (s *Service) GetStep(ctx context.Context, tenantID, stepID string) (execution.Step, error) {
	return s.Exec.GetStep(ctx, tenantID, stepID)
}

// RecordHeartbeat stamps a client heartbeat.
func (s *Service) RecordHeartbeat(ctx context.Context, clientID string) error {
	return s.Ledger.RecordHeartbeat(ctx, clientID)
}
