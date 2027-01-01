# Gate 2 execution plan — architecture proof

_Status: **Implemented (G2-1–G2-5), pending stacked-PR merge review** (2026-12-31). This document was the original plan (no implementation); the implementation landed in PRs #3–#6 plus the G2-5 exit review, with evidence indexed in [gate2-evidence/README.md](gate2-evidence/README.md). Production driver wiring remains unchanged pending Gate 3._

_Baseline: `v0.1.0-gate1` → `c975e9f` on `main` (`Aparnap2/agenrail`). Gate 1 is merged, tagged, and CI-verified. The PocketBase fork (`Aparnap2/pocketbase` / `/home/aparna/Desktop/Agenrail`) is untouched and must stay untouched._

_Source decisions: [ADR-0001](architecture-decisions/0001-dependency-pins.md), [ADR-0002](architecture-decisions/0002-sqlite-driver-and-vector-store.md), [ADR-0003](architecture-decisions/0003-adk-session-persistence.md), [ADR-0004](architecture-decisions/0004-approval-contract.md), [architecture validation](architecture-validation.md), [implementation plan](implementation-plan.md)._

## 1. Objective and hard boundaries

Gate 2 proves that Agenrail can safely execute, pause, recover, and resume an agent tool call across tenant boundaries and process crashes before any security-sensitive product implementation starts.

**Central milestone:** POC 3 (G2-3 below). The vector-store matrix and ADK session recovery tests are required gates, but the defining architectural risk is whether a governed tool call retains trusted tenant identity, durable approval state, idempotency, and honest `uncertain` reconciliation across restarts and crashes.

Gate 2 does **not** deliver production features:

- No production secret vault, envelope-encryption integration, key management, or real credentials.
- No real provider connectors, outbound provider calls, or unrestricted HTTP proxy.
- No production gateway REST surface, production policy engine, spend ledger, or operator UI.
- No client CRUD, intake, file storage product, or document ingestion/RAG product.
- No production ADK Web exposure.
- No change to the default PocketBase SQLite driver in `internal/app` until G2-1 completes and its decision is reviewed.
- No exactly-once external side-effect claim. Prove durable internal transitions, provider idempotency where supported, and explicit `uncertain` reconciliation.

Test scaffolding may add minimal prototype seams (token-to-tenant context, durable approval/run tables, mock connector, test-only HTTP handler) needed to prove the contract. Mark prototype-only code and interfaces clearly; do not promote it into a production gateway.

## 2. Preserved pins and repository rules

Preserve the approved versions exactly (ADR-0001). Gate 2 tasks add a dependency only when the task needs it; never upgrade a pin in the same PR.

| Component | Pin | Gate 2 use |
|---|---|---|
| Go | `>= 1.27.3`; `go 1.27.3` + `toolchain go1.27.5`; CI/release `1.27.5` | All tasks |
| PocketBase | `github.com/pocketbase/pocketbase v0.40.6` | All tasks |
| Google ADK Go | `google.golang.org/adk/v2 v2.11.0` | G2-2, G2-3, G2-4 |
| ADK session DB deps | `github.com/glebarez/sqlite v1.11.0`, `gorm.io/gorm v1.31.2` | G2-2 |
| ncruces SQLite | `github.com/ncruces/go-sqlite3 v0.19.0` **exact** | G2-1 experiment and any approved vector adapter |
| sqlite-vec bindings | `github.com/asg017/sqlite-vec-go-bindings v0.1.7-alpha.2` | G2-1 experiment and any approved vector adapter |

Rules:

- Work in the product repository `/home/aparna/Desktop/agenrail`; never modify PocketBase internals.
- Keep the default `internal/app` PocketBase driver unchanged until G2-1's decision is accepted.
- Update `scripts/check-dependencies.sh` deliberately: Gate 1 mode continues to forbid Gate 2 modules; Gate 2 mode allows only the exact approved pins above. CI must assert resolved ncruces is exactly `v0.19.0` whenever sqlite-vec is in the module graph.
- One isolated branch/PR per task using `feat/gate2-*` (or `docs/gate2-*` for documentation), based on the previous accepted task or `main`.
- Every task commits reproducible tests and raw captured evidence under `docs/gate2-evidence/` (commands, exit codes, environment, outputs). Tests must not require external network access or real secrets.
- Preserve Gate 1 quality gates: `gofmt`, `go vet ./...`, `go test ./...`, `go test -race ./...`, `go mod verify`, dependency guard, CGO-free cross-builds, frontend checks/build/diff.
- Stop after each task for review. Do not roll multiple task deliverables into one PR.

