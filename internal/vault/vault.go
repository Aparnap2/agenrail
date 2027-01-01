// Package vault is Agenrail's envelope-encryption secret store (SEC-01..09).
//
// Each secret value is encrypted with a unique random 32-byte DEK
// (AES-256-GCM); each DEK is wrapped with the master KEK (AES-256-GCM).
// Ciphertext and wrapped DEKs are bound by versioned AAD to
// (client, slot, purpose, version), so ciphertext cannot be moved between
// clients, slots, purposes, or versions. A KEK canary lets startup detect
// a wrong/missing master key instead of silently replacing it.
package vault

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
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

// DBFileName is the vault database file inside the data directory.
const DBFileName = "vault.db"

const (
	keyVersionCurrent = 1
	aadVersionCurrent = 1
	canaryPlaintext   = "agenrail-vault-canary-v1"
	canaryAAD         = "agenrail/canary/v1"
)

var (
	ErrNotFound   = errors.New("vault: secret not found")
	ErrRevoked    = errors.New("vault: secret revoked")
	ErrExpired    = errors.New("vault: secret expired")
	ErrTampered   = errors.New("vault: secret authentication failed (tampered or wrong binding)")
	ErrClientGone = errors.New("vault: client secrets deleted")
)

// Ref identifies a secret by client, slot, and purpose.
type Ref struct {
	ClientID string
	Slot     string
	Purpose  string
}

// RecordView is the safe listing surface: metadata only, never plaintext.
type RecordView struct {
	ID         string
	ClientID   string
	Slot       string
	Purpose    string
	Version    int
	Status     string // active | revoked | superseded
	KeyVersion int
	AADVersion int
	ExpiresAt  *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Status values.
const (
	StatusActive     = "active"
	StatusRevoked    = "revoked"
	StatusSuperseded = "superseded"
)

// Store is the vault service.
type Store struct {
	db     *gorm.DB
	kek    []byte
	source KeySource
	path   string
}

type secretRow struct {
	ID         string `gorm:"primaryKey"`
	ClientID   string `gorm:"not null;index:idx_secret_ref,priority:1"`
	Slot       string `gorm:"not null;index:idx_secret_ref,priority:2"`
	Purpose    string `gorm:"not null;index:idx_secret_ref,priority:3"`
	Version    int    `gorm:"not null;index:idx_secret_ref,priority:4"`
	Status     string `gorm:"not null"`
	Ciphertext []byte
	Nonce      []byte
	WrappedDEK []byte
	WrapNonce  []byte
	KeyVersion int
	AADVersion int
	ExpiresAt  *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (secretRow) TableName() string { return "vault_secrets" }

type canaryRow struct {
	ID         string `gorm:"primaryKey"`
	Ciphertext []byte
	Nonce      []byte
}

func (canaryRow) TableName() string { return "vault_canary" }

// Open loads (or safely creates) the master key and opens the vault DB in
// dataDir. If encrypted data exists but no usable key is available, Open
// fails with ErrKeyMismatch rather than generating a replacement key.
func Open(dataDir, envMasterKey string) (*Store, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("vault: data directory is required")
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("vault: create data directory: %w", err)
	}
	keyPath := filepath.Join(dataDir, MasterKeyFileName)
	dbPath := filepath.Join(dataDir, DBFileName)

	var (
		kek    []byte
		source KeySource
		err    error
	)
	peekExisting := func() bool {
		if _, statErr := os.Stat(dbPath); statErr != nil {
			return false
		}
		peekDB, openErr := gorm.Open(sqlite.Open(dbPath), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		if openErr != nil {
			return true // treat unreadable as existing: fail closed below
		}
		defer func() {
			if sqlDB, derr := peekDB.DB(); derr == nil {
				_ = sqlDB.Close()
			}
		}()
		var count int64
		_ = peekDB.Model(&canaryRow{}).Count(&count).Error
		return count > 0
	}

	switch {
	case strings.TrimSpace(envMasterKey) != "":
		kek, err = ParseMasterKey(envMasterKey)
		if err != nil {
			return nil, err
		}
		source = KeySourceEnv
	default:
		if _, statErr := os.Stat(keyPath); statErr == nil {
			kek, err = readKeyFile(keyPath)
			if err != nil {
				return nil, err
			}
			source = KeySourceFile
		} else if peekExisting() {
			return nil, fmt.Errorf("%w: .master.key missing but vault data exists; restore the key file or set AGENRAIL_MASTER_KEY", ErrKeyMismatch)
		} else {
			kek, source, err = generateKeyFile(keyPath)
			if err != nil {
				return nil, err
			}
		}
	}

	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, fmt.Errorf("vault: open database: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("vault: database handle: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("vault: ping database: %w", err)
	}
	if err := db.Exec("PRAGMA journal_mode(WAL)").Error; err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("vault: enable WAL: %w", err)
	}
	if err := db.AutoMigrate(&secretRow{}, &canaryRow{}); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("vault: migrate: %w", err)
	}

	store := &Store{db: db, kek: kek, source: source, path: dbPath}
	if err := store.initCanary(context.Background()); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return store, nil
}

