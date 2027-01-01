// Package security holds Agenrail's Gate 2 tenant-isolation fixtures:
// a tenant-scoped record/file repository, a realtime authorization broker,
// and an ADK Web launcher address guard. These are prototype seams proving
// the isolation contract at repository level (G2-4); Gate 3 promotes the
// patterns into production stores. Nothing here is mounted on production
// routes.
package security

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

// Trusted identity kinds.
var (
	ErrMissingTenant  = errors.New("security: tenant context is required")
	ErrNotFound       = errors.New("security: record not found")
	ErrTenantMismatch = errors.New("security: tenant mismatch")
	ErrOwnerExists    = errors.New("security: owner already bootstrapped")
	ErrNotOwner       = errors.New("security: owner privileges required")
)

// Context is trusted, server-derived identity for repository calls. It is
// built by the token seam (execution.TenantContext in production wiring);
// callers never choose TenantID per-call.
type Context struct {
	TenantID string
	UserID   string
	// Owner marks the deployment owner (bootstrap identity). Realtime
	// owner-authorized subscriptions and owner-only operations check it.
	Owner bool
}

// RequireTenant fails closed when no trusted tenant is present.
func (c Context) RequireTenant() error {
	if strings.TrimSpace(c.TenantID) == "" {
		return ErrMissingTenant
	}
	return nil
}

// ValidateAddressShape is a PocketBase-style collection-hook equivalent for
// the fixture store: a write whose (optional) claimed tenant disagrees with
// the trusted context is rejected rather than silently accepted. A blank
// claim is filled from the trusted context by callers.
func (c Context) ValidateClaimedTenant(claimed string) error {
	if err := c.RequireTenant(); err != nil {
		return err
	}
	if claimed != "" && claimed != c.TenantID {
		return ErrTenantMismatch
	}
	return nil
}

// DefaultADKWebAddr is the loopback bind ADK's own web launcher defaults to
// (google.golang.org/adk/v2/cmd/launcher/web: defaultHost "127.0.0.1"). The
// Agenrail production server never mounts ADK Web; this guard exists so any
// future local-only dev launcher cannot silently bind externally.
const DefaultADKWebAddr = "127.0.0.1:8080"

// ValidateADKWebAddr requires a loopback bind unless allowNonLoopback is set
// explicitly (container dev only). Port 0 (ephemeral) is allowed.
func ValidateADKWebAddr(addr string, allowNonLoopback bool) error {
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("security: invalid ADK web address %q: %w", addr, err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 0 || port > 65535 {
		return fmt.Errorf("security: invalid ADK web port in %q", addr)
	}
	if allowNonLoopback {
		return nil
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("security: ADK web host %q is not loopback", host)
	}
	if !ip.IsLoopback() {
		return fmt.Errorf("security: ADK web host %q is not loopback (set explicit opt-in for containers)", host)
	}
	return nil
}