## 3. Current evidence gaps

Phase 0 evidence is useful orientation, not Gate 2 proof.

| Area | Already shown in Phase 0 | Missing Gate 2 proof |
|---|---|---|
| ncruces + sqlite-vec | Single-connection `vec_version()`/KNN; basic PocketBase write/read/backup/restart smoke; compile matrix | Pool-wide module registration, per-connection PRAGMAs, pool churn, concurrent vector workload, realtime/auth, crash, restore, migration rollback, URI/Windows handling, benchmark |
| ADK sessions | 4 persisted events survive reopen; one custom tool call | Interrupted-run recovery, session/run mismatch detection, crash outcomes, sanitization, retention/cleanup, backup/restore |
| Unified execution/approvals | ADK tool and confirmation API inspected only | End-to-end allowed/approval/deny paths, durable state machine, canonical digest, revalidation, atomic claim, concurrency, crash matrix, `uncertain` reconciliation, session/ledger authority |
| Tenant identity/security | Documented requirements only | Token lifecycle failures, server-derived identity, cross-client matrix at repository/query level, vector tenant filtering, file/session isolation, approval mutation rejection |
| Remaining POC 1/2 items | Gate 1 bootstrap/PocketBase rails | Owner bootstrap shape, collection hooks, realtime authorization, product-shape rollback, local-only ADK Web launcher |

## 4. Task sequence and dependencies

| Task | Priority | Depends on | Deliverable |
|---|---|---|---|
| G2-1 SQLite/vector-store matrix | P1 | Gate 1 baseline | Reproducible matrix report + final ADR-0002 decision |
| G2-2 ADK session persistence and recovery | P2 | Gate 1 baseline | Session factory/recovery tests + findings (can run in parallel with G2-1) |
| G2-3 POC 3 unified execution and durable approvals | P3 | G2-2 session seam; minimal tenant seam built in this task | Working execution/approval prototype + crash/concurrency evidence |
| G2-4 Tenant identity and security proof | P4 | G2-3 (extends its tenant seam; adversarial matrix) | Automated cross-tenant/authorization tests + remaining POC 1/2 checks |
| G2-5 Gate 2 exit review | P5 | G2-1..G2-4 accepted | Updated ADRs/validation/evidence index + explicit Gate 3 authorization decision |

Suggested order: G2-1 and G2-2 may run in parallel; G2-3 starts as soon as G2-2's session interface is accepted and builds the single minimal token→tenant resolution seam that G2-4 then hardens and adversarially tests. G2-4 also closes the remaining POC 1/2 checks. Do not start Gate 3 work before G2-5 is formally accepted; do not expose any Gate 2 prototype on the production `serve` route set.

---

## G2-1 — SQLite / vector-store compatibility matrix (P1)

**Goal:** Determine with reproducible evidence whether PocketBase can ship on the same database with `ncruces/go-sqlite3 v0.19.0` + `sqlite-vec v0.1.7-alpha.2`, or whether Agenrail keeps PocketBase's default driver and places vectors in a separate `vectors.db` behind `VectorStore`.

**Isolated scope:**

- Test harness that bootstraps the exact PocketBase configuration intended to ship, using the approved pins. Keep this experiment out of the default `internal/app` driver choice until the decision PR.
- A minimal `VectorStore` boundary and ncruces/sqlite-vec adapter boundary suitable for the matrix; no RAG ingestion/chunking product.
- A reproducible `file:` URI builder with unit tests; no raw string concatenation.
- Evidence under `docs/gate2-evidence/sqlite-vector/` and updated ADR-0002.

**Required tests:**

