package clients

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Aparnap2/agenrail/internal/execution"
	"gorm.io/gorm"
)

// TokenView is the safe token listing surface (prefix only, never the
// plaintext or full hash target beyond display prefix).
type TokenView struct {
	ID         string
	ClientID   string
	Label      string
	Prefix     string
	Scopes     []string
	ExpiresAt  time.Time
	Revoked    bool
	LastUsedAt *time.Time
	CreatedAt  time.Time
}

type tokenRow struct {
	ID         string `gorm:"primaryKey"`
	ClientID   string `gorm:"not null;index"`
	Label      string
	Prefix     string
	TokenHash  string `gorm:"not null;uniqueIndex"`
	ScopesJSON string
	ExpiresAt  time.Time
	RevokedAt  *time.Time
	LastUsedAt *time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (tokenRow) TableName() string { return "agent_tokens" }

func hashToken(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

func newOpaqueToken(prefix string) (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(raw[:]), nil
}

// IssueToken mints a new agent token for a client. The plaintext is
// returned exactly once; only its SHA-256 hash is persisted.
func (s *Store) IssueToken(ctx context.Context, clientID, label string, scopes []string, ttl time.Duration) (string, TokenView, error) {
	if _, err := s.GetClient(ctx, clientID); err != nil {
		return "", TokenView{}, err
	}
	if ttl <= 0 {
		return "", TokenView{}, errors.New("clients: token ttl must be positive")
	}
	plain, err := newOpaqueToken("agt_")
	if err != nil {
		return "", TokenView{}, fmt.Errorf("clients: generate token: %w", err)
	}
	scopesJSON, _ := json.Marshal(scopes)
	now := time.Now()
	row := tokenRow{
		ID: newID("tok-"), ClientID: clientID, Label: label,
		Prefix: plain[:12], TokenHash: hashToken(plain),
		ScopesJSON: string(scopesJSON),
		ExpiresAt:  now.Add(ttl), CreatedAt: now, UpdatedAt: now,
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return "", TokenView{}, fmt.Errorf("clients: store token: %w", err)
	}
	return plain, toTokenView(row), nil
}

// ListTokens returns token metadata for a client.
func (s *Store) ListTokens(ctx context.Context, clientID string) ([]TokenView, error) {
	var rows []tokenRow
	if err := s.db.WithContext(ctx).Where("client_id = ?", clientID).Order("created_at ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("clients: list tokens: %w", err)
	}
	views := make([]TokenView, 0, len(rows))
	for _, row := range rows {
		views = append(views, toTokenView(row))
	}
	return views, nil
}

// RevokeToken revokes a token by ID; takes effect on the next request.
func (s *Store) RevokeToken(ctx context.Context, tokenID string) error {
	now := time.Now()
	res := s.db.WithContext(ctx).Model(&tokenRow{}).
		Where("id = ? AND revoked_at IS NULL", tokenID).
		Updates(map[string]any{"revoked_at": &now, "updated_at": now})
	if res.Error != nil {
		return fmt.Errorf("clients: revoke token: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) lookupToken(ctx context.Context, plain string) (tokenRow, error) {
	if !strings.HasPrefix(plain, "agt_") || len(plain) != 68 {
		return tokenRow{}, execution.ErrInvalidToken
	}
	var row tokenRow
	err := s.db.WithContext(ctx).Where("token_hash = ?", hashToken(plain)).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return tokenRow{}, execution.ErrInvalidToken
	}
	if err != nil {
		return tokenRow{}, fmt.Errorf("clients: lookup token: %w", err)
	}
	return row, nil
}

func (s *Store) checkTokenRow(row tokenRow) error {
	if row.RevokedAt != nil {
		return execution.ErrTokenRevoked
	}
	if !time.Now().Before(row.ExpiresAt) {
		return execution.ErrTokenExpired
	}
	return nil
}

func (s *Store) touchToken(ctx context.Context, id string) {
	now := time.Now()
	_ = s.db.WithContext(ctx).Model(&tokenRow{}).Where("id = ?", id).
		Updates(map[string]any{"last_used_at": &now, "updated_at": now}).Error
}

// Verify implements execution.TokenVerifier using persisted client tokens.
// Tenant identity (client ID) is resolved from the token record only, and
// only live clients may execute.
func (s *Store) Verify(ctx context.Context, plain string) (execution.TenantContext, error) {
	row, err := s.lookupToken(ctx, plain)
	if err != nil {
		return execution.TenantContext{}, err
	}
	if err := s.checkTokenRow(row); err != nil {
		return execution.TenantContext{}, err
	}
	client, err := s.GetClient(ctx, row.ClientID)
	if err != nil {
		return execution.TenantContext{}, execution.ErrInvalidToken
	}
	if client.Status != StatusLive {
		return execution.TenantContext{}, ErrClientInactive
	}
	var scopes []string
	_ = json.Unmarshal([]byte(row.ScopesJSON), &scopes)
	s.touchToken(ctx, row.ID)
	return execution.TenantContext{
		TenantID: client.ID,
		UserID:   client.ID,
		TokenID:  row.ID,
		Scopes:   scopes,
	}, nil
}

// VerifyScope additionally requires a scope.
func (s *Store) VerifyScope(ctx context.Context, plain, scope string) (execution.TenantContext, error) {
	tctx, err := s.Verify(ctx, plain)
	if err != nil {
		return execution.TenantContext{}, err
	}
	for _, granted := range tctx.Scopes {
		if granted == scope {
			return tctx, nil
		}
	}
	return execution.TenantContext{}, fmt.Errorf("%w: requires %s", execution.ErrTokenScope, scope)
}

// VerifyTokenID revalidates by token ID for execution pre-dispatch checks.
func (s *Store) VerifyTokenID(ctx context.Context, tokenID string) (execution.TenantContext, error) {
	var row tokenRow
	if err := s.db.WithContext(ctx).Where("id = ?", tokenID).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return execution.TenantContext{}, execution.ErrInvalidToken
		}
		return execution.TenantContext{}, fmt.Errorf("clients: lookup token by id: %w", err)
	}
	if err := s.checkTokenRow(row); err != nil {
		return execution.TenantContext{}, err
	}
	client, err := s.GetClient(ctx, row.ClientID)
	if err != nil {
		return execution.TenantContext{}, execution.ErrInvalidToken
	}
	if client.Status != StatusLive {
		return execution.TenantContext{}, ErrClientInactive
	}
	var scopes []string
	_ = json.Unmarshal([]byte(row.ScopesJSON), &scopes)
	return execution.TenantContext{TenantID: client.ID, UserID: client.ID, TokenID: row.ID, Scopes: scopes}, nil
}

var _ execution.TokenVerifier = (*Store)(nil)

func toTokenView(row tokenRow) TokenView {
	var scopes []string
	_ = json.Unmarshal([]byte(row.ScopesJSON), &scopes)
	return TokenView{
		ID: row.ID, ClientID: row.ClientID, Label: row.Label, Prefix: row.Prefix,
		Scopes: scopes, ExpiresAt: row.ExpiresAt, Revoked: row.RevokedAt != nil,
		LastUsedAt: row.LastUsedAt, CreatedAt: row.CreatedAt,
	}
}
