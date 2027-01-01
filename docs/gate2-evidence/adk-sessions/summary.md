# G2-2 — ADK session persistence and recovery evidence

_Date: 2026-12-31_
_Baseline: G2-1 branch `feat/gate2a-sqlite-vector-matrix` (`95cdcb6`, PR #3 open)_
_Branch: `feat/gate2b-adk-session-recovery` (stacked on G2-1)_
_Scope: `internal/sessions` factory + prototype linkage ledger only. No production ADK Web exposure, no real model/provider calls (deterministic fake model), no production routes._

## 1. Environment and configuration

- Environment capture: [environment.txt](environment.txt)
- Go `1.27.5` (`go 1.27.3` + `toolchain go1.27.5`), native runtime Linux/amd64; CGO-free cross-builds compile-only for other targets.
- Pins added in this task only: `google.golang.org/adk/v2 v2.11.0`, `github.com/glebarez/sqlite v1.11.0`, `gorm.io/gorm v1.31.2` (enforced exactly by `scripts/check-dependencies.sh gate2`). Their transitive `golang.org/x/*` upgrades are in `go.mod`/`go.sum` ([module-versions.txt](module-versions.txt)).
- Storage: dedicated `adk_sessions.db` (glebarez/sqlite, WAL, single serialized connection). `database.AutoMigrate` runs on the unwrapped ADK service on every `sessions.Open`; the prototype linkage table `agenrail_run_sessions` is migrated separately in the same file.
- Boundary: domain code uses `internal/sessions` types; `Store.ADKService()` is the documented wiring-only exception for the ADK runner. A sanitizing wrapper rejects secret-bearing state/events before persistence.

## 2. Reproduction

```sh
docs/gate2-evidence/adk-sessions/capture.sh
```

Records every command and exit status in [commands.txt](commands.txt); all exited `0`.

- Matrix tests (verbose): [matrix-output.txt](matrix-output.txt) — 12 passing test functions, 0 failing, 1 skip (crash helper in-process; exercised as a subprocess by B05).
- Formatting/vet: [formatting.txt](formatting.txt), [vet.txt](vet.txt) (empty = clean).
- Module verify / guard / versions: [module-verify.txt](module-verify.txt), [dependency-guard.txt](dependency-guard.txt), [module-versions.txt](module-versions.txt).
- Unit + race: [unit-tests.txt](unit-tests.txt), [race-tests.txt](race-tests.txt).
- Frontend: [frontend-check.txt](frontend-check.txt), [frontend-build.txt](frontend-build.txt), [frontend-dist-diff.txt](frontend-dist-diff.txt) (empty diff).
- Cross-builds: [cross-build.txt](cross-build.txt).

## 3. Results

| ID | Test(s) | Result | Notes |
|---|---|---|---|
| B01 | `TestB01FakeModelTurnPersistsAcrossReopen` | PASS | Fake-model turn with echo tool; close/reopen preserves session + event count; run link resolves; reconcile `ok`. |
| B02 | `TestB02InterruptedRunRecoversExistingSession` | PASS | Detach (close with active link) → reopen recovers same session/events (not recreated), link marked `interrupted`, reconciliation required. |
| B03 | `TestB03OrphanSessionAndMissingRunDetected` | PASS | Session without link → `orphan_session`; unknown run → `run_missing`. |
| B04 | `TestB04RunWithoutSessionFailsClosed` | PASS | Link without ADK session, and ADK session deleted under a live link → `session_missing`; list stays empty (no silent fresh session). |
| B05 | `TestB05CrashDuringExecutionRecovers`, `TestB05ExecutingStateRequiresReconciliation` | PASS | Real SIGKILL subprocess mid-execution: durable event + `executing` link survive, reconcile `ok/executing`, reconciliation required, retention protects it. |
| B06 | `TestB06OpenFailsClosedOnBadDatabase` | PASS | Corrupt file, missing parent dir, empty path → `Open` errors; no in-memory fallback. |
| B07 | `TestB07SecretSentinelNeverPersisted` | PASS | Sentinel in state, secret-like key, Bearer value, and sentinel in appended event all rejected with `ErrSecretMaterial`; sentinel absent from error surfaces and from DB/WAL files after close. |
| B08 | `TestB08RetentionCleanupBoundariesAndProtection`, `TestB08StaleTerminalLinkRemovedByCleanup` | PASS | Terminal/orphan+old deleted (session+link); exact-boundary and recent kept; protected statuses (active/pending_approval/executing/uncertain/interrupted/approved/waiting_approval) and unknown statuses survive a +24h sweep; stale terminal links removed. |
| B09 | `TestB09BackupRestoreConsistentSnapshot` | PASS | `VACUUM INTO` backup restores into a fresh store; session/events/link intact; reconcile `ok`; duplicate-destination backup rejected. |
| B10 | `TestB10ConcurrentAccessAndCleanupRace` | PASS | 6 workers × 10 appends with concurrent get/list and cleanup sweeps; no lost events (also green under `-race`). |

## 4. Limitations / caveats

- **Prototype linkage, not the production ledger.** `agenrail_run_sessions` proves recovery semantics; Gate 3's `agent_runs`/`tool_steps`/`audit_events` remain authoritative and replace it.
- **Retention sweep scopes.** ADK `List` is app/user-scoped, so cleanup enumerates link scopes plus caller-supplied scopes. A production sweep needs a user/tenant registry (Gate 3) or a storage-level query.
- **Single serialized connection** is a prototype simplification (no `database is locked` under B10, at the cost of write parallelism).
- **Sanitization is a seam.** Forbidden values are caller-registered sentinels plus key/Bearer heuristics; Gate 3's vault integration must register real secret material and enforce equivalent checks on the unified execution path.
- **Non-native runtime compile-only**, same caveat as G2-1.

## 5. Decision

All B01–B10 criteria pass. ADR-0003 is accepted with the verified recovery contract, retention policy, sanitization seam, and backup mechanism recorded above. Gate 3 remains blocked pending G2-3–G2-5.

Raw evidence: [environment.txt](environment.txt) · [commands.txt](commands.txt) · [matrix-output.txt](matrix-output.txt) · [unit-tests.txt](unit-tests.txt) · [race-tests.txt](race-tests.txt) · [dependency-guard.txt](dependency-guard.txt) · [module-versions.txt](module-versions.txt) · [cross-build.txt](cross-build.txt) · [capture.sh](capture.sh)
