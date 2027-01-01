package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

// ExecuteTool is the single governed entry point used by both the ADK tool
// wrapper and the prototype external handler. Tenant identity comes only
// from tc (server-derived); req.ClientID is ignored by construction.
func (s *Service) ExecuteTool(ctx context.Context, tc TenantContext, req Request) (Outcome, error) {
	if s == nil || s.db == nil {
		return Outcome{}, errors.New("execution: service is not open")
	}
	if tc.TenantID == "" {
		return Outcome{}, ErrMissingTenant
	}
	def, err := s.registry.Get(ctx, req.ToolName)
	if err != nil {
		return Outcome{}, fmt.Errorf("%w: %s", ErrToolNotFound, req.ToolName)
	}
	if _, ok := s.connectors[def.ConnectorID]; !ok {
		return Outcome{}, fmt.Errorf("%w: %s", ErrConnectorNotFound, def.ConnectorID)
	}
	args := req.Args
	if args == nil {
		args = map[string]any{}
	}
	if s.containsSecretMaterial(args) {
		return Outcome{}, ErrSecretMaterial
	}
	for _, required := range def.RequiredArgs {
		v, present := args[required]
		if !present || v == nil {
			return Outcome{}, fmt.Errorf("%w: missing required argument %q", ErrInvalidArgs, required)
		}
	}
	canonicalArgs, err := Canonicalize(args)
	if err != nil {
		return Outcome{}, fmt.Errorf("%w: %v", ErrInvalidArgs, err)
	}

	idempotencyKey := req.IdempotencyKey
	if idempotencyKey == "" {
		idempotencyKey = newID("idem-")
	}
	// Idempotent replay: same tenant+key returns the stored outcome without
	// any new dispatch. A reused key with a different payload conflicts.
	var existing stepRecord
	err = s.db.WithContext(ctx).
		Where("tenant_id = ? AND idempotency_key = ?", tc.TenantID, idempotencyKey).
		First(&existing).Error
	if err == nil {
		if existing.ToolName != def.Name || existing.ArgsCanonical != canonicalArgs {
			return Outcome{}, ErrIdempotencyConflict
		}
		return outcomeFromRecord(existing), nil
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return Outcome{}, fmt.Errorf("execution: query idempotency record: %w", err)
	}

	decision, err := s.policy.Evaluate(ctx, PolicyInput{
		TenantID:    tc.TenantID,
		UserID:      tc.UserID,
		ToolName:    def.Name,
		ToolVersion: def.Version,
		ConnectorID: def.ConnectorID,
	})
	if err != nil {
		return Outcome{}, fmt.Errorf("execution: policy evaluation failed closed: %w", err)
	}

	secretVersion := ""
	if def.SecretSlot != "" {
		info, err := s.secrets.Lookup(ctx, tc.TenantID, def.SecretSlot)
		if err != nil {
			return Outcome{}, fmt.Errorf("%w: secret slot unavailable", ErrRevalidationFailed)
		}
		if info.Status != "" && info.Status != "active" {
			return Outcome{}, fmt.Errorf("%w: secret slot not active", ErrRevalidationFailed)
		}
		secretVersion = info.Version
	}

	execCanonical, err := Canonicalize(def.ExecParams())
	if err != nil {
		return Outcome{}, fmt.Errorf("%w: %v", ErrInvalidArgs, err)
	}
	digest, err := ComputeDigest(DigestInput{
		TenantID:      tc.TenantID,
		ToolName:      def.Name,
		ToolVersion:   def.Version,
		ConnectorID:   def.ConnectorID,
		ArgsCanonical: canonicalArgs,
		SecretSlot:    def.SecretSlot,
		SecretVersion: secretVersion,
		PolicyVersion: decision.PolicyVersion,
		ExecParams:    def.ExecParams(),
	})
	if err != nil {
		return Outcome{}, fmt.Errorf("%w: %v", ErrInvalidArgs, err)
	}

	runID := req.RunID
	if runID == "" {
		runID = newID("run-")
	}
	stepID := newID("step-")
	now := s.nowTime()

	rec := stepRecord{
		ID:             stepID,
		TenantID:       tc.TenantID,
		IdempotencyKey: idempotencyKey,
		RunID:          runID,
		UserID:         tc.UserID,
		TokenID:        tc.TokenID,
		ToolName:       def.Name,
		ToolVersion:    def.Version,
		ConnectorID:    def.ConnectorID,
		SecretSlot:     def.SecretSlot,
		SecretVersion:  secretVersion,
		PolicyVersion:  decision.PolicyVersion,
		PolicyOutcome:  string(decision.Outcome),
		ArgsCanonical:  canonicalArgs,
		ExecParamsJSON: execCanonical,
		Digest:         digest,
		DigestVersion:  DigestVersion,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	var approvalID string
	var expiresAt *time.Time
	switch decision.Outcome {
	case PolicyDeny:
		rec.Status = StatusDenied
		rec.ErrorText = s.redactText(decision.Reason)
	case PolicyRequireApproval:
		approvalID = newID("appr-")
		exp := now.Add(s.approvalTTL)
		expiresAt = &exp
		rec.Status = StatusWaitingApproval
		rec.ApprovalID = approvalID
		rec.ExpiresAt = expiresAt
	case PolicyAllow:
		rec.Status = StatusApproved
	default:
		return Outcome{}, fmt.Errorf("%w: unknown policy outcome %q", ErrRevalidationFailed, decision.Outcome)
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := ensureRunTx(tx, runRecord{
			ID: runID, TenantID: tc.TenantID, UserID: tc.UserID,
			SessionID: req.SessionID, Status: "running",
			CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			return err
		}
		if err := tx.Create(&rec).Error; err != nil {
			return fmt.Errorf("execution: insert step: %w", err)
		}
		if approvalID != "" {
			appr := approvalRecord{
				ID: approvalID, StepID: stepID, TenantID: tc.TenantID,
				Digest: digest, Status: ApprovalPending,
				CreatedAt: now, ExpiresAt: *expiresAt,
			}
			if err := tx.Create(&appr).Error; err != nil {
				return fmt.Errorf("execution: insert approval: %w", err)
			}
		}
		if err := insertAuditTx(tx, auditRecord{
			TenantID: tc.TenantID, RunID: runID, StepID: stepID,
			EventType: "requested",
			Detail:    s.auditDetail(map[string]any{"tool": def.Name, "policy_outcome": string(decision.Outcome), "digest": digest}),
			CreatedAt: now,
		}); err != nil {
			return err
		}
		if approvalID != "" {
			if err := insertAuditTx(tx, auditRecord{
				TenantID: tc.TenantID, RunID: runID, StepID: stepID,
				EventType: "approval_requested",
				Detail:    s.auditDetail(map[string]any{"approval_id": approvalID}),
				CreatedAt: now,
			}); err != nil {
				return err
			}
		}
		if decision.Outcome == PolicyDeny {
			if err := insertAuditTx(tx, auditRecord{
				TenantID: tc.TenantID, RunID: runID, StepID: stepID,
				EventType: "denied",
				Detail:    s.auditDetail(map[string]any{"reason": decision.Reason}),
				CreatedAt: now,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		// Concurrent duplicate: another goroutine won the insert race.
		// Replay its stored step instead of surfacing the constraint error.
		if isUniqueViolation(err) {
			var winner stepRecord
			qErr := s.db.WithContext(ctx).
				Where("tenant_id = ? AND idempotency_key = ?", tc.TenantID, idempotencyKey).
				First(&winner).Error
			if qErr == nil {
				if winner.ToolName != def.Name || winner.ArgsCanonical != canonicalArgs {
					return Outcome{}, ErrIdempotencyConflict
				}
				return outcomeFromRecord(winner), nil
			}
		}
		return Outcome{}, err
	}
	s.fault("after_request_persisted")

	outcome := Outcome{StepID: stepID, RunID: runID, Status: rec.Status, ApprovalID: approvalID, Error: rec.ErrorText}
	if decision.Outcome == PolicyAllow {
		return s.dispatchInternal(ctx, rec)
	}
	return outcome, nil
}

// Approve records an owner approval (no dispatch). Dispatch is a separate,
// claim-guarded step so the after-approval-before-claim window is testable.
func (s *Service) Approve(ctx context.Context, actor ActorContext, approvalID string) (Outcome, error) {
	appr, step, err := s.loadApprovalAndStep(ctx, actor, approvalID)
	if err != nil {
		return Outcome{}, err
	}
	if appr.Status == ApprovalApproved {
		return outcomeFromRecord(step), nil
	}
	if appr.Status != ApprovalPending {
		return outcomeFromRecord(step), fmt.Errorf("%w: approval is %s", ErrAlreadyDecided, appr.Status)
	}
	if s.nowTime().After(appr.ExpiresAt) {
		outcome, expireErr := s.expireApproval(ctx, appr, step)
		if expireErr != nil {
			return Outcome{}, expireErr
		}
		return outcome, ErrApprovalExpired
	}
	if err := s.revalidateStep(ctx, step); err != nil {
		outcome, invErr := s.invalidateAfterRevalidation(ctx, step, err)
		if invErr != nil {
			return Outcome{}, invErr
		}
		return outcome, err
	}

	changed, err := s.decideApproval(ctx, appr, step, ApprovalApproved, actor.UserID, StatusApproved, "approval_granted")
	if err != nil {
		return Outcome{}, err
	}
	if !changed {
		// Lost a concurrent decision race; report current state idempotently.
		currentAppr, currentStep, loadErr := s.loadApprovalAndStep(ctx, actor, approvalID)
		if loadErr != nil {
			return Outcome{}, loadErr
		}
		if currentAppr.Status == ApprovalApproved {
			return outcomeFromRecord(currentStep), nil
		}
		return outcomeFromRecord(currentStep), ErrAlreadyDecided
	}
	s.fault("after_approval_decided")
	reloaded, err := s.loadStep(ctx, step.ID)
	if err != nil {
		return Outcome{}, err
	}
	return outcomeFromRecord(reloaded), nil
}

// Reject records an owner rejection. The provider is never called.
func (s *Service) Reject(ctx context.Context, actor ActorContext, approvalID string) (Outcome, error) {
	appr, step, err := s.loadApprovalAndStep(ctx, actor, approvalID)
	if err != nil {
		return Outcome{}, err
	}
	if appr.Status == ApprovalRejected {
		return outcomeFromRecord(step), nil
	}
	if appr.Status != ApprovalPending {
		return outcomeFromRecord(step), fmt.Errorf("%w: approval is %s", ErrAlreadyDecided, appr.Status)
	}
	if s.nowTime().After(appr.ExpiresAt) {
		outcome, expireErr := s.expireApproval(ctx, appr, step)
		if expireErr != nil {
			return Outcome{}, expireErr
		}
		return outcome, ErrApprovalExpired
	}
	changed, err := s.decideApproval(ctx, appr, step, ApprovalRejected, actor.UserID, StatusRejected, "approval_rejected")
	if err != nil {
		return Outcome{}, err
	}
	if !changed {
		currentAppr, currentStep, loadErr := s.loadApprovalAndStep(ctx, actor, approvalID)
		if loadErr != nil {
			return Outcome{}, loadErr
		}
		if currentAppr.Status == ApprovalRejected {
			return outcomeFromRecord(currentStep), nil
		}
		return outcomeFromRecord(currentStep), ErrAlreadyDecided
	}
	reloaded, err := s.loadStep(ctx, step.ID)
	if err != nil {
		return Outcome{}, err
	}
	return outcomeFromRecord(reloaded), nil
}

// Dispatch claims an approved step and calls the provider exactly once
// (losers get ErrAlreadyExecuting). No DB transaction is held during the
// provider call: claim and budget reservation commit first.
func (s *Service) Dispatch(ctx context.Context, actor ActorContext, stepID string) (Outcome, error) {
	rec, err := s.loadStepForTenant(ctx, actor.TenantID, stepID)
	if err != nil {
		return Outcome{}, err
	}
	return s.dispatchInternal(ctx, rec)
}

func (s *Service) dispatchInternal(ctx context.Context, rec stepRecord) (Outcome, error) {
	switch rec.Status {
	case StatusSucceeded:
		// Terminal replay: stored outcome, no redispatch.
		return outcomeFromRecord(rec), nil
	case StatusFailed:
		return outcomeFromRecord(rec), fmt.Errorf("%w: step is failed (terminal)", ErrNotDispatchable)
	case StatusDenied, StatusRejected, StatusExpired:
		return outcomeFromRecord(rec), fmt.Errorf("%w: step is %s", ErrNotDispatchable, rec.Status)
	case StatusUncertain:
		return outcomeFromRecord(rec), ErrUncertainRequiresReconcile
	case StatusWaitingApproval, StatusRequested:
		return outcomeFromRecord(rec), fmt.Errorf("%w: step is %s", ErrNotDispatchable, rec.Status)
	case StatusExecuting:
		return outcomeFromRecord(rec), ErrAlreadyExecuting
	case StatusApproved:
		// proceed
	default:
		return outcomeFromRecord(rec), fmt.Errorf("%w: unknown step status %q", ErrNotDispatchable, rec.Status)
	}

	// Pre-claim revalidation: digest (recomputed from current providers vs
	// snapshot), expiry, policy, secret, tool version, schema.
	if err := s.revalidateStep(ctx, rec); err != nil {
		outcome, invErr := s.invalidateAfterRevalidation(ctx, rec, err)
		if invErr != nil {
			return Outcome{}, invErr
		}
		return outcome, err
	}

	changed, err := s.transitionStep(ctx, rec, []string{StatusApproved}, StatusExecuting, nil, "claimed", map[string]any{})
	if err != nil {
		return Outcome{}, err
	}
	if !changed {
		current, loadErr := s.loadStep(ctx, rec.ID)
		if loadErr != nil {
			return Outcome{}, loadErr
		}
		if current.Status == StatusSucceeded {
			return outcomeFromRecord(current), nil
		}
		return outcomeFromRecord(current), ErrAlreadyExecuting
	}
	s.fault("after_claim")

	rec, err = s.loadStep(ctx, rec.ID)
	if err != nil {
		return Outcome{}, err
	}

	reservationID := rec.ReservationID
	if reservationID == "" {
		if resolver, ok := s.budgets.(stepCostResolver); ok {
			reservationID, err = resolver.ReserveForStep(ctx, rec.TenantID, rec.ID, rec.ToolName)
		} else {
			reservationID, err = s.budgets.Reserve(ctx, rec.TenantID, rec.ID)
		}
		if err != nil {
			_, _ = s.transitionStep(ctx, rec, []string{StatusExecuting}, StatusFailed,
				map[string]any{"error_text": s.redactText("budget reserve failed")}, "budget_reserve_failed", map[string]any{})
			reloaded, _ := s.loadStep(ctx, rec.ID)
			return outcomeFromRecord(reloaded), fmt.Errorf("%w: budget reserve failed", ErrRevalidationFailed)
		}
		if err := s.db.WithContext(ctx).Model(&stepRecord{}).
			Where("id = ? AND status = ?", rec.ID, StatusExecuting).
			Update("reservation_id", reservationID).Error; err != nil {
			return Outcome{}, fmt.Errorf("execution: store reservation: %w", err)
		}
		rec.ReservationID = reservationID
	} else if err := s.budgets.Check(ctx, rec.TenantID, reservationID); err != nil {
		_, _ = s.transitionStep(ctx, rec, []string{StatusExecuting}, StatusFailed,
			map[string]any{"error_text": s.redactText("budget reservation invalid")}, "budget_reservation_invalid", map[string]any{})
		reloaded, _ := s.loadStep(ctx, rec.ID)
		return outcomeFromRecord(reloaded), fmt.Errorf("%w: budget reservation invalid", ErrRevalidationFailed)
	}

	secretValue, err := s.lookupSecretValue(ctx, rec)
	if err != nil {
		_ = s.budgets.Release(ctx, reservationID)
		_, _ = s.transitionStep(ctx, rec, []string{StatusExecuting}, StatusFailed,
			map[string]any{"error_text": s.redactText("secret unavailable at dispatch")}, "secret_unavailable", map[string]any{})
		reloaded, _ := s.loadStep(ctx, rec.ID)
		return outcomeFromRecord(reloaded), err
	}

	return s.callProviderAndRecord(ctx, rec, secretValue)
}

// callProviderAndRecord performs the provider call with no transaction open
// and records the classified outcome.
func (s *Service) callProviderAndRecord(ctx context.Context, rec stepRecord, secretValue string) (Outcome, error) {
	connector, ok := s.connectors[rec.ConnectorID]
	if !ok {
		return Outcome{}, fmt.Errorf("%w: %s", ErrConnectorNotFound, rec.ConnectorID)
	}
	args, err := decodeCanonicalArgs(rec.ArgsCanonical)
	if err != nil {
		return Outcome{}, fmt.Errorf("%w: %v", ErrInvalidArgs, err)
	}

	result, callErr := connector.Call(ctx, Call{
		TenantID:       rec.TenantID,
		StepID:         rec.ID,
		IdempotencyKey: rec.IdempotencyKey,
		ToolName:       rec.ToolName,
		Args:           args,
		SecretValue:    secretValue,
	})
	s.fault("after_provider_before_record")

	// Recording must survive a caller-context deadline: the provider outcome
	// (especially a timeout-ambiguous one) is durability-critical, so the
	// recording writes run on a context that keeps values but drops cancel.
	recCtx := context.WithoutCancel(ctx)

	if callErr == nil {
		summary := truncateSummary(s.redactText(result.Summary), 500)
		payload := map[string]any{"summary": summary, "data": s.redactValue(result.Data)}
		raw, mErr := json.Marshal(payload)
		if mErr != nil {
			return Outcome{}, fmt.Errorf("execution: marshal provider result: %w", mErr)
		}
		changed, tErr := s.transitionStep(recCtx, rec, []string{StatusExecuting}, StatusSucceeded,
			map[string]any{"result_json": string(raw), "error_text": ""}, "provider_succeeded", map[string]any{})
		if tErr != nil {
			return Outcome{}, tErr
		}
		if !changed {
			current, _ := s.loadStep(recCtx, rec.ID)
			return outcomeFromRecord(current), nil
		}
		if rec.ReservationID != "" {
			_ = s.budgets.Settle(recCtx, rec.ReservationID)
		}
		s.fault("after_record")
		reloaded, err := s.loadStep(recCtx, rec.ID)
		if err != nil {
			return Outcome{}, err
		}
		return outcomeFromRecord(reloaded), nil
	}

	sanitizedErr := truncateSummary(s.redactText(callErr.Error()), 500)
	if IsDeterministicProviderError(callErr) {
		_, _ = s.transitionStep(recCtx, rec, []string{StatusExecuting}, StatusFailed,
			map[string]any{"error_text": sanitizedErr}, "provider_failed", map[string]any{})
		if rec.ReservationID != "" {
			_ = s.budgets.Release(recCtx, rec.ReservationID)
		}
		s.fault("after_record")
		reloaded, err := s.loadStep(recCtx, rec.ID)
		if err != nil {
			return Outcome{}, err
		}
		return outcomeFromRecord(reloaded), nil
	}

	// Ambiguous (explicit ambiguous error, deadline, or any other failure):
	// the outcome is unknown. Go to uncertain and keep the reservation.
	_, _ = s.transitionStep(recCtx, rec, []string{StatusExecuting}, StatusUncertain,
		map[string]any{"error_text": sanitizedErr}, "provider_uncertain", map[string]any{})
	s.fault("after_record")
	reloaded, err := s.loadStep(recCtx, rec.ID)
	if err != nil {
		return Outcome{}, err
	}
	return outcomeFromRecord(reloaded), nil
}

// Reconcile resolves an uncertain step from provider status where available.
// Unknown outcomes stay uncertain; no provider call is made.
func (s *Service) Reconcile(ctx context.Context, actor ActorContext, stepID string) (Outcome, error) {
	rec, err := s.loadStepForTenant(ctx, actor.TenantID, stepID)
	if err != nil {
		return Outcome{}, err
	}
	if rec.Status != StatusUncertain && rec.Status != StatusExecuting {
		return outcomeFromRecord(rec), nil
	}
	connector, ok := s.connectors[rec.ConnectorID]
	if !ok {
		return Outcome{}, fmt.Errorf("%w: %s", ErrConnectorNotFound, rec.ConnectorID)
	}
	status, err := connector.Status(ctx, rec.IdempotencyKey)
	if err != nil {
		return Outcome{}, fmt.Errorf("execution: provider status lookup: %w", err)
	}
	from := []string{rec.Status}
	switch status {
	case ProviderSucceeded:
		raw, _ := json.Marshal(map[string]any{"summary": "reconciled:succeeded", "data": map[string]any{}})
		_, _ = s.transitionStep(ctx, rec, from, StatusSucceeded,
			map[string]any{"result_json": string(raw), "error_text": ""}, "reconciled_succeeded", map[string]any{"provider_status": string(status)})
		if rec.ReservationID != "" {
			_ = s.budgets.Settle(ctx, rec.ReservationID)
		}
	case ProviderFailed:
		_, _ = s.transitionStep(ctx, rec, from, StatusFailed,
			map[string]any{"error_text": "reconciled:failed"}, "reconciled_failed", map[string]any{"provider_status": string(status)})
		if rec.ReservationID != "" {
			_ = s.budgets.Release(ctx, rec.ReservationID)
		}
	default:
		// Unknown outcome. An uncertain step stays uncertain; a stuck
		// executing step (crash after claim, before/at the provider call
		// with no recorded provider outcome) is moved to uncertain so the
		// only way forward is explicit reconciliation/redispatch with the
		// same idempotency key — never a blind retry.
		if rec.Status == StatusExecuting {
			_, _ = s.transitionStep(ctx, rec, from, StatusUncertain,
				map[string]any{"error_text": "reconciled:unknown"}, "reconciled_unknown", map[string]any{"provider_status": string(status)})
		}
		reloaded, loadErr := s.loadStep(ctx, rec.ID)
		if loadErr != nil {
			return outcomeFromRecord(rec), nil
		}
		return outcomeFromRecord(reloaded), nil
	}
	s.fault("after_record")
	reloaded, err := s.loadStep(ctx, rec.ID)
	if err != nil {
		return Outcome{}, err
	}
	return outcomeFromRecord(reloaded), nil
}

// RedispatchUncertain retries an uncertain step with the SAME idempotency
// key after reconciliation could not establish an outcome. Providers that
// dedupe by key make this at-most-once; blind retry with a new key is
// forbidden by design (there is no such API).
func (s *Service) RedispatchUncertain(ctx context.Context, actor ActorContext, stepID string) (Outcome, error) {
	rec, err := s.loadStepForTenant(ctx, actor.TenantID, stepID)
	if err != nil {
		return Outcome{}, err
	}
	if rec.Status == StatusSucceeded {
		return outcomeFromRecord(rec), nil
	}
	if rec.Status != StatusUncertain {
		return outcomeFromRecord(rec), fmt.Errorf("%w: step is %s", ErrNotDispatchable, rec.Status)
	}
	changed, err := s.transitionStep(ctx, rec, []string{StatusUncertain}, StatusExecuting, nil, "redispatch_claimed", map[string]any{})
	if err != nil {
		return Outcome{}, err
	}
	if !changed {
		return outcomeFromRecord(rec), ErrAlreadyExecuting
	}
	s.fault("after_claim")
	rec, err = s.loadStep(ctx, rec.ID)
	if err != nil {
		return Outcome{}, err
	}
	secretValue, err := s.lookupSecretValue(ctx, rec)
	if err != nil {
		_, _ = s.transitionStep(ctx, rec, []string{StatusExecuting}, StatusFailed,
			map[string]any{"error_text": s.redactText("secret unavailable at redispatch")}, "secret_unavailable", map[string]any{})
		reloaded, _ := s.loadStep(ctx, rec.ID)
		return outcomeFromRecord(reloaded), err
	}
	return s.callProviderAndRecord(ctx, rec, secretValue)
}

// ExpireApprovals sweeps pending approvals past expiry (lazy expiry also
// happens on approve/reject/dispatch). Returns the number expired.
func (s *Service) ExpireApprovals(ctx context.Context) (int, error) {
	var pending []approvalRecord
	if err := s.db.WithContext(ctx).Where("status = ?", ApprovalPending).Find(&pending).Error; err != nil {
		return 0, fmt.Errorf("execution: list pending approvals: %w", err)
	}
	now := s.nowTime()
	expired := 0
	for _, appr := range pending {
		if !now.After(appr.ExpiresAt) {
			continue
		}
		step, err := s.loadStep(ctx, appr.StepID)
		if err != nil {
			continue
		}
		actor := ActorContext{TenantID: appr.TenantID, UserID: "system"}
		if _, err := s.expireApproval(ctx, appr, step); err == nil {
			expired++
			_ = actor
		}
	}
	return expired, nil
}

// GetStep returns a tenant-scoped step view. Cross-tenant IDs are
// indistinguishable from missing steps.
func (s *Service) GetStep(ctx context.Context, tenantID, stepID string) (Step, error) {
	rec, err := s.loadStepForTenant(ctx, tenantID, stepID)
	if err != nil {
		return Step{}, err
	}
	return toStep(rec), nil
}

// AuditEvents returns the tenant-scoped audit trail for a step in order.
func (s *Service) AuditEvents(ctx context.Context, tenantID, stepID string) ([]AuditEvent, error) {
	if _, err := s.loadStepForTenant(ctx, tenantID, stepID); err != nil {
		return nil, err
	}
	var recs []auditRecord
	if err := s.db.WithContext(ctx).
		Where("tenant_id = ? AND step_id = ?", tenantID, stepID).
		Order("id ASC").Find(&recs).Error; err != nil {
		return nil, fmt.Errorf("execution: list audit events: %w", err)
	}
	events := make([]AuditEvent, 0, len(recs))
	for _, rec := range recs {
		events = append(events, AuditEvent{
			ID: rec.ID, TenantID: rec.TenantID, RunID: rec.RunID, StepID: rec.StepID,
			EventType: rec.EventType, Detail: rec.Detail, CreatedAt: rec.CreatedAt,
		})
	}
	return events, nil
}

// VerifyToken is the HTTP handler's auth seam (delegates to the verifier).
func (s *Service) VerifyToken(ctx context.Context, token string) (TenantContext, error) {
	return s.tokens.Verify(ctx, token)
}

// --- internals ----------------------------------------------------------

func (s *Service) lookupSecretValue(ctx context.Context, rec stepRecord) (string, error) {
	if rec.SecretSlot == "" {
		return "", nil
	}
	info, err := s.secrets.Lookup(ctx, rec.TenantID, rec.SecretSlot)
	if err != nil {
		return "", fmt.Errorf("%w: secret slot unavailable", ErrRevalidationFailed)
	}
	if info.Status != "" && info.Status != "active" {
		return "", fmt.Errorf("%w: secret slot not active", ErrRevalidationFailed)
	}
	if info.Version != rec.SecretVersion {
		return "", fmt.Errorf("%w: secret version changed", ErrRevalidationFailed)
	}
	return info.Value, nil
}

// revalidateStep checks the frozen snapshot against current providers.
// Digest is recomputed with CURRENT tool/policy/secret facts: any covered
// change therefore surfaces as ErrDigestMismatch.
func (s *Service) revalidateStep(ctx context.Context, rec stepRecord) error {
	now := s.nowTime()
	if rec.ExpiresAt != nil && now.After(*rec.ExpiresAt) {
		return fmt.Errorf("%w: step approval expired", ErrApprovalExpired)
	}
	// Originating-token state (revocation/expiry) when the verifier can
	// revalidate by ID. Static fixture verifiers skip this check.
	if rec.TokenID != "" {
		if verifier, ok := s.tokens.(tokenIDVerifier); ok {
			tctx, err := verifier.VerifyTokenID(ctx, rec.TokenID)
			if err != nil {
				return fmt.Errorf("%w: originating token no longer valid", ErrRevalidationFailed)
			}
			if tctx.TenantID != rec.TenantID {
				return fmt.Errorf("%w: originating token tenant changed", ErrRevalidationFailed)
			}
		}
	}
	// Approval-record binding: the approval row's digest must still equal
	// the step digest (tampering with either record is a digest mismatch).
	if rec.ApprovalID != "" {
		var appr approvalRecord
		if err := s.db.WithContext(ctx).Where("id = ?", rec.ApprovalID).First(&appr).Error; err == nil {
			if appr.Digest != rec.Digest {
				return ErrDigestMismatch
			}
		}
	}
	// Run binding: the run row must still belong to the step's tenant.
	var run runRecord
	if err := s.db.WithContext(ctx).Where("id = ?", rec.RunID).First(&run).Error; err == nil {
		if run.TenantID != rec.TenantID {
			return fmt.Errorf("%w: run tenant changed", ErrRevalidationFailed)
		}
	}
	def, err := s.registry.Get(ctx, rec.ToolName)
	if err != nil {
		return fmt.Errorf("%w: tool no longer registered", ErrRevalidationFailed)
	}
	secretVersion := rec.SecretVersion
	if def.SecretSlot != "" {
		info, err := s.secrets.Lookup(ctx, rec.TenantID, def.SecretSlot)
		if err != nil {
			return fmt.Errorf("%w: secret slot unavailable", ErrRevalidationFailed)
		}
		if info.Status != "" && info.Status != "active" {
			return fmt.Errorf("%w: secret slot not active", ErrRevalidationFailed)
		}
		secretVersion = info.Version
	}
	decision, err := s.policy.Evaluate(ctx, PolicyInput{
		TenantID:    rec.TenantID,
		UserID:      rec.UserID,
		ToolName:    def.Name,
		ToolVersion: def.Version,
		ConnectorID: def.ConnectorID,
	})
	if err != nil {
		return fmt.Errorf("%w: policy evaluation failed", ErrRevalidationFailed)
	}
	recomputed, err := ComputeDigest(DigestInput{
		TenantID:      rec.TenantID,
		ToolName:      rec.ToolName,
		ToolVersion:   def.Version,
		ConnectorID:   def.ConnectorID,
		ArgsCanonical: rec.ArgsCanonical,
		SecretSlot:    def.SecretSlot,
		SecretVersion: secretVersion,
		PolicyVersion: decision.PolicyVersion,
		ExecParams:    def.ExecParams(),
	})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrRevalidationFailed, err)
	}
	if recomputed != rec.Digest {
		return ErrDigestMismatch
	}
	if decision.Outcome == PolicyDeny {
		return fmt.Errorf("%w: policy now denies", ErrRevalidationFailed)
	}
	if rec.PolicyOutcome != "" && string(decision.Outcome) != rec.PolicyOutcome {
		return fmt.Errorf("%w: policy outcome changed", ErrRevalidationFailed)
	}
	// Schema re-check against the frozen canonical args.
	args, err := decodeCanonicalArgs(rec.ArgsCanonical)
	if err != nil {
		return fmt.Errorf("%w: frozen args unreadable", ErrRevalidationFailed)
	}
	for _, required := range def.RequiredArgs {
		v, present := args[required]
		if !present || v == nil {
			return fmt.Errorf("%w: required argument %q missing after change", ErrRevalidationFailed, required)
		}
	}
	if s.containsSecretMaterial(args) {
		return fmt.Errorf("%w: secret material in frozen args", ErrRevalidationFailed)
	}
	return nil
}

func (s *Service) invalidateAfterRevalidation(ctx context.Context, rec stepRecord, cause error) (Outcome, error) {
	target := StatusFailed
	auditType := "revalidation_failed"
	if errors.Is(cause, ErrApprovalExpired) {
		target = StatusExpired
		auditType = "approval_expired"
	}
	approvalStatus := ApprovalInvalidated
	if target == StatusExpired {
		approvalStatus = ApprovalExpired
	}
	from := []string{StatusApproved, StatusWaitingApproval}
	if _, err := s.transitionStep(ctx, rec, from, target,
		map[string]any{"error_text": s.redactText(cause.Error())}, auditType,
		map[string]any{"cause": cause.Error()}); err != nil {
		return Outcome{}, err
	}
	if rec.ApprovalID != "" {
		now := s.nowTime()
		_ = s.db.WithContext(ctx).Model(&approvalRecord{}).
			Where("id = ? AND status = ?", rec.ApprovalID, ApprovalPending).
			Updates(map[string]any{"status": approvalStatus, "decided_at": &now}).Error
	}
	reloaded, err := s.loadStep(ctx, rec.ID)
	if err != nil {
		return Outcome{}, err
	}
	return outcomeFromRecord(reloaded), nil
}

func (s *Service) expireApproval(ctx context.Context, appr approvalRecord, step stepRecord) (Outcome, error) {
	_, err := s.transitionStep(ctx, step, []string{StatusWaitingApproval, StatusApproved}, StatusExpired,
		map[string]any{"error_text": "approval expired"}, "approval_expired", map[string]any{})
	if err != nil {
		return Outcome{}, err
	}
	now := s.nowTime()
	_ = s.db.WithContext(ctx).Model(&approvalRecord{}).
		Where("id = ? AND status = ?", appr.ID, ApprovalPending).
		Updates(map[string]any{"status": ApprovalExpired, "decided_at": &now}).Error
	reloaded, err := s.loadStep(ctx, step.ID)
	if err != nil {
		return Outcome{}, err
	}
	return outcomeFromRecord(reloaded), nil
}

// decideApproval conditionally transitions pending->decision and
// waiting_approval->stepStatus in one transaction.
func (s *Service) decideApproval(ctx context.Context, appr approvalRecord, step stepRecord, approvalStatus, decidedBy, stepStatus, auditType string) (bool, error) {
	now := s.nowTime()
	changed := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&approvalRecord{}).
			Where("id = ? AND status = ?", appr.ID, ApprovalPending).
			Updates(map[string]any{
				"status":     approvalStatus,
				"decided_by": decidedBy,
				"decided_at": &now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		res2 := tx.Model(&stepRecord{}).
			Where("id = ? AND status = ?", step.ID, StatusWaitingApproval).
			Updates(map[string]any{"status": stepStatus, "updated_at": now})
		if res2.Error != nil {
			return res2.Error
		}
		if res2.RowsAffected == 0 {
			return fmt.Errorf("execution: step %s no longer waiting_approval", step.ID)
		}
		changed = true
		return insertAuditTx(tx, auditRecord{
			TenantID: step.TenantID, RunID: step.RunID, StepID: step.ID,
			EventType: auditType,
			Detail:    s.auditDetail(map[string]any{"approval_id": appr.ID, "decided_by": decidedBy}),
			CreatedAt: now,
		})
	})
	if err != nil {
		return false, fmt.Errorf("execution: decide approval: %w", err)
	}
	return changed, nil
}

func (s *Service) loadApprovalAndStep(ctx context.Context, actor ActorContext, approvalID string) (approvalRecord, stepRecord, error) {
	if actor.TenantID == "" {
		return approvalRecord{}, stepRecord{}, ErrMissingTenant
	}
	var appr approvalRecord
	if err := s.db.WithContext(ctx).Where("id = ?", approvalID).First(&appr).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return approvalRecord{}, stepRecord{}, ErrApprovalNotFound
		}
		return approvalRecord{}, stepRecord{}, fmt.Errorf("execution: load approval: %w", err)
	}
	step, err := s.loadStep(ctx, appr.StepID)
	if err != nil {
		return approvalRecord{}, stepRecord{}, err
	}
	if step.TenantID != actor.TenantID {
		return approvalRecord{}, stepRecord{}, ErrTenantMismatch
	}
	return appr, step, nil
}

