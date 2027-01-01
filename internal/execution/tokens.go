package execution

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// TokenService is the Gate 2 minimal token-lifecycle fixture behind the
// TokenVerifier seam: issuance stores only the SHA-256 hash of the opaque
// token, verification distinguishes unknown/malformed, expired, revoked,
// and wrong-scope tokens. It is in-memory and prototype-only; production
// issuance/persistence is Gate 3. Plain tokens are never logged or stored.
type TokenService struct {
	mu      sync.Mutex
	records map[string]*tokenRecord // keyed by token hash
	now     func() time.Time
}

type tokenRecord struct {
	tokenID   string
	tenantID  string
	userID    string
	scopes    []string
	expiresAt time.Time
	revoked   bool
}

// NewTokenService creates an empty token fixture service.
func NewTokenService() *TokenService {
	return &TokenService{records: map[string]*tokenRecord{}, now: time.Now}
}

// Issue mints a new opaque token for (tenantID, userID) with scopes expiring
// after ttl. It returns the plain token (shown once, Gate 3 UX) and its ID.
func (s *TokenService) Issue(tenantID, userID string, scopes []string, ttl time.Duration) (plainToken, tokenID string, err error) {
	if tenantID == "" || userID == "" {
		return "", "", errors.New("execution: tenant and user are required to issue a token")
	}
	if ttl <= 0 {
		return "", "", errors.New("execution: token ttl must be positive")
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", "", fmt.Errorf("execution: generate token: %w", err)
	}
	plainToken = "agt_" + hex.EncodeToString(raw[:])
	tokenID = "tok-" + hex.EncodeToString(raw[:8])
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[tokenHash(plainToken)] = &tokenRecord{
		tokenID:   tokenID,
		tenantID:  tenantID,
		userID:    userID,
		scopes:    append([]string(nil), scopes...),
		expiresAt: s.now().Add(ttl),
	}
	return plainToken, tokenID, nil
}

// Verify implements TokenVerifier.
func (s *TokenService) Verify(_ context.Context, token string) (TenantContext, error) {
	rec, err := s.lookup(token)
	if err != nil {
		return TenantContext{}, err
	}
	return TenantContext{
		TenantID: rec.tenantID,
		UserID:   rec.userID,
		TokenID:  rec.tokenID,
		Scopes:   append([]string(nil), rec.scopes...),
	}, nil
}

// VerifyScope verifies the token and additionally requires scope.
func (s *TokenService) VerifyScope(ctx context.Context, token, scope string) (TenantContext, error) {
	tctx, err := s.Verify(ctx, token)
	if err != nil {
		return TenantContext{}, err
	}
	for _, granted := range tctx.Scopes {
		if granted == scope {
			return tctx, nil
		}
	}
	return TenantContext{}, fmt.Errorf("%w: requires %s", ErrTokenScope, scope)
}

// VerifyTokenID revalidates a previously issued token by ID (used by
// pre-dispatch revalidation to detect revocation/expiry after approval).
func (s *TokenService) VerifyTokenID(_ context.Context, tokenID string) (TenantContext, error) {
	if tokenID == "" {
		return TenantContext{}, ErrInvalidToken
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, rec := range s.records {
		if rec.tokenID != tokenID {
			continue
		}
		if err := s.checkRecord(rec); err != nil {
			return TenantContext{}, err
		}
		return TenantContext{
			TenantID: rec.tenantID,
			UserID:   rec.userID,
			TokenID:  rec.tokenID,
			Scopes:   append([]string(nil), rec.scopes...),
		}, nil
	}
	return TenantContext{}, ErrInvalidToken
}

// Revoke revokes a token by ID or by plain token value.
func (s *TokenService) Revoke(tokenIDOrPlain string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rec, ok := s.records[tokenHash(tokenIDOrPlain)]; ok {
		rec.revoked = true
		return true
	}
	for _, rec := range s.records {
		if rec.tokenID == tokenIDOrPlain {
			rec.revoked = true
			return true
		}
	}
	return false
}

func (s *TokenService) lookup(token string) (*tokenRecord, error) {
	if !strings.HasPrefix(token, "agt_") || len(token) != len("agt_")+64 {
		return nil, ErrInvalidToken
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.records[tokenHash(token)]
	if !ok {
		return nil, ErrInvalidToken
	}
	if err := s.checkRecord(rec); err != nil {
		return nil, err
	}
	return rec, nil
}

func (s *TokenService) checkRecord(rec *tokenRecord) error {
	if rec.revoked {
		return ErrTokenRevoked
	}
	if !s.now().Before(rec.expiresAt) {
		return ErrTokenExpired
	}
	return nil
}

func tokenHash(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

// tokenIDVerifier is implemented by verifiers that can revalidate a token
// by ID at dispatch time (TokenService). StaticTokenVerifier does not.
type tokenIDVerifier interface {
	VerifyTokenID(ctx context.Context, tokenID string) (TenantContext, error)
}

var _ TokenVerifier = (*TokenService)(nil)
var _ tokenIDVerifier = (*TokenService)(nil)
