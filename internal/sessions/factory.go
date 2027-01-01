package sessions

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/glebarez/sqlite"
	"google.golang.org/adk/v2/session"
	adkdb "google.golang.org/adk/v2/session/database"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Store is the Gate 2 session factory: a sanitizing wrapper over ADK's
// database-backed session service plus the prototype linkage ledger, both on
// one dedicated adk_sessions.db file.
type Store struct {
	db              *gorm.DB
	adk             session.Service
	forbiddenValues []string
}

// Option configures Open.
type Option func(*Store)

// WithForbiddenValues registers secret sentinel values that must never be
// persisted into ADK state or events. In production (Gate 3) the vault
// integration supplies real secret values; Gate 2 tests supply sentinels.
func WithForbiddenValues(values ...string) Option {
	return func(s *Store) {
		for _, v := range values {
			if v != "" {
				s.forbiddenValues = append(s.forbiddenValues, v)
			}
		}
	}
}

// Open opens (or creates) the ADK session database at path, runs ADK's
// AutoMigrate plus the prototype linkage migration, and returns a Store.
//
// It fails closed: a missing parent directory, an unwritable path, or a
// corrupt database file returns an error. There is never an in-memory
// fallback (ADR-0003).
func Open(path string, opts ...Option) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("sessions: database path is required")
	}
	dir := filepath.Dir(path)
	if dir != "." && dir != "" {
		if _, err := os.Stat(dir); err != nil {
			return nil, fmt.Errorf("sessions: database directory: %w", err)
		}
	}

	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("sessions: open database: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("sessions: database handle: %w", err)
	}
	// Serialize access on a single connection: the dedicated prototype DB is
	// single-writer, and this avoids glebarez/SQLite locked errors under the
	// concurrent-access tests while keeping WAL recovery semantics.
	sqlDB.SetMaxOpenConns(1)
	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("sessions: ping database: %w", err)
	}
	if err := db.Exec("PRAGMA journal_mode(WAL)").Error; err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("sessions: enable WAL: %w", err)
	}

	svc, err := adkdb.NewSessionServiceFromDB(db)
	if err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("sessions: create ADK session service: %w", err)
	}
	if err := adkdb.AutoMigrate(svc); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("sessions: migrate ADK schema: %w", err)
	}
	if err := db.AutoMigrate(&linkRecord{}); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("sessions: migrate linkage schema: %w", err)
	}

	store := &Store{db: db}
	for _, opt := range opts {
		opt(store)
	}
	store.adk = &sanitizingService{next: svc, store: store}
	return store, nil
}

// Close releases the underlying database. It is safe to call more than once
// only through the sqlDB handle; prefer a single Close per Store.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	sqlDB, err := s.db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

// ADKService returns the sanitizing ADK session service for runner wiring.
// This is a composition-root seam: the ADK runner receives it, application
// services must use the narrow Store methods instead.
func (s *Store) ADKService() session.Service {
	if s == nil {
		return nil
	}
	return s.adk
}

// CreateSession creates an ADK session through the sanitizing wrapper and,
// when RunID is set, records the prototype run/session link.
func (s *Store) CreateSession(ctx context.Context, req CreateRequest) (Ref, error) {
	if s == nil || s.db == nil {
		return Ref{}, errors.New("sessions: store is not open")
	}
	ref := req.Ref
	if ref.AppName == "" {
		ref.AppName = AppName
	}
	if ref.UserID == "" || ref.SessionID == "" {
		return Ref{}, errors.New("sessions: user_id and session_id are required")
	}
	if err := s.checkNoSecrets(req.State); err != nil {
		return Ref{}, err
	}

	created, err := s.adk.Create(ctx, &session.CreateRequest{
		AppName:   ref.AppName,
		UserID:    ref.UserID,
		SessionID: ref.SessionID,
		State:     req.State,
	})
	if err != nil {
		return Ref{}, fmt.Errorf("sessions: create ADK session: %w", err)
	}
	ref.SessionID = created.Session.ID()

	if req.RunID != "" {
		status := req.Status
		if status == "" {
			status = StatusActive
		}
		link := Link{
			RunID:    req.RunID,
			TenantID: req.TenantID,
			Ref:      ref,
			Status:   status,
		}
		if err := s.recordLink(ctx, link); err != nil {
			// Best effort: do not leave an orphan behind a failed link write.
			_ = s.adk.Delete(ctx, &session.DeleteRequest{
				AppName: ref.AppName, UserID: ref.UserID, SessionID: ref.SessionID,
			})
			return Ref{}, fmt.Errorf("sessions: record run link: %w", err)
		}
	}
	return ref, nil
}