| ID | Test | Required result |
|---|---|---|
| A01 | Open multiple simultaneous pooled connections; run `vec_version()` and probe `vec0` on every connection | Every connection succeeds |
| A02 | Create vector table on connection A; insert/query from connection B | Cross-connection use succeeds |
| A03 | Concurrent vector inserts across pooled connections | No missing-module, locking, corruption, or lost-row errors |
| A04 | Concurrent KNN queries with tenant predicate inside SQL | Correct tenant-filtered results; no cross-tenant rows |
| A05 | Pool churn: force new connections via idle/lifetime limits and repeated load | New connections retain vector module and required PRAGMAs |
| A06 | Per-connection PRAGMAs (`foreign_keys=1`, `journal_mode=wal`, `busy_timeout`) on both `data.db` and `auxiliary.db` | Verified on every relevant connection, not one diagnostic connection |
| A07 | Restart/reopen after vector writes | Vector table/index and PocketBase data remain queryable; migrations do not re-run |
| A08 | PocketBase backup (`VACUUM INTO`/archive) and restore into a fresh data directory | Restored vectors queryable; both PocketBase DBs consistent |
| A09 | Migration rollback and re-apply with the exact shipping driver config | Clean rollback/re-apply and restore |
| A10 | PocketBase realtime/SSE under concurrent write load | Subscribers receive changes; no locks/errors or dropped state |
| A11 | PocketBase auth flows with ncruces | Auth flows work for both DB handles; test-only route/app setup is clearly marked |
| A12 | Crash recovery with `SIGKILL` during writes and WAL checkpoint behavior | No corruption; recovery matches committed state; no silent loss |
| A13 | Database URI handling: build `file:` DSNs for spaces, `#`, `?`, `%`, unicode, relative/absolute paths, Windows drive paths, and UNC paths | Correct escaping/unit tests across path forms; Windows behavior verified natively where CI permits or explicitly documented as unverified runtime |
| A14 | CGO-free cross-builds for supported targets; native runtime on Linux/amd64; document non-native runtime limits | Builds pass; native runtime tests pass |
| A15 | Benchmark same-DB vs separate `vectors.db` retrieval latency and ingestion throughput | Recorded as non-blocking decision evidence |

**Decision rule (hard):**

- **All A01–A14 pass:** approve same-DB ncruces + sqlite-vec as eligible for production in ADR-0002, recording exact DSN/PRAGMA/config, module pins, and any caveats. Production wiring still awaits Gate 3 approval.
- **Any required test fails or is unreliable:** retain PocketBase's default pure-Go driver (`modernc.org/sqlite`) and use a separate local `vectors.db` (ncruces + sqlite-vec behind `VectorStore`), with tenant filtering inside vector queries.

**Acceptance/evidence:** raw matrix output, command transcript, environment file, ADR-0002 final production decision, dependency guard updated to enforce exact pins, all quality gates green. Stop for review after the decision; do not switch the default driver in the same PR.

---

## G2-2 — ADK session persistence and recovery (P2)

**Goal:** Prove ADK Go `v2.11.0` sessions persist and recover safely on a dedicated `adk_sessions.db` through a narrow factory/interface while Agenrail's run/step ledger remains authoritative.

**Isolated scope:**

- `internal/sessions` (or equivalent) interface + factory over `session/database` with `glebarez/sqlite v1.11.0` + `gorm.io/gorm v1.31.2` on `adk_sessions.db`.
- No GORM/ADK session implementation leak into application services.
- Minimal prototype run/session linkage records needed to test recovery; do not build the full Gate 3 runtime.
- Retention/cleanup policy implementation and tests.
- Evidence under `docs/gate2-evidence/adk-sessions/`; update ADR-0003 with findings.

**Required tests:**

