# ADR-0004 — Durable approval contract independent of ADK confirmation

**Status:** Accepted (2026-12-31) — POC 3 contract proved on the stacked `feat/gate2c-poc3-execution-approvals` branch (pending merge); production gateway/UI wiring awaits Gate 3.
**Phase 0 review:** approved with canonical digest, state machine, idempotency, and reconciliation contract.
**G2-3 evidence:** [docs/gate2-evidence/poc3/summary.md](../gate2-evidence/poc3/summary.md)

## Context

ADK v2.11.0 exposes `functiontool.Config.IsLongRunning`, `LongRunningToolIDs`, and `tool/toolconfirmation`. Those are runtime mechanisms; Agenrail requires approval state to survive restarts and to work for external agents too. POC 3 therefore implements an explicit operation-result contract instead of relying on ADK confirmation APIs: a sensitive request returns durable `waiting_approval` with step/approval IDs; after an owner decision, dispatch resumes execution; the agent retrieves the stored result by idempotent replay. ADK confirmation APIs are not used for business-critical approvals.

## Decision (verified by G2-3)

### Authority and shared seam

- The Agenrail DB records (`tool_steps_proto`, `pending_approvals_proto`, `agent_runs_proto`, append-only `audit_events_proto` — prototype table names in `internal/execution`) are the sole source of truth.
- ADK-native tools and external HTTP requests use the same `ToolExecutionService.ExecuteTool`. The prototype HTTP handler (`Service.PrototypeHandler`, test-only, not mounted on production routes) authenticates via the token verifier and calls the identical path.
- Tenant identity is server-derived (`TenantContext` from the verifier). Agent-supplied `client_id` (in args, body, or tool arguments) is ignored by construction; cross-tenant step reads are indistinguishable from missing steps.

### Canonical approval binding (canonical/v1)

Digest = SHA-256 hex over length-prefixed fields: canonicalization version, tenant ID, tool name + version, connector ID, canonicalized args, secret slot + version, policy version, execution params (`timeout_ms`, `max_response_bytes`).

Canonical JSON rules: sorted object keys; explicit null members dropped (null ≡ absent, objects only); numbers normalized (1 ≡ 1.0 ≡ "1.0"); strings over exact UTF-8 bytes (invalid UTF-8 rejected); arrays keep order; no whitespace. Same semantic payload ⇒ identical digest across key order and int/float spelling (C05). Changing any covered field after approval — args, tool/connector version, secret version, policy version/outcome, exec params — mismatches the recomputed digest and invalidates the approval (C06).

### Execution state machine and guarantees

`requested → waiting_approval → approved → executing → succeeded | failed | uncertain`, with `denied` at request time, `rejected`/`expired` from `waiting_approval`, and `uncertain → succeeded/failed` only via reconciliation (or same-key redispatch). Verified invariants (C14): denied/rejected/expired never dispatch; terminal `succeeded` replays idempotently; terminal `failed` refuses dispatch; illegal/duplicate transitions are rejected or redirected idempotently.

Mechanisms proved:

- Durable idempotency key scoped by tenant (`(tenant_id, idempotency_key)` unique). Reused key + different payload ⇒ conflict; same payload ⇒ stored outcome replayed with no new dispatch (C04, C09).
- Atomic claim: conditional `approved → executing` update; exactly one of N concurrent dispatches calls the provider (C04). Approve-vs-reject races have exactly one winner (C04).
- Provider-side dedupe by the same key in the mock connector; redispatch after unknown outcomes reuses the key, so side effects stay ≤ 1 (C10).
- `uncertain` for ambiguous outcomes (timeout-after-accept, no-side-effect timeout, context deadline); never blind retry. `Reconcile` resolves from provider status (`succeeded`/`failed`/`unknown`); unknown stays `uncertain` (C10, C15). Deterministic provider errors become `failed` with sanitized errors (C15).
- Pre-dispatch revalidation (C07): expiry, tool registration/version, secret existence/status/version, policy version+outcome, frozen schema, request secret scan — then claim, budget reserve/check, fresh secret lookup — all before the provider call. Post-approval changes to any of these block dispatch with zero provider calls.
- No DB transaction is held during approval waiting or the provider call (C08: a separate connection writes and commits while a blocked provider call is in flight). Outcome recording runs on `context.WithoutCancel` so a caller deadline cannot lose an ambiguous outcome (C15).
- Crash windows (C09): fault-hook panics at after-request-persisted, after-approval, after-claim, after-provider-before-record (success and ambiguous), and after-record, plus a real SIGKILL subprocess holding a pending approval. Every window recovers with ≤1 side effect: pending survives and executes once after restart; stuck `executing` reconciles via provider status to `succeeded`/`uncertain`; recorded successes replay stored results.
- Ledger authority (C12): forging/deleting ADK session events cannot change ledger outcomes or trigger dispatch; `agent_runs/tool_steps/audit` remain authoritative.
- Sanitization (C13): secrets/Bearer tokens are rejected in requests and redacted from results, errors, and audit details; the sentinel never reaches the DB file.
- ADK parity (C01): the ADK tool wrapper executes through the same service under the server-derived tenant despite a forged `client_id` argument.

### Explicit non-claims

POC 3 proves exactly-once *within Agenrail's own state transitions*, at-most-once dispatch where the provider dedupes by key, and explicit reconciliation for ambiguous outcomes. It does **not** prove universal exactly-once external side effects, and no such claim is made anywhere in Gate 2.

## Prototype limitations (Gate 3 replacements)

- Policy/secret/budget/token providers are deterministic fakes behind interfaces; the budget reservation is in-memory, not the spend ledger.
- The execution store uses one serialized SQLite connection (prototype simplification, like `internal/sessions`); table names carry `_proto` until Gate 3 promotes the schema.
- The mock connector dedupes in-process; real connectors must honor provider idempotency keys and status lookups.
- `StaticTokenVerifier` is a fixture map; token lifecycle/expiry/revocation/scope hardening is G2-4/Gate 3.
- The prototype HTTP handler is not mounted on `internal/app` routes.

## Evidence

- G2-3 matrix evidence: [../gate2-evidence/poc3/summary.md](../gate2-evidence/poc3/summary.md)
- `../architecture-validation.md` §5
- Dependency guard `scripts/check-dependencies.sh gate2` (unchanged pins in this task: ADK `v2.11.0`, glebarez `v1.11.0`, GORM `v1.31.2`, ncruces `v0.19.0`, sqlite-vec `v0.1.7-alpha.2`)
