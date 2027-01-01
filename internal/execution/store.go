package execution

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Deps are the service's injected providers (fakes in POC 3, real in Gate 3).
type Deps struct {
	Registry   ToolRegistry
	Policy     PolicyProvider
	Secrets    SecretProvider
	Budgets    BudgetProvider
	Connectors map[string]Connector
	Tokens     TokenVerifier
}

// Service is the unified ToolExecutionService prototype. Open it on a
// dedicated SQLite file; deliveries/audits persist across reopen.
type Service struct {
	db              *gorm.DB
	registry        ToolRegistry
	policy          PolicyProvider
	secrets         SecretProvider
	budgets         BudgetProvider
	connectors      map[string]Connector
	tokens          TokenVerifier
	forbiddenValues []string
	approvalTTL     time.Duration
	faultHook       func(point string)
	now             func() time.Time
}

// Option configures Open.
type Option func(*Service)

// WithForbiddenValues registers secret sentinel values redacted from every
// stored/returned surface and rejected in requests.
func WithForbiddenValues(values ...string) Option {
	return func(s *Service) {
		for _, v := range values {
			if v != "" {
				s.forbiddenValues = append(s.forbiddenValues, v)
			}
		}
	}
}

// WithApprovalTTL sets how long a pending approval stays valid (default 1h).
func WithApprovalTTL(ttl time.Duration) Option {
	return func(s *Service) { s.approvalTTL = ttl }
}

// WithFaultHook installs a deterministic fault-injection hook invoked at
// named points (used by the crash-fault matrix tests; production passes nil).
// A panic in the hook propagates to the caller, simulating a crash at that
// exact boundary; durable state is whatever was committed before the point.
func WithFaultHook(hook func(point string)) Option {
	return func(s *Service) { s.faultHook = hook }
}

// WithClock overrides the service clock (expiry tests run on an injected
// clock instead of sleeping).
func WithClock(now func() time.Time) Option {
	return func(s *Service) { s.now = now }
}

func (s *Service) fault(point string) {
	if s != nil && s.faultHook != nil {
		s.faultHook(point)
	}
}

func (s *Service) nowTime() time.Time {
	if s != nil && s.now != nil {
		return s.now()
	}
	return time.Now()
}

// Open creates the prototype execution database at path (WAL, busy timeout)
// and migrates the minimal schema. It fails closed on a bad path.
func Open(path string, deps Deps, opts ...Option) (*Service, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("execution: database path is required")
	}
	if deps.Registry == nil || deps.Policy == nil || deps.Secrets == nil || deps.Budgets == nil || deps.Tokens == nil {
		return nil, errors.New("execution: registry, policy, secrets, budgets and tokens are required")
	}
	if len(deps.Connectors) == 0 {
		return nil, errors.New("execution: at least one connector is required")
	}
	dir := filepath.Dir(path)
	if dir != "." && dir != "" {
		if _, err := os.Stat(dir); err != nil {
			return nil, fmt.Errorf("execution: database directory: %w", err)
		}
	}

	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("execution: open database: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("execution: database handle: %w", err)
	}
	// Single serialized connection for the prototype store: per-connection
	// PRAGMAs then apply deterministically (the G2-1 pool lesson), and
	// concurrent transactions cannot surface SQLITE_BUSY. The C08 test
	// proves no transaction is held during provider calls via a second
	// connection, which a held write transaction would block.
	sqlDB.SetMaxOpenConns(1)
	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("execution: ping database: %w", err)
	}
	if err := db.Exec("PRAGMA journal_mode(WAL)").Error; err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("execution: enable WAL: %w", err)
	}
	if err := db.Exec("PRAGMA busy_timeout(5000)").Error; err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("execution: set busy timeout: %w", err)
	}
	if err := db.AutoMigrate(&runRecord{}, &stepRecord{}, &approvalRecord{}, &auditRecord{}); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("execution: migrate schema: %w", err)
	}

	svc := &Service{
		db:          db,
		registry:    deps.Registry,
		policy:      deps.Policy,
		secrets:     deps.Secrets,
		budgets:     deps.Budgets,
		connectors:  deps.Connectors,
		tokens:      deps.Tokens,
		approvalTTL: time.Hour,
		now:         time.Now,
	}
	for _, opt := range opts {
		opt(svc)
	}
	return svc, nil
}

