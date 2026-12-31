# ADR-0003 — ADK session persistence

**Status:** Accepted with recovery and retention conditions (2026-12-31)
**Phase 0 review:** approved; add recovery contract and retention.

## Context

ADK's `session.InMemoryService()` is development-only. ADK Go v2.11.0 ships `session/database` backed by GORM with `AutoMigrate` and a `session.Service` interface (`Create/Get/List/Delete/AppendEvent`).

A Phase 0 spike proved `database.NewSessionServiceFromDB` over `github.com/glebarez/sqlite` (pure Go) + `gorm.io/gorm v1.31.2` persists events to SQLite and survives reopening the file (4 persisted events after one tool-calling turn).

**Correction:** that proves basic session persistence across reopen. It does **not** prove recovery of partially completed agent runs, tool execution, or approvals.

## Decision

- Use ADK `session/database` on a dedicated local SQLite file `adk_sessions.db` in the app data directory, created through a factory behind a narrow interface.
- Run `database.AutoMigrate` on startup; keep its schema and migration lifecycle separate from PocketBase migrations.
- Never fall back to in-memory sessions in production.
- Keep an adapter option open (custom `session.Service` over Agenrail persistence) if unified backup/transaction requirements justify it later.
- Do not let application packages depend directly on GORM or ADK `session/database` implementation details.

### Identity and authority

- ADK session IDs map to `agent_runs.runtime_session_id`.
- **`agent_runs` and `tool_steps` are the operational source of truth.** ADK events are runtime history and must not independently authorize tool execution, approval, or budget changes.
- ADK session state may contain only sanitized runtime context; no secrets, tokens, raw credentials, or restricted payloads.

### Recovery contract (required in Gate 2)

| Failure scenario | Required behavior |
|---|---|
| ADK session exists, Agenrail run missing | Detect inconsistency; do not silently execute. Quarantine/flag and require explicit operator action. |
| Agenrail run exists, ADK session missing/unavailable | Mark runtime context unavailable; do not auto-create a fresh session as if nothing happened. Require controlled recovery. |
| Process crashes during tool execution | Reconcile execution state before any retry; never blindly re-dispatch an operation that may have completed. Use idempotency/reconciliation/`uncertain` state. |
| Process crashes while approval is pending | Pending approval remains durable and available after restart; no provider call occurs. |
| Process crashes after approval but before/during execution | Recover execution state without duplicate side effects; use idempotency key and reconciliation/`uncertain` state. |
| ADK session contains sensitive information | Sanitization prevents secret persistence in session state, events, prompts, tool arguments, and logs. |

### Retention and cleanup

Define and implement retention for `adk_sessions.db` (for example, configurable age/size-based pruning of completed sessions) while keeping `agent_runs`, `tool_steps`, and audit records. Cleanup must be tested and must not delete sessions needed by active runs, pending approvals, or unresolved `executing`/`uncertain` operations.

## Consequences

- Backup must include `adk_sessions.db` alongside PocketBase DBs/files, with a consistent snapshot story.
- Recovery behavior must be implemented as tests, not documentation-only.
- No secrets may be stored in ADK session state/events.

## Evidence

- `../architecture-validation.md` §3.2, §5
- `../phase0-evidence/spikes/adk-spike/`
- `../phase0-evidence/outputs/adk-spike.txt`