| ID | Test | Required result |
|---|---|---|
| B01 | Run a deterministic fake-model ADK turn with a custom tool; close/reopen process or service | Session/events reopen intact; agent_runs/tool_steps linkage resolves |
| B02 | Interrupt an existing run mid-turn (crash/detach), restart, and reload session | Existing session is recovered, not auto-recreated as fresh; run state reconciles before any retry |
| B03 | ADK session exists with no corresponding Agenrail run | Detected inconsistency; quarantine/flag; no silent tool execution |
| B04 | Agenrail run exists but ADK session is missing or corrupt | Runtime context marked unavailable; controlled recovery; no silent new session |
| B05 | Crash during tool execution and with pending/approved approval markers (minimal prototype seam; full state machine in G2-3) | No blind re-dispatch; durable approval remains available; unknown outcomes route to reconciliation |
| B06 | Session DB unavailable/corrupt/locked on startup | Fail closed; no in-memory fallback in production path |
| B07 | Secret sanitization with sentinel secret values | Sentinel never appears in ADK events, session state, prompts, persisted tool arguments, or logs |
| B08 | Retention/cleanup by age/size policy | Deletes only eligible completed sessions; preserves active runs, pending approvals, executing/`uncertain` operations; boundary tests |
| B09 | Backup/restore of `adk_sessions.db` alongside run ledger | Consistent snapshot; restored session maps to run; no orphan execution authority |
| B10 | Concurrent session access/append and cleanup race | Safe with SQLite/WAL; no lost events for active runs |

**Acceptance/evidence:** pinned dependencies added only in this task under Gate 2 dependency guard; tests and crash fixture are reproducible; ADR-0003 recovery/retention outcomes documented; Gate 1 gates plus race tests green. Stop for review.

---

## G2-3 — POC 3: unified execution and durable approvals (P3, central milestone)

**Goal:** Build a deliberately small end-to-end prototype proving an ADK agent tool request can be governed, paused for approval, restarted, approved, resumed, and reconciled without duplicate provider side effects or tenant confusion.

**Prototype scope (not production):**

- One shared `ToolExecutionService` seam used by both the ADK tool wrapper and a minimal prototype external HTTP handler (test/prototype-only; not mounted on production `serve`).
- One minimal server-derived token→tenant seam. Agent-supplied `client_id` never selects tenant. Full adversarial matrix is G2-4.
- Minimal durable schema/tables for prototype: run, tool step, pending approval, idempotency/claim record, audit event, sanitized result/pending execution status. Keep migrations versioned and minimal; carry forward or replace explicitly in Gate 3.
- One low-risk mock connector (allowed), one sensitive mock connector (requires approval), one denied tool; all provider calls recorded in-process/test log with idempotency keys.
- Minimal policy/secret-version/budget test providers behind interfaces (not production vault/policy/budget engines). Mock "provider" side effects must be observable and deterministic.
- No real credentials, network calls, or production approval UI.
- Evidence under `docs/gate2-evidence/poc3/`; update ADR-0004 and relevant ADRs with findings.

**Required tests:**

| ID | Test | Required result |
|---|---|---|
| C01 | ADK agent requests low-risk tool; tenant derived from token/run context | Tool executes once; run/step/audit records persisted; result returned; agent input cannot change tenant |
| C02 | ADK agent requests sensitive tool requiring approval | Durable pending approval created; provider call count is 0; agent receives pending execution ID; survives restart |
| C03 | Owner approves, rejects, or expiry occurs | Approve → revalidate → atomic claim → execute exactly once → result available to agent; reject/expire → zero provider calls |
| C04 | Duplicate request, replay, concurrent approve/execute, approve-vs-reject race | At most one provider dispatch; losers rejected/redirected idempotently; no illegal state transition |
| C05 | Canonical digest determinism | Same semantic payload yields identical SHA-256 digest across key orders, float/int representations, null/absence rules, UTF-8; canonicalization version stored; covers client, tool+version, canonical args, secret slot+version, policy version, execution params |
| C06 | Mutation after approval | Changing any covered field (args, tool version, policy version, secret version, client, execution params) changes digest and invalidates approval; no provider call |
| C07 | Immediate pre-dispatch revalidation | Token/client state, tool/connector version, schema, policy version, budget reservation state, secret version/status, approval expiry/state, digest all checked; mutating any one blocks dispatch |
| C08 | No database write transaction held during provider call | Provider blocks on a channel while a concurrent DB write on another connection commits; no lock starvation/transaction leak |
| C09 | Crash/fault matrix (deterministic fault points plus at least one real `SIGKILL` subprocess recovery test) | Each window behaves as follows: before approval → no provider call; pending → durable and approvable after restart; after approval before claim → no duplicate; after claim before provider → recover safely without double side effect; during provider after side effect before commit → `uncertain`, never blind retry; after provider response before commit → `uncertain` + reconciliation; after commit before agent delivery → replay returns stored result, no re-dispatch |
| C10 | Provider idempotency and reconciliation | Idempotency key passed where supported; repeated dispatch with same key causes one mock side effect; ambiguous provider outcome becomes `uncertain`; reconciliation resolves `succeeded`/`failed` from provider status where available |
| C11 | External request parity | Minimal prototype external handler authenticates token and calls the same `ToolExecutionService`; identical policy/approval/ledger/idempotency behavior; no second policy engine |
| C12 | Ledger authority vs ADK events | Appending/deleting/corrupting ADK session events cannot bypass policy, approval, or execution ledger; `agent_runs`/`tool_steps`/`audit_events` remain authoritative |
| C13 | Sanitized records and failure surfaces | Approval preview, results, errors, audit, logs contain no secret sentinels or raw credentials; provider payload previews sanitized |
| C14 | State machine invariants | Illegal transitions rejected; denied/rejected/expired never dispatch; terminal `succeeded`/`failed` not re-executed; `uncertain` requires reconciliation; concurrent tests cover all transitions |
| C15 | Provider timeout/transport ambiguity (prototype-level) | Timeout/ambiguous transport → `uncertain` or explicit reconciled outcome, never blind retry; deterministic provider error may become `failed` with sanitized error |