// KeySource reports where the KEK came from (env/file/generated).
func (s *Store) KeySource() KeySource { return s.source }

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

func (s *Store) gcm(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (s *Store) initCanary(ctx context.Context) error {
	var existing canaryRow
	err := s.db.WithContext(ctx).Where("id = ?", "canary").First(&existing).Error
	if err == nil {
		gcm, gerr := s.gcm(s.kek)
		if gerr != nil {
			return gerr
		}
		plain, derr := gcm.Open(nil, existing.Nonce, existing.Ciphertext, []byte(canaryAAD))
		if derr != nil {
			return fmt.Errorf("%w: canary decrypt failed; restore the correct master key", ErrKeyMismatch)
		}
		if string(plain) != canaryPlaintext {
			return fmt.Errorf("%w: canary mismatch", ErrKeyMismatch)
		}
		return nil
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("vault: read canary: %w", err)
	}
	gcm, err := s.gcm(s.kek)
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	row := canaryRow{ID: "canary", Ciphertext: gcm.Seal(nil, nonce, []byte(canaryPlaintext), []byte(canaryAAD)), Nonce: nonce}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return fmt.Errorf("vault: create canary: %w", err)
	}
	return nil
}

func valueAAD(ref Ref, version int) []byte {
	return []byte(fmt.Sprintf("agenrail/v1\x00%s\x00%s\x00%s\x00%d", ref.ClientID, ref.Slot, ref.Purpose, version))
}

func wrapAAD(ref Ref, version int) []byte {
	return []byte(fmt.Sprintf("agenrail-wrap/v1\x00%s\x00%s\x00%s\x00%d", ref.ClientID, ref.Slot, ref.Purpose, version))
}

