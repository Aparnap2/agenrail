package sessions

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Backup writes a consistent VACUUM INTO snapshot of adk_sessions.db (ADK
// sessions/events plus the prototype linkage table) to destPath. The
// destination must not already exist. Open the backup with Open to restore;
// a restored session must still reconcile against its restored link.
func (s *Store) Backup(ctx context.Context, destPath string) error {
	if s == nil || s.db == nil {
		return errors.New("sessions: store is not open")
	}
	if strings.TrimSpace(destPath) == "" {
		return errors.New("sessions: backup destination is required")
	}
	if _, err := os.Stat(destPath); err == nil {
		return fmt.Errorf("sessions: backup destination %q already exists", destPath)
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return fmt.Errorf("sessions: backup directory: %w", err)
	}
	escaped := strings.ReplaceAll(destPath, "'", "''")
	query := fmt.Sprintf("VACUUM INTO '%s'", escaped)
	if err := s.db.WithContext(ctx).Exec(query).Error; err != nil {
		return fmt.Errorf("sessions: VACUUM INTO backup: %w", err)
	}
	return nil
}
