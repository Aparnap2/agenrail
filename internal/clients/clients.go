// Package clients is Agenrail's client lifecycle store (blueprints,
// snapshots, agent tokens, intake links, and file metadata/blobs).
//
// This is the Gate 3 product store behind the gateway: storage is a
// dedicated SQLite file in the data directory (glebarez/GORM), tenant
// identity is always the client ID resolved from a verified token, and
// plaintext tokens/links are never persisted (hashes only).
package clients

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// DBFileName is the clients database file inside the data directory.
const DBFileName = "clients.db"

// Client lifecycle states.
const (
	StatusIntake     = "intake"
	StatusBuilding   = "building"
	StatusLive       = "live"
	StatusPaused     = "paused"
	StatusOffboarded = "offboarded"
)

var (
	ErrNotFound          = errors.New("clients: not found")
	ErrSlugTaken         = errors.New("clients: slug already taken")
	ErrInvalidTransition = errors.New("clients: invalid lifecycle transition")
	ErrUnknownBlueprint  = errors.New("clients: unknown blueprint")
	ErrClientInactive    = errors.New("clients: client is not live")
	ErrTokenRevoked      = errors.New("clients: token revoked")
	ErrTokenExpired      = errors.New("clients: token expired")
	ErrIntakeExpired     = errors.New("clients: intake link expired")
	ErrIntakeRevoked     = errors.New("clients: intake link revoked")
	ErrIntakeExhausted   = errors.New("clients: intake link use limit reached")
	ErrFileTooLarge      = errors.New("clients: file exceeds size limit")
	ErrUnsupportedFile   = errors.New("clients: unsupported file type")
)

// Client is the safe client view.
type Client struct {
	ID                    string
	Slug                  string
	Name                  string
	Status                string
	BlueprintName         string
	BlueprintVersion      string
	BlueprintSnapshotJSON string
	SpendCapMicros        int64
	Currency              string
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

// Blueprint is a versioned starter template. Cloning freezes a snapshot
// into the client row; later blueprint edits never mutate existing clients.
type Blueprint struct {
	Name                   string   `json:"name"`
	Version                string   `json:"version"`
	Title                  string   `json:"title"`
	Description            string   `json:"description"`
	RequiredSecretSlots    []string `json:"required_secret_slots"`
	Tools                  []string `json:"tools"`
	ApprovalRules          []string `json:"approval_rules"`
	Checklist              []string `json:"checklist"`
	HeartbeatWindowMinutes int      `json:"heartbeat_window_minutes"`
}

// StarterBlueprints returns the three v1 starter blueprints.
func StarterBlueprints() []Blueprint {
	return []Blueprint{
		{
			Name: "lead-qualification", Version: "v1", Title: "Lead Qualification",
			Description:            "Qualify inbound leads, enrich, and route notifications.",
			RequiredSecretSlots:    []string{"crm_api_key"},
			Tools:                  []string{"knowledge.search", "crm.upsert_lead"},
			ApprovalRules:          []string{"crm.upsert_lead requires approval"},
			Checklist:              []string{"connect CRM", "upload qualification criteria"},
			HeartbeatWindowMinutes: 60,
		},
		{
			Name: "support-rag", Version: "v1", Title: "Support RAG",
			Description:            "Answer client questions from governed knowledge with citations.",
			RequiredSecretSlots:    []string{"support_api_key"},
			Tools:                  []string{"knowledge.search"},
			ApprovalRules:          []string{},
			Checklist:              []string{"upload support documents", "test retrieval"},
			HeartbeatWindowMinutes: 120,
		},
		{
			Name: "booking-follow-up", Version: "v1", Title: "Booking Follow-Up",
			Description:            "Follow up on bookings and send reminders under approval policy.",
			RequiredSecretSlots:    []string{"calendar_api_key", "messaging_api_key"},
			Tools:                  []string{"knowledge.search", "messaging.send"},
			ApprovalRules:          []string{"messaging.send requires approval"},
			Checklist:              []string{"connect calendar", "configure reminder templates"},
			HeartbeatWindowMinutes: 30,
		},
	}
}

// Store is the clients service.
type Store struct {
	db      *gorm.DB
	dataDir string
}

type clientRow struct {
	ID                    string `gorm:"primaryKey"`
	Slug                  string `gorm:"not null;uniqueIndex"`
	Name                  string
	Status                string `gorm:"not null;index"`
	BlueprintName         string
	BlueprintVersion      string
	BlueprintSnapshotJSON string
	SpendCapMicros        int64
	Currency              string
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

func (clientRow) TableName() string { return "clients" }

// Open creates the clients store under dataDir (files/ subdir included).
func Open(dataDir string) (*Store, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("clients: data directory is required")
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "files"), 0o755); err != nil {
		return nil, fmt.Errorf("clients: create files directory: %w", err)
	}
	path := filepath.Join(dataDir, DBFileName)
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, fmt.Errorf("clients: open database: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("clients: database handle: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("clients: ping database: %w", err)
	}
	if err := db.Exec("PRAGMA journal_mode(WAL)").Error; err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("clients: enable WAL: %w", err)
	}
	if err := db.Exec("PRAGMA busy_timeout(5000)").Error; err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("clients: busy timeout: %w", err)
	}
	if err := db.AutoMigrate(&clientRow{}, &tokenRow{}, &intakeRow{}, &fileRow{}); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("clients: migrate: %w", err)
	}
	return &Store{db: db, dataDir: dataDir}, nil
}