// Put encrypts plaintext under a fresh DEK as a new version of the secret.
// Previous versions become superseded (still decryptable by version).
func (s *Store) Put(ctx context.Context, ref Ref, plaintext []byte, expiresAt *time.Time) (RecordView, error) {
	if err := validateRef(ref); err != nil {
		return RecordView{}, err
	}
	if len(plaintext) == 0 {
		return RecordView{}, errors.New("vault: plaintext must not be empty")
	}
	dek := make([]byte, 32)
	if _, err := rand.Read(dek); err != nil {
		return RecordView{}, err
	}
	defer clear(dek)

	var version int
	view := RecordView{}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var maxVersion *int
		var count int64
		if err := tx.Model(&secretRow{}).
			Where("client_id = ? AND slot = ? AND purpose = ?", ref.ClientID, ref.Slot, ref.Purpose).
			Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			var top secretRow
			if err := tx.Where("client_id = ? AND slot = ? AND purpose = ?", ref.ClientID, ref.Slot, ref.Purpose).
				Order("version DESC").First(&top).Error; err != nil {
				return err
			}
			v := top.Version
			maxVersion = &v
			if err := tx.Model(&secretRow{}).
				Where("client_id = ? AND slot = ? AND purpose = ? AND status = ?", ref.ClientID, ref.Slot, ref.Purpose, StatusActive).
				Update("status", StatusSuperseded).Error; err != nil {
				return err
			}
		}
		version = 1
		if maxVersion != nil {
			version = *maxVersion + 1
		}

		dekGCM, err := s.gcm(dek)
		if err != nil {
			return err
		}
		valueNonce := make([]byte, dekGCM.NonceSize())
		if _, err := rand.Read(valueNonce); err != nil {
			return err
		}
		ciphertext := dekGCM.Seal(nil, valueNonce, plaintext, valueAAD(ref, version))

		kekGCM, err := s.gcm(s.kek)
		if err != nil {
			return err
		}
		wrapNonce := make([]byte, kekGCM.NonceSize())
		if _, err := rand.Read(wrapNonce); err != nil {
			return err
		}
		wrapped := kekGCM.Seal(nil, wrapNonce, dek, wrapAAD(ref, version))

		now := time.Now()
		row := secretRow{
			ID:       fmt.Sprintf("sec-%s-v%d", ref.Slot, version) + "-" + randomSuffix(),
			ClientID: ref.ClientID, Slot: ref.Slot, Purpose: ref.Purpose,
			Version: version, Status: StatusActive,
			Ciphertext: ciphertext, Nonce: valueNonce,
			WrappedDEK: wrapped, WrapNonce: wrapNonce,
			KeyVersion: keyVersionCurrent, AADVersion: aadVersionCurrent,
			ExpiresAt: expiresAt, CreatedAt: now, UpdatedAt: now,
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		view = toView(row)
		return nil
	})
	if err != nil {
		return RecordView{}, fmt.Errorf("vault: store secret: %w", err)
	}
	return view, nil
}

func randomSuffix() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	const hexchars = "0123456789abcdef"
	out := make([]byte, 12)
	for i, c := range b {
		out[2*i] = hexchars[c>>4]
		out[2*i+1] = hexchars[c&0x0f]
	}
	return string(out)
}

// Get decrypts the latest active, unexpired version of a secret.
func (s *Store) Get(ctx context.Context, ref Ref) ([]byte, RecordView, error) {
	row, err := s.latestRow(ctx, ref)
	if err != nil {
		return nil, RecordView{}, err
	}
	return s.decryptRow(row)
}

// GetVersion decrypts a specific version (revoked/expired still refused).
func (s *Store) GetVersion(ctx context.Context, ref Ref, version int) ([]byte, RecordView, error) {
	if err := validateRef(ref); err != nil {
		return nil, RecordView{}, err
	}
	var row secretRow
	err := s.db.WithContext(ctx).
		Where("client_id = ? AND slot = ? AND purpose = ? AND version = ?", ref.ClientID, ref.Slot, ref.Purpose, version).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, RecordView{}, ErrNotFound
	}
	if err != nil {
		return nil, RecordView{}, fmt.Errorf("vault: load secret version: %w", err)
	}
	return s.decryptRow(row)
}

func (s *Store) latestRow(ctx context.Context, ref Ref) (secretRow, error) {
	if err := validateRef(ref); err != nil {
		return secretRow{}, err
	}
	var row secretRow
	err := s.db.WithContext(ctx).
		Where("client_id = ? AND slot = ? AND purpose = ? AND status = ?", ref.ClientID, ref.Slot, ref.Purpose, StatusActive).
		Order("version DESC").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// Distinguish revoked/expired latest from plain absence for clearer errors.
		var anyRow secretRow
		anyErr := s.db.WithContext(ctx).
			Where("client_id = ? AND slot = ? AND purpose = ?", ref.ClientID, ref.Slot, ref.Purpose).
			Order("version DESC").First(&anyRow).Error
		if anyErr == nil && anyRow.Status == StatusRevoked {
			return secretRow{}, ErrRevoked
		}
		return secretRow{}, ErrNotFound
	}
	if err != nil {
		return secretRow{}, fmt.Errorf("vault: load secret: %w", err)
	}
	return row, nil
}

