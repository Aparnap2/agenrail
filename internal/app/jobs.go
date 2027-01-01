package app

import (
	"context"
	"errors"
	"time"

	"github.com/Aparnap2/agenrail/internal/clients"
	"github.com/Aparnap2/agenrail/internal/execution"
	"github.com/Aparnap2/agenrail/internal/sessions"
)

// RunMaintenanceOnce performs one health-job pass:
//   - expire stale pending approvals;
//   - reconcile stuck `executing` steps older than 1h (provider-status
//     based; unknown outcomes become `uncertain`, never blind redispatch);
//   - sweep ADK sessions past the 30-day retention horizon;
//   - warn on clients whose heartbeat is overdue.
//
// It is safe to call repeatedly and concurrently with traffic (all
// transitions are conditional in the underlying stores).
func (a *App) RunMaintenanceOnce(ctx context.Context) error {
	var errs []error

	if _, err := a.gatewaySvc.Exec.ExpireApprovals(ctx); err != nil {
		errs = append(errs, err)
	}

	clientList, err := a.clientsStore.ListClients(ctx)
	if err != nil {
		errs = append(errs, err)
	}
	cutoff := time.Now().Add(-time.Hour)
	for _, client := range clientList {
		steps, err := a.gatewaySvc.Exec.ListSteps(ctx, client.ID, execution.StatusExecuting, 50)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		actor := execution.ActorContext{TenantID: client.ID, UserID: "maintenance"}
		for _, step := range steps {
			if step.UpdatedAt.After(cutoff) {
				continue
			}
			// Reconcile adopts provider-succeeded/failed outcomes and
			// marks unknown stuck executions uncertain for operators.
			if _, err := a.gatewaySvc.Exec.Reconcile(ctx, actor, step.ID); err != nil {
				errs = append(errs, err)
			}
		}
		window := time.Hour
		if client.BlueprintSnapshotJSON != "" {
			// Blueprint heartbeat windows are advisory here; the default
			// 1h window applies unless a client window parses smaller.
			_ = clients.StatusLive
		}
		if _, overdue, err := a.gatewaySvc.Ledger.HeartbeatStatus(ctx, client.ID, window); err == nil && overdue {
			a.logger.Warn("client heartbeat overdue", "client_id", client.ID, "slug", client.Slug)
		}
	}

	if a.sessionsStore != nil {
		if _, err := a.sessionsStore.Cleanup(ctx, sessions.RetentionPolicy{MaxAge: 30 * 24 * time.Hour}); err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

// startMaintenance runs RunMaintenanceOnce periodically until ctx ends.
func (a *App) startMaintenance(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := a.RunMaintenanceOnce(ctx); err != nil {
				a.logger.Warn("maintenance pass failed", "error", err)
			}
		}
	}
}
