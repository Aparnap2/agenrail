package clients

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"
)

// IntakeLinkView is the safe intake-link listing surface.
type IntakeLinkView struct {
	ID        string
	ClientID  string
	Scopes    []string
	ExpiresAt time.Time
	Revoked   bool
	UsedCount int
	MaxUses   int
	CreatedAt time.Time
}

type intakeRow struct {
	ID         string `gorm:"primaryKey"`
	ClientID   string `gorm:"not null;index"`
	TokenHash  string `gorm:"not null;uniqueIndex"`
	Prefix     string
	ScopesJSON string
	ExpiresAt  time.Time
	RevokedAt  *time.Time
	UsedCount  int
	MaxUses    int
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (intakeRow) TableName() string { return "intake_links" }

// CreateIntakeLink mints a scoped, expiring, hash-only intake link bound
// to exactly one client. The plaintext is returned once.
func (s *Store) CreateIntakeLink(ctx context.Context, clientID string, scopes []string, ttl time.Duration, maxUses int) (string, IntakeLinkView, error) {
	if _, err := s.GetClient(ctx, clientID); err != nil {
		return "", IntakeLinkView{}, err
	}
	if ttl <= 0 {
		return "", IntakeLinkView{}, errors.New("clients: intake ttl must be positive")
	}
	if maxUses <= 0 {
		maxUses = 1
	}
	plain, err := newOpaqueToken("inl_")
	if err != nil {
		return "", IntakeLinkView{}, fmt.Errorf("clients: generate intake token: %w", err)
	}
	scopesJSON, _ := json.Marshal(scopes)
	now := time.Now()
	row := intakeRow{
		ID: newID("intake-"), ClientID: clientID, TokenHash: hashToken(plain),
		Prefix: plain[:12], ScopesJSON: string(scopesJSON),
		ExpiresAt: now.Add(ttl), UsedCount: 0, MaxUses: maxUses,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return "", IntakeLinkView{}, fmt.Errorf("clients: store intake link: %w", err)
	}
	return plain, toIntakeView(row), nil
}

// VerifyIntake resolves an intake link to its bound client and scopes.
// The link can never resolve to any other client.
func (s *Store) VerifyIntake(ctx context.Context, plain string) (clientID string, scopes []string, err error) {
	row, err := s.lookupIntake(ctx, plain)
	if err != nil {
		return "", nil, err
	}
	_ = json.Unmarshal([]byte(row.ScopesJSON), &scopes)
	return row.ClientID, scopes, nil
}

// ConsumeIntake verifies and counts one use against the link budget.
func (s *Store) ConsumeIntake(ctx context.Context, plain string) (clientID string, scopes []string, err error) {
	row, err := s.lookupIntake(ctx, plain)
	if err != nil {
		return "", nil, err
	}
	res := s.db.WithContext(ctx).Model(&intakeRow{}).
		Where("id = ? AND used_count < max_uses", row.ID).
		Updates(map[string]any{"used_count": row.UsedCount + 1, "updated_at": time.Now()})
	if res.Error != nil {
		return "", nil, fmt.Errorf("clients: consume intake: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return "", nil, ErrIntakeExhausted
	}
	_ = json.Unmarshal([]byte(row.ScopesJSON), &scopes)
	return row.ClientID, scopes, nil
}

// RevokeIntake revokes a link by ID.
func (s *Store) RevokeIntake(ctx context.Context, id string) error {
	now := time.Now()
	res := s.db.WithContext(ctx).Model(&intakeRow{}).
		Where("id = ? AND revoked_at IS NULL", id).
		Updates(map[string]any{"revoked_at": &now, "updated_at": now})
	if res.Error != nil {
		return fmt.Errorf("clients: revoke intake: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// ListIntakeLinks returns link metadata for a client.
func (s *Store) ListIntakeLinks(ctx context.Context, clientID string) ([]IntakeLinkView, error) {
	var rows []intakeRow
	if err := s.db.WithContext(ctx).Where("client_id = ?", clientID).Order("created_at ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("clients: list intake links: %w", err)
	}
	views := make([]IntakeLinkView, 0, len(rows))
	for _, row := range rows {
		views = append(views, toIntakeView(row))
	}
	return views, nil
}

func (s *Store) lookupIntake(ctx context.Context, plain string) (intakeRow, error) {
	if !strings.HasPrefix(plain, "inl_") || len(plain) != 68 {
		return intakeRow{}, ErrNotFound
	}
	var row intakeRow
	err := s.db.WithContext(ctx).Where("token_hash = ?", hashToken(plain)).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return intakeRow{}, ErrNotFound
	}
	if err != nil {
		return intakeRow{}, fmt.Errorf("clients: lookup intake: %w", err)
	}
	if row.RevokedAt != nil {
		return intakeRow{}, ErrIntakeRevoked
	}
	if !time.Now().Before(row.ExpiresAt) {
		return intakeRow{}, ErrIntakeExpired
	}
	if row.UsedCount >= row.MaxUses {
		return intakeRow{}, ErrIntakeExhausted
	}
	return row, nil
}

func toIntakeView(row intakeRow) IntakeLinkView {
	var scopes []string
	_ = json.Unmarshal([]byte(row.ScopesJSON), &scopes)
	return IntakeLinkView{
		ID: row.ID, ClientID: row.ClientID, Scopes: scopes,
		ExpiresAt: row.ExpiresAt, Revoked: row.RevokedAt != nil,
		UsedCount: row.UsedCount, MaxUses: row.MaxUses, CreatedAt: row.CreatedAt,
	}
}

// --- files ---------------------------------------------------------------

// MaxFileBytes bounds intake/document uploads.
const MaxFileBytes = 10 << 20

// FileView is tenant-owned file metadata.
type FileView struct {
	ID         string
	ClientID   string
	Name       string
	SizeBytes  int64
	SHA256Hex  string
	StorageKey string
	MIME       string
	Kind       string
	CreatedAt  time.Time
}

type fileRow struct {
	ID         string `gorm:"primaryKey"`
	ClientID   string `gorm:"not null;index"`
	Name       string
	SizeBytes  int64
	SHA256Hex  string
	StorageKey string `gorm:"not null;uniqueIndex"`
	MIME       string
	Kind       string
	CreatedAt  time.Time
}

func (fileRow) TableName() string { return "client_files" }

// SanitizeFileName reduces a client-supplied name to a safe base name.
func SanitizeFileName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return "unnamed"
	}
	if len(name) > 128 {
		name = name[:128]
	}
	return name
}

// DetectMIME sniffs content for the supported intake kinds.
func DetectMIME(content []byte) string {
	if len(content) >= 4 && string(content[:4]) == "%PDF" {
		return "application/pdf"
	}
	sniffed := http.DetectContentType(content)
	switch {
	case sniffed == "text/plain; charset=utf-8":
		return "text/plain"
	case strings.HasPrefix(sniffed, "text/plain"):
		return "text/plain"
	case sniffed == "application/json":
		return "application/json"
	default:
		return sniffed
	}
}

func supportedMIME(mime string) bool {
	switch mime {
	case "text/plain", "application/pdf", "application/json":
		return true
	}
	return false
}

// WriteFile stores content under an opaque server-generated key and
// registers metadata for exactly the bound client.
func (s *Store) WriteFile(ctx context.Context, clientID, name, kind string, content []byte) (FileView, error) {
	if _, err := s.GetClient(ctx, clientID); err != nil {
		return FileView{}, err
	}
	if len(content) == 0 {
		return FileView{}, errors.New("clients: file content is empty")
	}
	if int64(len(content)) > MaxFileBytes {
		return FileView{}, ErrFileTooLarge
	}
	mime := DetectMIME(content)
	if !supportedMIME(mime) {
		return FileView{}, fmt.Errorf("%w: %s", ErrUnsupportedFile, mime)
	}
	sum := sha256.Sum256(content)
	shaHex := hex.EncodeToString(sum[:])
	storageKey := clientID + "/" + shaHex
	absPath, err := s.fileAbsPath(storageKey)
	if err != nil {
		return FileView{}, err
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return FileView{}, fmt.Errorf("clients: create file directory: %w", err)
	}
	tmpPath := absPath + ".tmp"
	if err := os.WriteFile(tmpPath, content, 0o644); err != nil {
		return FileView{}, fmt.Errorf("clients: write file: %w", err)
	}
	if err := os.Rename(tmpPath, absPath); err != nil {
		_ = os.Remove(tmpPath)
		return FileView{}, fmt.Errorf("clients: install file: %w", err)
	}
	if kind == "" {
		kind = "document"
	}
	row := fileRow{
		ID: newID("file-"), ClientID: clientID,
		Name: SanitizeFileName(name), SizeBytes: int64(len(content)),
		SHA256Hex: shaHex, StorageKey: storageKey, MIME: mime, Kind: kind,
		CreatedAt: time.Now(),
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return FileView{}, fmt.Errorf("clients: register file: %w", err)
	}
	return toFileView(row), nil
}

// GetFile returns metadata only to the owning client.
func (s *Store) GetFile(ctx context.Context, clientID, fileID string) (FileView, error) {
	var row fileRow
	err := s.db.WithContext(ctx).Where("id = ? AND client_id = ?", fileID, clientID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return FileView{}, ErrNotFound
	}
	if err != nil {
		return FileView{}, fmt.Errorf("clients: get file: %w", err)
	}
	return toFileView(row), nil
}

// ReadFile returns content only to the owning client.
func (s *Store) ReadFile(ctx context.Context, clientID, fileID string) ([]byte, FileView, error) {
	view, err := s.GetFile(ctx, clientID, fileID)
	if err != nil {
		return nil, FileView{}, err
	}
	absPath, err := s.fileAbsPath(view.StorageKey)
	if err != nil {
		return nil, FileView{}, err
	}
	content, err := os.ReadFile(absPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, FileView{}, ErrNotFound
		}
		return nil, FileView{}, fmt.Errorf("clients: read file: %w", err)
	}
	sum := sha256.Sum256(content)
	if hex.EncodeToString(sum[:]) != view.SHA256Hex {
		return nil, FileView{}, fmt.Errorf("clients: file %s failed integrity check", fileID)
	}
	return content, view, nil
}

// ListFiles returns metadata for one client.
func (s *Store) ListFiles(ctx context.Context, clientID string) ([]FileView, error) {
	var rows []fileRow
	if err := s.db.WithContext(ctx).Where("client_id = ?", clientID).Order("created_at ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("clients: list files: %w", err)
	}
	views := make([]FileView, 0, len(rows))
	for _, row := range rows {
		views = append(views, toFileView(row))
	}
	return views, nil
}

// DeleteFile removes metadata and blob for the owning client only.
func (s *Store) DeleteFile(ctx context.Context, clientID, fileID string) error {
	view, err := s.GetFile(ctx, clientID, fileID)
	if err != nil {
		return err
	}
	res := s.db.WithContext(ctx).Where("id = ? AND client_id = ?", fileID, clientID).Delete(&fileRow{})
	if res.Error != nil {
		return fmt.Errorf("clients: delete file: %w", res.Error)
	}
	if absPath, pathErr := s.fileAbsPath(view.StorageKey); pathErr == nil {
		_ = os.Remove(absPath)
	}
	return nil
}

func (s *Store) fileAbsPath(storageKey string) (string, error) {
	base := filepath.Join(s.dataDir, "files")
	absBase, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	target := filepath.Join(absBase, filepath.FromSlash(storageKey))
	rel, err := filepath.Rel(absBase, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("clients: unsafe storage key %q", storageKey)
	}
	return target, nil
}

func toFileView(row fileRow) FileView {
	return FileView{
		ID: row.ID, ClientID: row.ClientID, Name: row.Name,
		SizeBytes: row.SizeBytes, SHA256Hex: row.SHA256Hex,
		StorageKey: row.StorageKey, MIME: row.MIME, Kind: row.Kind,
		CreatedAt: row.CreatedAt,
	}
}

// PurgeClientData deletes tokens, intake links, file metadata+blobs, and
// the client row (used by export/purge in Gate 5).
func (s *Store) PurgeClientData(ctx context.Context, clientID string) error {
	files, err := s.ListFiles(ctx, clientID)
	if err != nil {
		return err
	}
	for _, file := range files {
		_ = s.DeleteFile(ctx, clientID, file.ID)
	}
	if err := s.db.WithContext(ctx).Where("client_id = ?", clientID).Delete(&tokenRow{}).Error; err != nil {
		return fmt.Errorf("clients: purge tokens: %w", err)
	}
	if err := s.db.WithContext(ctx).Where("client_id = ?", clientID).Delete(&intakeRow{}).Error; err != nil {
		return fmt.Errorf("clients: purge intake links: %w", err)
	}
	res := s.db.WithContext(ctx).Where("id = ?", clientID).Delete(&clientRow{})
	if res.Error != nil {
		return fmt.Errorf("clients: purge client: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
