package execution

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// ApprovalView is the safe approval read surface.
type ApprovalView struct {
	ID         string
	StepID     string
	TenantID   string
	Digest     string
	Status     string
	DecidedBy  string
	ExpiresAt  time.Time
	CreatedAt  time.Time
	DecidedAt  *time.Time
	StepStatus string
	ToolName   string
}

// RunView is a run summary for owner listing.
type RunView struct {
	ID        string
	TenantID  string
	UserID    string
	SessionID string
	Status    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ListSteps returns tenant-scoped steps, optionally filtered by status.
func (s *Service) ListSteps(ctx context.Context, tenantID, status string, limit int) ([]Step, error) {
	if tenantID == "" {
		return nil, ErrMissingTenant
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var recs []stepRecord
	if err := query.Order("created_at DESC").Limit(limit).Find(&recs).Error; err != nil {
		return nil, fmt.Errorf("execution: list steps: %w", err)
	}
	steps := make([]Step, 0, len(recs))
	for _, rec := range recs {
		steps = append(steps, toStep(rec))
	}
	return steps, nil
}

// ListApprovals returns tenant-scoped approvals with their step status.
func (s *Service) ListApprovals(ctx context.Context, tenantID, status string, limit int) ([]ApprovalView, error) {
	if tenantID == "" {
		return nil, ErrMissingTenant
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var recs []approvalRecord
	if err := query.Order("created_at DESC").Limit(limit).Find(&recs).Error; err != nil {
		return nil, fmt.Errorf("execution: list approvals: %w", err)
	}
	views := make([]ApprovalView, 0, len(recs))
	for _, rec := range recs {
		view := ApprovalView{
			ID: rec.ID, StepID: rec.StepID, TenantID: rec.TenantID,
			Digest: rec.Digest, Status: rec.Status, DecidedBy: rec.DecidedBy,
			ExpiresAt: rec.ExpiresAt, CreatedAt: rec.CreatedAt, DecidedAt: rec.DecidedAt,
		}
		if step, err := s.loadStep(ctx, rec.StepID); err == nil {
			view.StepStatus = step.Status
			view.ToolName = step.ToolName
		}
		views = append(views, view)
	}
	return views, nil
}

// ListRuns returns tenant-scoped runs.
func (s *Service) ListRuns(ctx context.Context, tenantID string, limit int) ([]RunView, error) {
	if tenantID == "" {
		return nil, ErrMissingTenant
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var recs []runRecord
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", tenantID).
		Order("created_at DESC").Limit(limit).Find(&recs).Error; err != nil {
		return nil, fmt.Errorf("execution: list runs: %w", err)
	}
	views := make([]RunView, 0, len(recs))
	for _, rec := range recs {
		views = append(views, RunView{
			ID: rec.ID, TenantID: rec.TenantID, UserID: rec.UserID,
			SessionID: rec.SessionID, Status: rec.Status,
			CreatedAt: rec.CreatedAt, UpdatedAt: rec.UpdatedAt,
		})
	}
	return views, nil
}

// GetApproval returns one approval with step context (owner routing).
func (s *Service) GetApproval(ctx context.Context, approvalID string) (ApprovalView, error) {
	var rec approvalRecord
	if err := s.db.WithContext(ctx).Where("id = ?", approvalID).First(&rec).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ApprovalView{}, ErrApprovalNotFound
		}
		return ApprovalView{}, fmt.Errorf("execution: load approval: %w", err)
	}
	view := ApprovalView{
		ID: rec.ID, StepID: rec.StepID, TenantID: rec.TenantID,
		Digest: rec.Digest, Status: rec.Status, DecidedBy: rec.DecidedBy,
		ExpiresAt: rec.ExpiresAt, CreatedAt: rec.CreatedAt, DecidedAt: rec.DecidedAt,
	}
	if step, err := s.loadStep(ctx, rec.StepID); err == nil {
		view.StepStatus = step.Status
		view.ToolName = step.ToolName
	}
	return view, nil
}