// Close releases the database.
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

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,63}$`)

// CreateClient clones a blueprint into a new client in `intake` status.
// The slug is unique and immutable (no update API exists).
func (s *Store) CreateClient(ctx context.Context, slug, name, blueprintName string, spendCapMicros int64, currency string) (Client, error) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if !slugPattern.MatchString(slug) {
		return Client{}, fmt.Errorf("clients: invalid slug %q (want [a-z0-9-], 2-64 chars)", slug)
	}
	var blueprint *Blueprint
	for _, bp := range StarterBlueprints() {
		candidate := bp
		if candidate.Name == blueprintName {
			blueprint = &candidate
			break
		}
	}
	if blueprint == nil {
		return Client{}, fmt.Errorf("%w: %s", ErrUnknownBlueprint, blueprintName)
	}
	if currency == "" {
		currency = "USD"
	}
	snapshot, err := json.Marshal(blueprint)
	if err != nil {
		return Client{}, err
	}
	now := time.Now()
	row := clientRow{
		ID: newID("client-"), Slug: slug, Name: name,
		Status: StatusIntake, BlueprintName: blueprint.Name, BlueprintVersion: blueprint.Version,
		BlueprintSnapshotJSON: string(snapshot),
		SpendCapMicros:        spendCapMicros, Currency: currency,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return Client{}, ErrSlugTaken
		}
		return Client{}, fmt.Errorf("clients: create client: %w", err)
	}
	return toClient(row), nil
}

// GetClient returns a client by ID (owner-level read).
func (s *Store) GetClient(ctx context.Context, id string) (Client, error) {
	var row clientRow
	if err := s.db.WithContext(ctx).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Client{}, ErrNotFound
		}
		return Client{}, fmt.Errorf("clients: get client: %w", err)
	}
	return toClient(row), nil
}

// GetClientBySlug returns a client by slug.
func (s *Store) GetClientBySlug(ctx context.Context, slug string) (Client, error) {
	var row clientRow
	if err := s.db.WithContext(ctx).Where("slug = ?", strings.ToLower(slug)).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Client{}, ErrNotFound
		}
		return Client{}, fmt.Errorf("clients: get client by slug: %w", err)
	}
	return toClient(row), nil
}

// ListClients returns all clients (owner-level).
func (s *Store) ListClients(ctx context.Context) ([]Client, error) {
	var rows []clientRow
	if err := s.db.WithContext(ctx).Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("clients: list clients: %w", err)
	}
	out := make([]Client, 0, len(rows))
	for _, row := range rows {
		out = append(out, toClient(row))
	}
	return out, nil
}

var validTransitions = map[string][]string{
	StatusIntake:     {StatusBuilding, StatusOffboarded},
	StatusBuilding:   {StatusLive, StatusOffboarded},
	StatusLive:       {StatusPaused, StatusOffboarded},
	StatusPaused:     {StatusLive, StatusOffboarded},
	StatusOffboarded: {},
}

// Transition moves a client through its lifecycle, enforcing the graph.
func (s *Store) Transition(ctx context.Context, id, to string) (Client, error) {
	current, err := s.GetClient(ctx, id)
	if err != nil {
		return Client{}, err
	}
	allowed := false
	for _, next := range validTransitions[current.Status] {
		if next == to {
			allowed = true
		}
	}
	if !allowed {
		return Client{}, fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, current.Status, to)
	}
	res := s.db.WithContext(ctx).Model(&clientRow{}).
		Where("id = ? AND status = ?", id, current.Status).
		Updates(map[string]any{"status": to, "updated_at": time.Now()})
	if res.Error != nil {
		return Client{}, fmt.Errorf("clients: transition: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return Client{}, ErrInvalidTransition
	}
	return s.GetClient(ctx, id)
}

// IsLive reports whether a client may execute tools.
func (s *Store) IsLive(ctx context.Context, id string) (bool, error) {
	client, err := s.GetClient(ctx, id)
	if err != nil {
		return false, err
	}
	return client.Status == StatusLive, nil
}

func newID(prefix string) string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return prefix + hex.EncodeToString(b[:])
}

func toClient(row clientRow) Client {
	return Client{
		ID: row.ID, Slug: row.Slug, Name: row.Name, Status: row.Status,
		BlueprintName: row.BlueprintName, BlueprintVersion: row.BlueprintVersion,
		BlueprintSnapshotJSON: row.BlueprintSnapshotJSON,
		SpendCapMicros:        row.SpendCapMicros, Currency: row.Currency,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}
