# G2-3 — POC 3 unified execution and durable approvals evidence

_Date: 2026-12-31_
_Baseline: G2-2 branch `feat/gate2b-adk-session-recovery` (`0454eb2`, PR #4 open)_
_Branch: `feat/gate2c-poc3-execution-approvals` (stacked on G2-2)_
_Scope: prototype `internal/execution` service + mock providers/connectors only. No real credentials, providers, network calls, production gateway routes, or approval UI. The prototype HTTP handler is not mounted on production routes._

## 1. Environment and configuration

- Environment capture: [environment.txt](environment.txt)
- Go `1.27.5`; pins unchanged from G2-1/G2-2 (`scripts/check-dependencies.sh gate2` green): PocketBase `v0.40.6`, ADK `v2.11.0`, glebarez/sqlite `v1.11.0`, GORM `v1.31.2`, ncruces `v0.19.0`, sqlite-vec `v0.1.7-alpha.2` ([module-versions.txt](module-versions.txt)).
- Storage: prototype SQLite tables (`agent_runs_proto`, `tool_steps_proto`, `pending_approvals_proto`, append-only `audit_events_proto`) via glebarez/GORM on one serialized connection (WAL + busy timeout). Gate 3 promotes/replaces this schema explicitly.
- One shared `ToolExecutionService` (`internal/execution.Service.ExecuteTool`) for the ADK tool wrapper (C01) and the prototype external HTTP handler (C11). Tenant identity comes only from the server-side `TenantContext`; agent-supplied `client_id` is ignored.
- Canonical digest `canonical/v1`: SHA-256 over length-prefixed tenant, tool+version, connector, canonical args, secret slot+version, policy version, and exec params. Null ≡ absent (objects), integral numbers normalized, sorted keys, exact UTF-8.

## 2. Reproduction

```sh
docs/gate2-evidence/poc3/capture.sh
```

Records every command and exit status in [commands.txt](commands.txt); all exited `0`.

- Matrix tests (verbose): [matrix-output.txt](matrix-output.txt) — 21 test functions (64 pass lines incl. subtests), 0 failing, 1 skip (crash helper in-process; exercised as a SIGKILL subprocess by C09).
- Formatting/vet/module/guard: [formatting.txt](formatting.txt), [vet.txt](vet.txt), [module-verify.txt](module-verify.txt), [dependency-guard.txt](dependency-guard.txt), [module-versions.txt](module-versions.txt).
- Unit + race: [unit-tests.txt](unit-tests.txt), [race-tests.txt](race-tests.txt).
- Frontend: [frontend-check.txt](frontend-check.txt), [frontend-build.txt](frontend-build.txt), [frontend-dist-diff.txt](frontend-dist-diff.txt) (empty diff).
- Cross-builds: [cross-build.txt](cross-build.txt) (compile-only for non-Linux).

## 3. Results

| ID | Test(s) | Result | Notes |
|---|---|---|---|
| C01 | `TestC01ADKToolExecutesOnceUnderServerTenant` | PASS | ADK agent → `low_echo` wrapper → same service; forged `client_id=tenant-b` in args ignored; step stored under tenant-a; executes once; run/tool/audit recorded. |
| C02 | `TestC02SensitiveCreatesDurablePendingApproval` | PASS | Sensitive tool → durable `waiting_approval` + approval ID, 0 provider calls; survives reopen; approvable after restart. |
| C03 | `TestC03ApproveRejectExpirePaths` | PASS | Approve (no dispatch alone) → dispatch executes once, replay idempotent; reject → dispatch refused, 0 calls; expiry (injected clock) → step `expired`, dispatch refused, 0 calls. |
| C04 | `TestC04ConcurrentDispatchAtMostOnce`, `TestC04ApproveVsRejectRaceSingleDecision` | PASS | 10 concurrent dispatches → exactly 1 provider call; 8 concurrent duplicate requests → 1 step/1 call; approve-vs-reject ×10 trials → exactly one winner, consistent terminal outcome. |
| C05 | `TestC05CanonicalizeDeterminism`, `TestC05DigestCoversAllExecutionFields` | PASS | Key order, int/float/JSON-number, null-vs-absent, nested reorder, unicode stability; array order/content sensitivity; digest changes for every covered field; NaN/invalid-UTF8 rejected. |
| C06 | `TestC06MutationAfterApprovalInvalidates` | PASS | Ledger args tamper, tool-version bump, policy-version bump, secret-version bump, exec-param change ⇒ `ErrDigestMismatch`, approval invalidated, dispatch refused, 0 calls. |
| C07 | `TestC07PreDispatchRevalidationBlocks` | PASS | Post-approval policy flip to deny, budget exhaustion, secret revocation, tool deregistration, wrong-tenant actor, empty tenant context, approval expiry, schema change ⇒ dispatch blocked, 0 calls (rightful owner unaffected). |
| C08 | `TestC08NoTransactionHeldDuringProviderCall` | PASS | Provider blocked mid-call while a separate connection inserts+commits an audit row within the timeout; dispatch then completes `succeeded`. |
| C09 | `TestC09CrashFaultMatrix`, `TestC09SIGKILLPendingApprovalSurvives` | PASS | Fault-hook windows: after pending persisted, after approval, after claim (→ reconcile-to-uncertain → same-key redispatch, 1 side effect), after provider success before record (adopted via status, 1 call), after ambiguous response before record, after record (replay stored result). Real SIGKILL subprocess: pending approval survives, approve+dispatch after restart = 1 call. |
| C10 | `TestC10AmbiguousTimeoutReconcilesWithoutDuplicate`, `TestC10UnknownOutcomeStaysUncertainThenSameKeyRedispatchDedupes` | PASS | Ambiguous-after-side-effect → `uncertain`, dispatch refused, reconcile from provider status → `succeeded`, still 1 call. Unknown → stays `uncertain`; same-key redispatch dedupes to exactly 1 side effect. |
| C11 | `TestC11ExternalHandlerParity` | PASS | Prototype HTTP handler: no/bad token ⇒ 401; token-a + forged `client_id=tenant-b` executes under tenant-a; sensitive via HTTP reaches the same approve+dispatch path with 1 call. |
| C12 | `TestC12LedgerAuthorityOverADKEvents` | PASS | Forged ADK event claiming success + full ADK session deletion leave ledger outcome/step untouched; replay returns the stored ledger result with no new dispatch. |
| C13 | `TestC13SanitizedSurfaces` | PASS | Sentinel in request args rejected (`ErrSecretMaterial`, clean error, 0 calls); leaky provider result redacted in outcome/step/audit and absent from the DB file after close. |
| C14 | `TestC14StateMachineInvariants` | PASS | Denied terminal/refused; waiting cannot dispatch; second decision loses (`ErrAlreadyDecided`); succeeded replays idempotently with no extra calls; uncertain refuses dispatch pending reconciliation. |
| C15 | `TestC15DeterministicErrorBecomesFailedSanitized`, `TestC15ContextTimeoutBecomesUncertain` | PASS | Deterministic provider error → sanitized `failed`, replay without new calls; context-deadline timeout → `uncertain` recorded durably despite caller cancellation (`context.WithoutCancel` recording). |

## 4. Explicit non-claim

These tests prove durable internal state transitions, at-most-once dispatch where the (mock) provider dedupes by idempotency key, and explicit reconciliation for ambiguous outcomes. They do **not** prove universal exactly-once external side effects, and Gate 2 makes no such claim.

## 5. Limitations / caveats

- Fakes behind interfaces: policy/secret/budget/token providers and the mock connector are deterministic test doubles; production vault/policy/ledger/connectors are Gate 3.
- Prototype schema (`*_proto` tables, single serialized connection) is replaced/promoted explicitly in Gate 3; budget reservation is in-memory, not the spend ledger.
- The prototype HTTP handler is test-only and not mounted on `internal/app` routes; ADK confirmation APIs are intentionally unused (explicit operation-result resume contract instead).
- `Approve` does not dispatch and `Dispatch` does not decide — the two-step resume is deliberate so the after-approval-before-claim window is auditable (C09).
- Non-native runtimes are compile-only (same caveat as G2-1/G2-2).

## 6. Decision

All C01–C15 criteria pass under unit and `-race` runs. ADR-0004 is accepted with the verified state machine, canonical digest, idempotency/claim semantics, revalidation order, and crash/`uncertain` behavior recorded above. Gate 3 remains blocked pending G2-4 and the G2-5 exit review.

Raw evidence: [environment.txt](environment.txt) · [commands.txt](commands.txt) · [matrix-output.txt](matrix-output.txt) · [unit-tests.txt](unit-tests.txt) · [race-tests.txt](race-tests.txt) · [dependency-guard.txt](dependency-guard.txt) · [module-versions.txt](module-versions.txt) · [cross-build.txt](cross-build.txt) · [capture.sh](capture.sh)
