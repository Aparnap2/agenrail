package sessions

import (
	"context"
	"errors"
)

// PurgeTenant deletes every prototype link (and its ADK session) belonging
// to a tenant. Used by client offboarding purge.
func (s *Store) PurgeTenant(ctx context.Context, tenantID string) error {
	if s == nil || s.db == nil {
		return errors.New("sessions: store is not open")
	}
	if tenantID == "" {
		return errors.New("sessions: tenant id is required")
	}
	links, err := s.listLinks(ctx)
	if err != nil {
		return err
	}
	for _, link := range links {
		if link.TenantID != tenantID {
			continue
		}
		_ = s.DeleteSession(ctx, link.Ref)
	}
	return nil
}
