package security

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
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

// Store is the Gate 2 fixture repository: tenant-scoped records and file
// metadata on SQLite. Every method requires a trusted Context and scopes
// every query by tenant_id — isolation lives at the repository/query level,
// not only in HTTP handlers. Payload TenantID fields are claims: mismatches
// against the trusted context are rejected (collection-hook equivalent).
type Store struct {
	db *gorm.DB
}

// Record is one tenant-owned fixture record.
type Record struct {
	ID        string
	TenantID  string
	OwnerID   string
	Kind      string
	Name      string
	Body      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// FileMeta is tenant-owned file metadata (bytes live outside this fixture).
type FileMeta struct {
	ID         string
	TenantID   string
	OwnerID    string
	Name       string
	SizeBytes  int64
	SHA256Hex  string
	StorageKey string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Owner is the single deployment owner bootstrapped at first run.
type Owner struct {
	ID        string
	Email     string
	CreatedAt time.Time
}

type recordRow struct {
	ID        string `gorm:"primaryKey"`
	TenantID  string `gorm:"not null;index"`
	OwnerID   string
	Kind      string
	Name      string
	Body      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (recordRow) TableName() string { return "tenant_records_fixture" }

type fileRow struct {
	ID         string `gorm:"primaryKey"`
	TenantID   string `gorm:"not null;index"`
	OwnerID    string
	Name       string
	SizeBytes  int64
	SHA256Hex  string
	StorageKey string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (fileRow) TableName() string { return "tenant_files_fixture" }

type ownerRow struct {
	ID        string `gorm:"primaryKey"`
	Email     string `gorm:"not null;uniqueIndex"`
	CreatedAt time.Time
}

func (ownerRow) TableName() string { return "owner_bootstrap_fixture" }

// Open creates the fixture database at path (WAL, single connection).
func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("security: database path is required")
	}
	dir := filepath.Dir(path)
	if dir != "." && dir != "" {
		if _, err := os.Stat(dir); err != nil {
			return nil, fmt.Errorf("security: database directory: %w", err)
		}
	}
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, fmt.Errorf("security: open database: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("security: database handle: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("security: ping database: %w", err)
	}
	if err := db.Exec("PRAGMA journal_mode(WAL)").Error; err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("security: enable WAL: %w", err)
	}
	if err := db.Exec("PRAGMA busy_timeout(5000)").Error; err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("security: busy timeout: %w", err)
	}
	if err := db.AutoMigrate(&recordRow{}, &fileRow{}, &ownerRow{}); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("security: migrate: %w", err)
	}
	return &Store{db: db}, nil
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

func newFixtureID(prefix string) string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return prefix + hex.EncodeToString(b[:])
}

// --- records ------------------------------------------------------------

// CreateRecord stores a record under the trusted tenant. A payload claiming
// another tenant is rejected.
func (s *Store) CreateRecord(ctx context.Context, tc Context, rec Record) (Record, error) {
	if err := tc.ValidateClaimedTenant(rec.TenantID); err != nil {
		return Record{}, err
	}
	if rec.ID == "" {
		rec.ID = newFixtureID("rec-")
	}
	now := time.Now()
	row := recordRow{
		ID: rec.ID, TenantID: tc.TenantID, OwnerID: tc.UserID,
		Kind: rec.Kind, Name: rec.Name, Body: rec.Body,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return Record{}, fmt.Errorf("security: create record: %w", err)
	}
	rec.TenantID = tc.TenantID
	rec.OwnerID = tc.UserID
	rec.CreatedAt, rec.UpdatedAt = now, now
	return rec, nil
}

// GetRecord returns a record only to its owning tenant.
func (s *Store) GetRecord(ctx context.Context, tc Context, id string) (Record, error) {
	if err := tc.RequireTenant(); err != nil {
		return Record{}, err
	}
	var row recordRow
	err := s.db.WithContext(ctx).Where("id = ? AND tenant_id = ?", id, tc.TenantID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, fmt.Errorf("security: get record: %w", err)
	}
	return Record{ID: row.ID, TenantID: row.TenantID, OwnerID: row.OwnerID, Kind: row.Kind, Name: row.Name, Body: row.Body, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}, nil
}

// ListRecords returns only the caller's tenant records.
func (s *Store) ListRecords(ctx context.Context, tc Context) ([]Record, error) {
	if err := tc.RequireTenant(); err != nil {
		return nil, err
	}
	var rows []recordRow
	if err := s.db.WithContext(ctx).Where("tenant_id = ?", tc.TenantID).Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("security: list records: %w", err)
	}
	out := make([]Record, 0, len(rows))
	for _, row := range rows {
		out = append(out, Record{ID: row.ID, TenantID: row.TenantID, OwnerID: row.OwnerID, Kind: row.Kind, Name: row.Name, Body: row.Body, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt})
	}
	return out, nil
}

