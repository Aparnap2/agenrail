package sessions

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// linkRecord is the prototype run/session linkage table. Gate 3 replaces it
// with the authoritative agent_runs/tool_steps ledger; Gate 2 only needs to
// prove that links survive restart and drive reconciliation/retention.
type linkRecord struct {
	RunID     string `gorm:"primaryKey"`
	TenantID  string `gorm:"not null;index"`
	AppName   string `gorm:"not null;uniqueIndex:idx_link_session,priority:1"`
	UserID    string `gorm:"not null;uniqueIndex:idx_link_session,priority:2"`
	SessionID string `gorm:"not null;uniqueIndex:idx_link_session,priority:3"`
	Status    string `gorm:"not null;index"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (linkRecord) TableName() string { return "agenrail_run_sessions" }

func toLink(rec linkRecord) Link {
	return Link{
		RunID:     rec.RunID,
		TenantID:  rec.TenantID,
		Ref:       Ref{AppName: rec.AppName, UserID: rec.UserID, SessionID: rec.SessionID},
		Status:    rec.Status,
		CreatedAt: rec.CreatedAt,
		UpdatedAt: rec.UpdatedAt,
	}
}

// recordLink inserts a new link. RunID must be unique.
func (s *Store) recordLink(ctx context.Context, link Link) error {
	if link.RunID == "" || link.Ref.SessionID == "" {
		return errors.New("sessions: run_id and session_id are required for a link")
	}
	rec := linkRecord{
		RunID:     link.RunID,
		TenantID:  link.TenantID,
		AppName:   link.Ref.AppName,
		UserID:    link.Ref.UserID,
		SessionID: link.Ref.SessionID,
		Status:    link.Status,
	}
	if err := s.db.WithContext(ctx).Create(&rec).Error; err != nil {
		return fmt.Errorf("sessions: insert link: %w", err)
	}
	return nil
}

// LinkRun records a prototype link for an already-created ADK session.
// It intentionally does not verify the ADK session exists: reconciliation
// (not link creation) is responsible for detecting missing sessions.
func (s *Store) LinkRun(ctx context.Context, link Link) error {
	if s == nil || s.db == nil {
		return errors.New("sessions: store is not open")
	}
	if link.Ref.AppName == "" {
		link.Ref.AppName = AppName
	}
	if link.Status == "" {
		link.Status = StatusActive
	}
	return s.recordLink(ctx, link)
}

// GetLinkByRun returns the link for a run ID.
func (s *Store) GetLinkByRun(ctx context.Context, runID string) (Link, error) {
	if s == nil || s.db == nil {
		return Link{}, errors.New("sessions: store is not open")
	}
	var rec linkRecord
	err := s.db.WithContext(ctx).Where("run_id = ?", runID).First(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Link{}, ErrRunNotFound
	}
	if err != nil {
		return Link{}, fmt.Errorf("sessions: query link by run: %w", err)
	}
	return toLink(rec), nil
}

// GetLinkBySession returns the link for a session reference.
func (s *Store) GetLinkBySession(ctx context.Context, ref Ref) (Link, error) {
	if s == nil || s.db == nil {
		return Link{}, errors.New("sessions: store is not open")
	}
	if ref.AppName == "" {
		ref.AppName = AppName
	}
	var rec linkRecord
	err := s.db.WithContext(ctx).
		Where("app_name = ? AND user_id = ? AND session_id = ?", ref.AppName, ref.UserID, ref.SessionID).
		First(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Link{}, ErrLinkNotFound
	}
	if err != nil {
		return Link{}, fmt.Errorf("sessions: query link by session: %w", err)
	}
	return toLink(rec), nil
}

// SetRunStatus updates a link's status and refreshes UpdatedAt.
func (s *Store) SetRunStatus(ctx context.Context, runID, status string) error {
	if s == nil || s.db == nil {
		return errors.New("sessions: store is not open")
	}
	if status == "" {
		return errors.New("sessions: status is required")
	}
	res := s.db.WithContext(ctx).Model(&linkRecord{}).
		Where("run_id = ?", runID).
		Updates(map[string]any{"status": status, "updated_at": time.Now().UTC()})
	if res.Error != nil {
		return fmt.Errorf("sessions: update run status: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrRunNotFound
	}
	return nil
}

// MarkInterrupted transitions an active link to interrupted after a crash or
// detach. It is a no-op for terminal links.
func (s *Store) MarkInterrupted(ctx context.Context, runID string) error {
	link, err := s.GetLinkByRun(ctx, runID)
	if err != nil {
		return err
	}
	if TerminalStatus(link.Status) {
		return nil
	}
	return s.SetRunStatus(ctx, runID, StatusInterrupted)
}

func (s *Store) deleteLinkBySession(ctx context.Context, ref Ref) error {
	if ref.AppName == "" {
		ref.AppName = AppName
	}
	return s.db.WithContext(ctx).
		Where("app_name = ? AND user_id = ? AND session_id = ?", ref.AppName, ref.UserID, ref.SessionID).
		Delete(&linkRecord{}).Error
}

func (s *Store) deleteLinkByRun(ctx context.Context, runID string) error {
	return s.db.WithContext(ctx).Where("run_id = ?", runID).Delete(&linkRecord{}).Error
}

// listLinks returns every prototype link (retention/recovery sweeps).
func (s *Store) listLinks(ctx context.Context) ([]Link, error) {
	var recs []linkRecord
	if err := s.db.WithContext(ctx).Order("created_at ASC, run_id ASC").Find(&recs).Error; err != nil {
		return nil, fmt.Errorf("sessions: list links: %w", err)
	}
	links := make([]Link, 0, len(recs))
	for _, rec := range recs {
		links = append(links, toLink(rec))
	}
	return links, nil
}