**Explicit non-claim:** tests prove durable internal state transitions, idempotent dispatch where the mock/provider supports it, and explicit reconciliation for ambiguous outcomes. They do not prove universal exactly-once external side effects.

**Acceptance/evidence:** ADK native tool and prototype external path both exercise the same service; all C tests pass under `-race`; crash tests reproducible from scripts; ADR-0004 status updated with observed protocol/schema; no production gateway/UI/secrets added; Gate 1 gates green. Stop for review.

---

## G2-4 — Tenant identity, authorization, and remaining POC 1/2 proof (P4)

**Goal:** Harden the POC 3 tenant seam into an adversarial security proof and close the remaining POC 1/2 checks required by Gate 2.

**Isolated scope:**

- Reuse the single token→`TenantContext` seam from G2-3; authorization helpers/repositories require trusted tenant context.
- Minimal token lifecycle test fixture (issuance/hash/expiry/revocation/scope are real enough to test verification; no production owner UI or vault).
- Minimal resource fixtures for records, files metadata, sessions, approvals, runs, vector results, and realtime channels. Do not build production file storage/RAG/UI.
- Owner bootstrap shape, collection hooks, realtime authorization, and local-only ADK Web launcher tests.
- Evidence under `docs/gate2-evidence/tenant-security/`; update architecture validation/ADRs.

**Required tests:**

| ID | Test | Required result |
|---|---|---|
| D01 | Token verification failures | Invalid/malformed/unknown tokens, expired tokens, revoked tokens, wrong-scope tokens all rejected; no partial execution |
| D02 | Tenant selection injection | `client_id` in body, query, headers, or ADK tool arguments cannot override resolved tenant; rejected or ignored in favor of server identity |
| D03 | Cross-client resource access | Client A cannot read/write/delete Client B's records, file metadata/files, runs, steps, approvals, audit records, sessions |
| D04 | Session ownership | Stored session maps to one tenant/run; lookup from another client or mismatched run fails closed |
| D05 | Vector tenant filtering | Tenant predicate enforced inside the vector query; crafted filters, embedding similarity, or known chunk IDs cannot retrieve another tenant's rows |
| D06 | Repository/query-level enforcement | Direct repository/service calls without trusted tenant context fail; isolation is not implemented only in HTTP/UI handlers |
| D07 | Approval binding | Post-approval modification of payload/policy/secret/tool/client invalidates digest and execution (extend C05/C06 against repository-level tampering) |
| D08 | Pre-dispatch state revalidation | Policy, budget reservation, token, client, and secret state/version changes block dispatch immediately before provider call (extend C07) |
| D09 | Realtime/SSE authorization | Only owner-authorized, correct-tenant subscribers receive events; cross-client subscription and event leakage denied |
| D10 | Owner bootstrap and hooks | One-time race-safe owner bootstrap shape; collection hooks enforce ownership/validations; concurrent bootstrap test |
| D11 | Local ADK Web launcher | Binds loopback by default; not mounted by production `serve`; absence/loopback address test documented |
| D12 | Product-shape migration/rollback | Clean data directory migration + rollback/reapply for Gate 2 prototype tables; default driver behavior preserved if ADR-0002 chose fallback |
| D13 | Secret-leak sweep | Sentinel secret/token values never appear in logs, errors, API responses, approval previews, audit, session events, or vector records |
| D14 | Gate 2 dependency/cross-build guard | `scripts/check-dependencies.sh gate2` passes with exact pins; ncruces exact version enforced if sqlite-vec present; CGO-free cross-builds pass |