// UpdateRecord updates only a same-tenant record. Cross-tenant IDs are
// indistinguishable from missing records.
func (s *Store) UpdateRecord(ctx context.Context, tc Context, id, body string) (Record, error) {
	if err := tc.RequireTenant(); err != nil {
		return Record{}, err
	}
	res := s.db.WithContext(ctx).Model(&recordRow{}).
		Where("id = ? AND tenant_id = ?", id, tc.TenantID).
		Updates(map[string]any{"body": body, "updated_at": time.Now()})
	if res.Error != nil {
		return Record{}, fmt.Errorf("security: update record: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return Record{}, ErrNotFound
	}
	return s.GetRecord(ctx, tc, id)
}

// DeleteRecord deletes only a same-tenant record.
func (s *Store) DeleteRecord(ctx context.Context, tc Context, id string) error {
	if err := tc.RequireTenant(); err != nil {
		return err
	}
	res := s.db.WithContext(ctx).Where("id = ? AND tenant_id = ?", id, tc.TenantID).Delete(&recordRow{})
	if res.Error != nil {
		return fmt.Errorf("security: delete record: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// --- file metadata --------------------------------------------------------

// CreateFile registers file metadata under the trusted tenant.
func (s *Store) CreateFile(ctx context.Context, tc Context, meta FileMeta) (FileMeta, error) {
	if err := tc.ValidateClaimedTenant(meta.TenantID); err != nil {
		return FileMeta{}, err
	}
	if meta.ID == "" {
		meta.ID = newFixtureID("file-")
	}
	if meta.StorageKey == "" {
		sum := sha256.Sum256([]byte(meta.ID))
		meta.StorageKey = tc.TenantID + "/" + hex.EncodeToString(sum[:8])
	}
	now := time.Now()
	row := fileRow{
		ID: meta.ID, TenantID: tc.TenantID, OwnerID: tc.UserID,
		Name: meta.Name, SizeBytes: meta.SizeBytes, SHA256Hex: meta.SHA256Hex,
		StorageKey: meta.StorageKey, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return FileMeta{}, fmt.Errorf("security: create file: %w", err)
	}
	meta.TenantID = tc.TenantID
	meta.OwnerID = tc.UserID
	meta.CreatedAt, meta.UpdatedAt = now, now
	return meta, nil
}

// GetFile returns file metadata only to its owning tenant.
func (s *Store) GetFile(ctx context.Context, tc Context, id string) (FileMeta, error) {
	if err := tc.RequireTenant(); err != nil {
		return FileMeta{}, err
	}
	var row fileRow
	err := s.db.WithContext(ctx).Where("id = ? AND tenant_id = ?", id, tc.TenantID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return FileMeta{}, ErrNotFound
	}
	if err != nil {
		return FileMeta{}, fmt.Errorf("security: get file: %w", err)
	}
	return FileMeta{ID: row.ID, TenantID: row.TenantID, OwnerID: row.OwnerID, Name: row.Name, SizeBytes: row.SizeBytes, SHA256Hex: row.SHA256Hex, StorageKey: row.StorageKey, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}, nil
}

// DeleteFile deletes only a same-tenant file's metadata.
func (s *Store) DeleteFile(ctx context.Context, tc Context, id string) error {
	if err := tc.RequireTenant(); err != nil {
		return err
	}
	res := s.db.WithContext(ctx).Where("id = ? AND tenant_id = ?", id, tc.TenantID).Delete(&fileRow{})
	if res.Error != nil {
		return fmt.Errorf("security: delete file: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// --- owner bootstrap ------------------------------------------------------

// BootstrapOwner creates the single deployment owner exactly once. The
// unique email + singleton check inside one transaction makes concurrent
// bootstrap race-safe: exactly one caller succeeds.
func (s *Store) BootstrapOwner(ctx context.Context, email string) (Owner, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || !strings.Contains(email, "@") {
		return Owner{}, errors.New("security: owner email is invalid")
	}
	owner := Owner{ID: newFixtureID("owner-"), Email: email, CreatedAt: time.Now()}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&ownerRow{}).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrOwnerExists
		}
		return tx.Create(&ownerRow{ID: owner.ID, Email: owner.Email, CreatedAt: owner.CreatedAt}).Error
	})
	if err != nil {
		if errors.Is(err, ErrOwnerExists) {
			return Owner{}, ErrOwnerExists
		}
		// Unique-constraint race from a concurrent winner reads the same way.
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return Owner{}, ErrOwnerExists
		}
		return Owner{}, fmt.Errorf("security: bootstrap owner: %w", err)
	}
	return owner, nil
}

// OwnerCount returns how many owners exist (0 or 1 by construction).
func (s *Store) OwnerCount(ctx context.Context) (int64, error) {
	var count int64
	if err := s.db.WithContext(ctx).Model(&ownerRow{}).Count(&count).Error; err != nil {
		return 0, fmt.Errorf("security: count owners: %w", err)
	}
	return count, nil
}