// Close releases the database handle.
func (s *Service) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	sqlDB, err := s.db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

// TokenVerifier exposes the configured verifier for wiring the prototype
// HTTP handler's auth step (it is already used for that internally).
func (s *Service) TokenVerifier() TokenVerifier { return s.tokens }

func newID(prefix string) string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return prefix + hex.EncodeToString(b[:])
}

// --- durable records (prototype schema; Gate 3 replaces with ledger) ---

type runRecord struct {
	ID        string `gorm:"primaryKey"`
	TenantID  string `gorm:"not null;index"`
	UserID    string
	SessionID string
	Status    string `gorm:"not null"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (runRecord) TableName() string { return "agent_runs_proto" }

type stepRecord struct {
	ID             string `gorm:"primaryKey"`
	TenantID       string `gorm:"not null;uniqueIndex:idx_tenant_idem,priority:1"`
	IdempotencyKey string `gorm:"not null;uniqueIndex:idx_tenant_idem,priority:2"`
	RunID          string `gorm:"not null;index"`
	UserID         string
	TokenID        string `gorm:"index"`
	ToolName       string `gorm:"not null"`
	ToolVersion    string `gorm:"not null"`
	ConnectorID    string `gorm:"not null"`
	SecretSlot     string
	SecretVersion  string
	PolicyVersion  string
	PolicyOutcome  string
	ArgsCanonical  string `gorm:"not null"`
	ExecParamsJSON string
	Digest         string `gorm:"not null"`
	DigestVersion  string `gorm:"not null"`
	Status         string `gorm:"not null;index"`
	ApprovalID     string `gorm:"index"`
	ReservationID  string
	ResultJSON     string
	ErrorText      string
	ExpiresAt      *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (stepRecord) TableName() string { return "tool_steps_proto" }

type approvalRecord struct {
	ID        string `gorm:"primaryKey"`
	StepID    string `gorm:"not null;uniqueIndex"`
	TenantID  string `gorm:"not null;index"`
	Digest    string `gorm:"not null"`
	Status    string `gorm:"not null;index"`
	DecidedBy string
	CreatedAt time.Time
	ExpiresAt time.Time
	DecidedAt *time.Time
}

func (approvalRecord) TableName() string { return "pending_approvals_proto" }

type auditRecord struct {
	ID        int64  `gorm:"primaryKey;autoIncrement"`
	TenantID  string `gorm:"not null;index"`
	RunID     string `gorm:"index"`
	StepID    string `gorm:"index"`
	EventType string `gorm:"not null"`
	Detail    string
	CreatedAt time.Time
}

func (auditRecord) TableName() string { return "audit_events_proto" }

func toStep(rec stepRecord) Step {
	return Step{
		ID:             rec.ID,
		RunID:          rec.RunID,
		TenantID:       rec.TenantID,
		TokenID:        rec.TokenID,
		ToolName:       rec.ToolName,
		ToolVersion:    rec.ToolVersion,
		ConnectorID:    rec.ConnectorID,
		Status:         rec.Status,
		Digest:         rec.Digest,
		DigestVersion:  rec.DigestVersion,
		SecretSlot:     rec.SecretSlot,
		SecretVersion:  rec.SecretVersion,
		PolicyVersion:  rec.PolicyVersion,
		PolicyOutcome:  rec.PolicyOutcome,
		IdempotencyKey: rec.IdempotencyKey,
		ApprovalID:     rec.ApprovalID,
		ReservationID:  rec.ReservationID,
		ArgsCanonical:  rec.ArgsCanonical,
		ResultSummary:  summarizeResult(rec.ResultJSON),
		Error:          rec.ErrorText,
		ExpiresAt:      rec.ExpiresAt,
		CreatedAt:      rec.CreatedAt,
		UpdatedAt:      rec.UpdatedAt,
	}
}

func summarizeResult(resultJSON string) string {
	if resultJSON == "" {
		return ""
	}
	var decoded struct {
		Summary string `json:"summary"`
	}
	if err := json.Unmarshal([]byte(resultJSON), &decoded); err != nil {
		return ""
	}
	return decoded.Summary
}