func (s *Service) loadStep(ctx context.Context, stepID string) (stepRecord, error) {
	var rec stepRecord
	if err := s.db.WithContext(ctx).Where("id = ?", stepID).First(&rec).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return stepRecord{}, ErrStepNotFound
		}
		return stepRecord{}, fmt.Errorf("execution: load step: %w", err)
	}
	return rec, nil
}

func (s *Service) loadStepForTenant(ctx context.Context, tenantID, stepID string) (stepRecord, error) {
	if tenantID == "" {
		return stepRecord{}, ErrMissingTenant
	}
	var rec stepRecord
	if err := s.db.WithContext(ctx).
		Where("id = ? AND tenant_id = ?", stepID, tenantID).
		First(&rec).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return stepRecord{}, ErrStepNotFound
		}
		return stepRecord{}, fmt.Errorf("execution: load step: %w", err)
	}
	return rec, nil
}

// transitionStep conditionally moves a step between statuses and appends an
// audit event in the same transaction. Returns false when the conditional
// update lost a race.
func (s *Service) transitionStep(ctx context.Context, rec stepRecord, from []string, to string, fields map[string]any, auditType string, detail map[string]any) (bool, error) {
	updates := map[string]any{"status": to, "updated_at": s.nowTime()}
	for k, v := range fields {
		updates[k] = v
	}
	changed := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&stepRecord{}).
			Where("id = ? AND status IN ?", rec.ID, from).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		changed = true
		return insertAuditTx(tx, auditRecord{
			TenantID: rec.TenantID, RunID: rec.RunID, StepID: rec.ID,
			EventType: auditType,
			Detail:    s.auditDetail(detail),
			CreatedAt: s.nowTime(),
		})
	})
	if err != nil {
		return false, fmt.Errorf("execution: transition step to %s: %w", to, err)
	}
	return changed, nil
}