func (s *Store) decryptRow(row secretRow) ([]byte, RecordView, error) {
	view := toView(row)
	if row.Status == StatusRevoked {
		return nil, view, ErrRevoked
	}
	if row.ExpiresAt != nil && time.Now().After(*row.ExpiresAt) {
		return nil, view, ErrExpired
	}
	ref := Ref{ClientID: row.ClientID, Slot: row.Slot, Purpose: row.Purpose}
	kekGCM, err := s.gcm(s.kek)
	if err != nil {
		return nil, view, err
	}
	dek, err := kekGCM.Open(nil, row.WrapNonce, row.WrappedDEK, wrapAAD(ref, row.Version))
	if err != nil {
		return nil, view, ErrTampered
	}
	defer clear(dek)
	dekGCM, err := s.gcm(dek)
	if err != nil {
		return nil, view, err
	}
	plain, err := dekGCM.Open(nil, row.Nonce, row.Ciphertext, valueAAD(ref, row.Version))
	if err != nil {
		return nil, view, ErrTampered
	}
	return plain, view, nil
}

// Rotate stores a new version of the secret (new DEK), superseding the old.
func (s *Store) Rotate(ctx context.Context, ref Ref, newPlaintext []byte, expiresAt *time.Time) (RecordView, error) {
	return s.Put(ctx, ref, newPlaintext, expiresAt)
}

// Revoke marks the latest version (or, when version > 0, that version)
// revoked. Revoked secrets can never be decrypted again.
func (s *Store) Revoke(ctx context.Context, ref Ref, version int) error {
	if err := validateRef(ref); err != nil {
		return err
	}
	query := s.db.WithContext(ctx).Model(&secretRow{}).
		Where("client_id = ? AND slot = ? AND purpose = ?", ref.ClientID, ref.Slot, ref.Purpose)
	if version > 0 {
		query = query.Where("version = ?", version)
	} else {
		query = query.Where("status = ?", StatusActive)
	}
	res := query.Updates(map[string]any{"status": StatusRevoked, "updated_at": time.Now()})
	if res.Error != nil {
		return fmt.Errorf("vault: revoke secret: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// TestSecret verifies decryptability without returning the plaintext.
func (s *Store) TestSecret(ctx context.Context, ref Ref) bool {
	plain, _, err := s.Get(ctx, ref)
	if err != nil {
		return false
	}
	clear(plain)
	return true
}

// List returns metadata views for one client's secrets (never plaintext).
func (s *Store) List(ctx context.Context, clientID string) ([]RecordView, error) {
	if clientID == "" {
		return nil, errors.New("vault: client id is required")
	}
	var rows []secretRow
	if err := s.db.WithContext(ctx).
		Where("client_id = ?", clientID).
		Order("slot ASC, purpose ASC, version DESC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("vault: list secrets: %w", err)
	}
	views := make([]RecordView, 0, len(rows))
	for _, row := range rows {
		views = append(views, toView(row))
	}
	return views, nil
}

// DeleteClient removes every secret row for a client (purge path).
func (s *Store) DeleteClient(ctx context.Context, clientID string) error {
	if clientID == "" {
		return errors.New("vault: client id is required")
	}
	res := s.db.WithContext(ctx).Where("client_id = ?", clientID).Delete(&secretRow{})
	if res.Error != nil {
		return fmt.Errorf("vault: delete client secrets: %w", res.Error)
	}
	return nil
}

func validateRef(ref Ref) error {
	if ref.ClientID == "" || ref.Slot == "" || ref.Purpose == "" {
		return errors.New("vault: client_id, slot and purpose are required")
	}
	return nil
}

func toView(row secretRow) RecordView {
	return RecordView{
		ID: row.ID, ClientID: row.ClientID, Slot: row.Slot, Purpose: row.Purpose,
		Version: row.Version, Status: row.Status,
		KeyVersion: row.KeyVersion, AADVersion: row.AADVersion,
		ExpiresAt: row.ExpiresAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}
