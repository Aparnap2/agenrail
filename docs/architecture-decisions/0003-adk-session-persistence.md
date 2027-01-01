# ADR-0003 — ADK session persistence

**Status:** Accepted (2026-12-31) — G2-2 recovery/retention evidence complete on the stacked `feat/gate2b-adk-session-recovery` branch (pending merge); production wiring awaits later Gate 2/3 review.
**Phase 0 review:** approved; recovery contract and retention proved in G2-2.
**G2-2 evidence:** [docs/gate2-evidence/adk-sessions/summary.md](../gate2-evidence/adk-sessions/summary.md)

## Context

ADK's `session.InMemoryService()` is development-only. ADK Go v2.11.0 ships `session/database` backed by GORM with `AutoMigrate` and a `session.Service` interface (`Create/Get/List/Delete/AppendEvent`). A Phase 0 spike proved basic persistence across reopen. It did **not** prove recovery of partially completed runs, mismatch detection, sanitization, retention, or backup consistency. Those are proved here.

## Decision (verified by G2-2)

- ADK sessions use `session/database` on a dedicated local SQLite file `adk_sessions.db`, created only through the narrow `internal/sessions` factory (`sessions.Open`). The factory runs `database.AutoMigrate` (unwrapped service) then wraps the service with a secret-sanitizing layer. Application services use the `internal/sessions` types (`Ref`, `Info`, `Link`, statuses, reconcile results); the single wiring exception is `Store.ADKService()` for handing a service to the ADK runner at the composition root / Gate 2 harness.
- The factory fails closed: empty path, missing parent directory, unwritable or corrupt database → error, never an in-memory fallback. The prototype database uses WAL and a single serialized connection.
- `agent_runs`/`tool_steps` remain the operational source of truth in production. The Gate 2 prototype linkage table (`agenrail_run_sessions`) lives in the same file only to prove recovery/retention/backup consistency; Gate 3 replaces it with the authoritative ledger. ADK events never authorize execution, approval, or budget changes.
- ADK session state may contain only sanitized runtime context. The sanitizing wrapper rejects (fail-closed, nothing persisted) state/events containing configured forbidden values, Bearer-shaped tokens, or secret-like keys (`api_key`, `*_password`, `*_secret`, credential segments, ...).

### Recovery contract (implemented and tested in G2-2)

| Failure scenario | Behavior (B-test) |
|---|---|
| ADK session exists, Agenrail run missing | `ReconcileSession` → `orphan_session`; flagged, never executable (B03). No execution authority is derived from the session alone. |
| Agenrail run exists, ADK session missing/unavailable | `ReconcileRun` → `session_missing`; runtime context unavailable; no fresh session is auto-created (B04). Controlled recovery required. |
| Interrupted/detached run | Existing session is recovered after reopen (same ID/events), link marked `interrupted`, `RequiresReconciliation` true; never silently recreated (B02). |
| Crash during execution | Real SIGKILL subprocess test: session, one durable event, and `executing` link survive; status preserved and flagged for reconciliation before any redispatch (B05). |
| Corrupt/unavailable session DB | `Open` fails closed (B06). |
| Secret-bearing state/events | Rejected before persistence; sentinel absent from DB file and error surfaces (B07). |
| Backup/restore | `VACUUM INTO` snapshot restores sessions+links consistently; restored run reconciles `ok` (B09). |

### Retention and cleanup (implemented in G2-2)

`Store.Cleanup(policy)` sweeps scopes (link scopes plus caller-supplied app/user scopes — ADK `List` is app/user-scoped, a documented prototype limitation):

- Deletes only terminal-status linked sessions older than `MaxAge`, orphan sessions older than `MaxAge`, and stale terminal links whose ADK session is already gone.
- Preserves protected statuses (`active`, `requested`, `waiting_approval`, `pending_approval`, `approved`, `executing`, `uncertain`, `interrupted`), unknown statuses (fail-closed), and sessions at or younger than `MaxAge` (strictly-greater boundary, B08).
- Cleanup never touches the production run/step/audit ledger (Gate 3); it sweeps ADK runtime sessions only.

Concurrency (B10): concurrent append/get/list plus a concurrent cleanup sweep lose no events for active sessions. The single serialized connection is a deliberate prototype simplification.

## Consequences

- ADK `v2.11.0`, glebarez/sqlite `v1.11.0`, and GORM `v1.31.2` are now exact required pins in `scripts/check-dependencies.sh gate2` (their transitive `golang.org/x/*` upgrades are recorded in `go.mod`/`go.sum` and `module-versions.txt`).
- Backup must include `adk_sessions.db` alongside the PocketBase DBs; G2-2 proves the snapshot/restore mechanism on the dedicated file.
- The sanitizing wrapper is a Gate 2 seam: Gate 3's vault/policy integration must supply real forbidden values and enforce the same checks on the unified execution path (G2-3/G2-4).
- `AutoMigrate` must run on the unwrapped ADK service before wrapping; ADK upgrades that change the storage schema must re-run this suite.

## Evidence

- G2-2 matrix evidence: [../gate2-evidence/adk-sessions/summary.md](../gate2-evidence/adk-sessions/summary.md)
- `../architecture-validation.md` §3.2, §5
- `../phase0-evidence/spikes/adk-spike/`
- `../phase0-evidence/outputs/adk-spike.txt`