func ensureRunTx(tx *gorm.DB, run runRecord) error {
	var existing runRecord
	err := tx.Where("id = ?", run.ID).First(&existing).Error
	if err == nil {
		if existing.TenantID != run.TenantID {
			return ErrTenantMismatch
		}
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("execution: load run: %w", err)
	}
	if err := tx.Create(&run).Error; err != nil {
		return fmt.Errorf("execution: insert run: %w", err)
	}
	return nil
}

func insertAuditTx(tx *gorm.DB, rec auditRecord) error {
	if err := tx.Create(&rec).Error; err != nil {
		return fmt.Errorf("execution: insert audit event: %w", err)
	}
	return nil
}

func (s *Service) auditDetail(detail map[string]any) string {
	if detail == nil {
		detail = map[string]any{}
	}
	raw, err := json.Marshal(s.redactValue(detail))
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") || strings.Contains(msg, "constraint failed")
}

func outcomeFromRecord(rec stepRecord) Outcome {
	return Outcome{
		StepID:     rec.ID,
		RunID:      rec.RunID,
		Status:     rec.Status,
		ApprovalID: rec.ApprovalID,
		Summary:    summarizeResult(rec.ResultJSON),
		Error:      rec.ErrorText,
	}
}

func decodeCanonicalArgs(canonical string) (map[string]any, error) {
	decoded, err := decodeJSONNumberAware([]byte(canonical))
	if err != nil {
		return nil, err
	}
	normalized := normalizeNumbers(decoded)
	m, ok := normalized.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("execution: canonical args are not an object")
	}
	return m, nil
}

func normalizeNumbers(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, item := range t {
			out[k] = normalizeNumbers(item)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = normalizeNumbers(item)
		}
		return out
	case json.Number:
		if i, err := strconv.ParseInt(string(t), 10, 64); err == nil {
			return i
		}
		if f, err := strconv.ParseFloat(string(t), 64); err == nil {
			return f
		}
		return string(t)
	default:
		return v
	}
}