// GetSession returns a summary of one stored session, or an error wrapping
// session.ErrNotFound when it does not exist.
func (s *Store) GetSession(ctx context.Context, ref Ref) (Info, error) {
	if s == nil {
		return Info{}, errors.New("sessions: store is not open")
	}
	if ref.AppName == "" {
		ref.AppName = AppName
	}
	got, err := s.adk.Get(ctx, &session.GetRequest{
		AppName: ref.AppName, UserID: ref.UserID, SessionID: ref.SessionID,
	})
	if err != nil {
		return Info{}, err
	}
	return infoFromSession(got.Session), nil
}

// ListSessions returns summaries for one app/user pair. ADK List returns an
// empty result for unknown pairs.
func (s *Store) ListSessions(ctx context.Context, appName, userID string) ([]Info, error) {
	if s == nil {
		return nil, errors.New("sessions: store is not open")
	}
	if appName == "" {
		appName = AppName
	}
	resp, err := s.adk.List(ctx, &session.ListRequest{AppName: appName, UserID: userID})
	if err != nil {
		return nil, err
	}
	infos := make([]Info, 0, len(resp.Sessions))
	for _, sess := range resp.Sessions {
		infos = append(infos, infoFromSession(sess))
	}
	return infos, nil
}

// DeleteSession deletes an ADK session and, when present, its prototype link.
func (s *Store) DeleteSession(ctx context.Context, ref Ref) error {
	if s == nil {
		return errors.New("sessions: store is not open")
	}
	if ref.AppName == "" {
		ref.AppName = AppName
	}
	if err := s.adk.Delete(ctx, &session.DeleteRequest{
		AppName: ref.AppName, UserID: ref.UserID, SessionID: ref.SessionID,
	}); err != nil {
		return fmt.Errorf("sessions: delete ADK session: %w", err)
	}
	_ = s.deleteLinkBySession(ctx, ref)
	return nil
}

func infoFromSession(sess session.Session) Info {
	return Info{
		Ref: Ref{
			AppName:   sess.AppName(),
			UserID:    sess.UserID(),
			SessionID: sess.ID(),
		},
		LastUpdateTime: sess.LastUpdateTime(),
		// Events().Len() is available on the ADK Events collection used by
		// the pinned spike (v2.11.0).
		EventCount: sess.Events().Len(),
	}
}

// sanitizingService wraps the ADK database service and rejects secret-bearing
// creates/appends before anything is persisted.
type sanitizingService struct {
	next  session.Service
	store *Store
}

func (w *sanitizingService) Create(ctx context.Context, req *session.CreateRequest) (*session.CreateResponse, error) {
	if req != nil {
		if err := w.store.checkNoSecrets(req.State); err != nil {
			return nil, err
		}
	}
	return w.next.Create(ctx, req)
}

func (w *sanitizingService) Get(ctx context.Context, req *session.GetRequest) (*session.GetResponse, error) {
	return w.next.Get(ctx, req)
}

func (w *sanitizingService) List(ctx context.Context, req *session.ListRequest) (*session.ListResponse, error) {
	return w.next.List(ctx, req)
}

func (w *sanitizingService) Delete(ctx context.Context, req *session.DeleteRequest) error {
	return w.next.Delete(ctx, req)
}

func (w *sanitizingService) AppendEvent(ctx context.Context, sess session.Session, event *session.Event) error {
	if event != nil {
		if err := w.store.checkNoSecrets(event); err != nil {
			return err
		}
		if len(event.Actions.StateDelta) > 0 {
			if err := w.store.checkNoSecrets(event.Actions.StateDelta); err != nil {
				return err
			}
		}
	}
	return w.next.AppendEvent(ctx, sess, event)
}
