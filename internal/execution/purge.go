package execution

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
)

// PurgeTenant deletes every run/step/approval/audit row for a tenant
// (client offboarding purge, Gate 5). Budgets/secrets/files are purged by
// their owning stores; this covers the execution ledger only.
func (s *Service) PurgeTenant(ctx context.Context, tenantID string) error {
	if s == nil || s.db == nil {
		return errors.New("execution: service is not open")
	}
	if tenantID == "" {
		return errors.New("execution: tenant id is required")
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var stepIDs []string
		if err := tx.Model(&stepRecord{}).Where("tenant_id = ?", tenantID).Pluck("id", &stepIDs).Error; err != nil {
			return fmt.Errorf("execution: list tenant steps: %w", err)
		}
		if len(stepIDs) > 0 {
			if err := tx.Where("step_id IN ?", stepIDs).Delete(&approvalRecord{}).Error; err != nil {
				return fmt.Errorf("execution: purge approvals: %w", err)
			}
		}
		if err := tx.Where("tenant_id = ?", tenantID).Delete(&auditRecord{}).Error; err != nil {
			return fmt.Errorf("execution: purge audit: %w", err)
		}
		if err := tx.Where("tenant_id = ?", tenantID).Delete(&stepRecord{}).Error; err != nil {
			return fmt.Errorf("execution: purge steps: %w", err)
		}
		if err := tx.Where("tenant_id = ?", tenantID).Delete(&runRecord{}).Error; err != nil {
			return fmt.Errorf("execution: purge runs: %w", err)
		}
		return nil
	})
}
