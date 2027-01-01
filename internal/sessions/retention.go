package sessions

import (
	"context"
	"errors"
	"fmt"
	"time"

	"google.golang.org/adk/v2/session"
)

// Scope identifies one app/user pair to sweep for retention. ADK List is
// scoped by app+user, so cleanup enumerates the union of scopes found in the
// prototype links and any scopes supplied by the caller.
type Scope struct {
	AppName string
	UserID  string
}

// RetentionPolicy bounds which sessions cleanup may delete.
type RetentionPolicy struct {
	// MaxAge is the minimum age (now - last update) a session must exceed
	// before it is eligible. Exactly MaxAge old is kept (strictly greater).
	MaxAge time.Duration
	// Now injects the sweep clock for deterministic boundary tests. Zero
	// means time.Now.
	Now time.Time
	// Scopes adds app/user pairs to sweep (for orphan sessions with no link).
	Scopes []Scope
}

// Cleanup deletes eligible sessions and their prototype links:
//
//   - linked sessions with a terminal status older than MaxAge;
//   - orphan sessions (no link) older than MaxAge;
//   - links whose ADK session is already gone, when terminal and old.
//
// It never deletes protected statuses (active, waiting/pending approval,
// approved, executing, uncertain, interrupted), unknown statuses, or
// sessions at or younger than MaxAge. agent_runs/tool_steps/audit history in
// the production ledger is unaffected; only ADK runtime sessions are swept.
func (s *Store) Cleanup(ctx context.Context, policy RetentionPolicy) ([]Ref, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("sessions: store is not open")
	}
	now := policy.Now
	if now.IsZero() {
		now = time.Now()
	}
	cutoffAge := policy.MaxAge

	links, err := s.listLinks(ctx)
	if err != nil {
		return nil, err
	}

	// Sweep scopes: distinct link scopes plus caller-supplied scopes.
	scopeSet := map[Scope]bool{}
	for _, link := range links {
		scopeSet[Scope{AppName: link.Ref.AppName, UserID: link.Ref.UserID}] = true
	}
	for _, scope := range policy.Scopes {
		if scope.AppName == "" {
			scope.AppName = AppName
		}
		if scope.UserID != "" {
			scopeSet[scope] = true
		}
	}

	var deleted []Ref

	// Links whose ADK session no longer exists: remove terminal, old links.
	for _, link := range links {
		if _, err := s.GetSession(ctx, link.Ref); err != nil {
			if !errors.Is(err, session.ErrNotFound) {
				return deleted, fmt.Errorf("sessions: cleanup get %s: %w", link.Ref.SessionID, err)
			}
			if TerminalStatus(link.Status) && now.Sub(link.UpdatedAt) > cutoffAge {
				if err := s.deleteLinkByRun(ctx, link.RunID); err != nil {
					return deleted, fmt.Errorf("sessions: cleanup stale link %s: %w", link.RunID, err)
				}
				deleted = append(deleted, link.Ref)
			}
		}
	}

	for scope := range scopeSet {
		infos, err := s.ListSessions(ctx, scope.AppName, scope.UserID)
		if err != nil {
			return deleted, fmt.Errorf("sessions: cleanup list %s/%s: %w", scope.AppName, scope.UserID, err)
		}
		for _, info := range infos {
			age := now.Sub(info.LastUpdateTime)
			if age <= cutoffAge {
				continue
			}
			link, linkErr := s.GetLinkBySession(ctx, info.Ref)
			if linkErr == nil {
				if ProtectedStatus(link.Status) || !TerminalStatus(link.Status) {
					continue
				}
				// Terminal and old: delete session + link.
				if err := s.DeleteSession(ctx, info.Ref); err != nil {
					return deleted, fmt.Errorf("sessions: cleanup delete %s: %w", info.Ref.SessionID, err)
				}
				deleted = append(deleted, info.Ref)
				continue
			}
			if !errors.Is(linkErr, ErrLinkNotFound) {
				return deleted, linkErr
			}
			// Orphan and old: eligible for sweep.
			if err := s.DeleteSession(ctx, info.Ref); err != nil {
				return deleted, fmt.Errorf("sessions: cleanup delete orphan %s: %w", info.Ref.SessionID, err)
			}
			deleted = append(deleted, info.Ref)
		}
	}
	return deleted, nil
}