**Acceptance/evidence:** adversarial suite runs automatically under `go test ./...` and `-race` (or clearly documented integration targets also run by CI); repository-level isolation proven with negative tests; remaining POC 1/2 checks documented with results and gaps; Gate 1 gates green. Stop for review.

---

## G2-5 — Gate 2 exit review (P5)

**Goal:** Produce the evidence-backed Gate 2 decision and either authorize Gate 3 or record why it remains blocked.

**Required deliverables:**

1. `docs/gate2-evidence/README.md` indexing every task, exact commands, environment, exit codes, raw outputs, and reproduction steps.
2. ADR updates with actual evidence:
   - **ADR-0002:** final production driver decision (same-DB ncruces or default driver + separate `vectors.db`), exact config/DSN/PRAGMA, remaining limitations, evidence links; remove provisional language if same-DB approved.
   - **ADR-0003:** accepted session factory/interface, recovery behavior, sanitization, retention/cleanup policy, backup coverage, evidence links.
   - **ADR-0004:** verified state machine, canonicalization version/digest fields, idempotency/claim semantics, revalidation order, crash/`uncertain` reconciliation behavior, explicit non-claims, evidence links.
3. `docs/architecture-validation.md` checklist updated with pass/fail and links, including non-native runtime limits and any untested Windows runtime behavior.
4. `docs/implementation-plan.md`, `docs/DECISIONS.md`, `TODO.md`, and `CHANGELOG.md` updated with Gate 2 state.
5. Final Gate 2 exit checklist:

- [ ] SQLite/vector-store final decision recorded (all A tests or fallback selected)
- [ ] ADK session persistence, mismatch detection, recovery, sanitization, retention, backup proven
- [ ] POC 3 allowed/approval/deny paths proven end-to-end through one execution service
- [ ] Durable approval state machine + resume survives restart
- [ ] Duplicate/replay/concurrent attempts rejected or reconciled safely
- [ ] Crash windows tested, including `uncertain` reconciliation; no blind retry
- [ ] Tenant identity server-derived; adversarial cross-client/token/vector/realtime tests pass
- [ ] Policy/budget/token/client/secret revalidation demonstrated before dispatch
- [ ] Remaining POC 1/2 checks resolved or explicitly documented as limitations
- [ ] Exact pins, dependency guard, quality gates, CGO-free cross-builds, and evidence package complete
- [ ] Limitations explicitly documented; no real provider execution or production secret handling added

**Exit rule:** Gate 2 is complete only when every unchecked item above has evidence. Gate 3 remains blocked until a human reviews the evidence and explicitly authorizes Gate 3. This plan authorizes no Gate 3 implementation.

## 5. Suggested PR and commit sequence

1. `feat/gate2a-sqlite-vector-matrix` — G2-1 tests, evidence, ADR-0002 decision.
2. `feat/gate2b-adk-session-recovery` — G2-2 session factory/recovery evidence, ADR-0003 update.
3. `feat/gate2c-poc3-execution-approvals` — G2-3 prototype/state machine/crash evidence, ADR-0004 update.
4. `feat/gate2d-tenant-security-proof` — G2-4 adversarial isolation and remaining POC 1/2 checks.
5. `docs/gate2-exit-review` — G2-5 evidence index, ADR/validation/plan updates, authorization request.

Each PR must state which checklist IDs it closes, show raw local gate output, and must not modify unrelated PocketBase fork code or production surfaces.
