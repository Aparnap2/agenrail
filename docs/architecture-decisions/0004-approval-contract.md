# ADR-0004 — Durable approval contract independent of ADK confirmation

**Status:** Accepted with conditions; implementation blocked on Gate 2 / POC 3 (2026-12-31)
**Phase 0 review:** approved with a stronger canonical digest, state machine, idempotency, and reconciliation contract.

## Context

ADK v2.11.0 exposes `functiontool.Config.IsLongRunning`, `LongRunningToolIDs` on emitted events, and `tool/toolconfirmation` (`adk_request_confirmation`, `ErrConfirmationRequired`, `OriginalCallFrom`). These are runtime mechanisms; Agenrail requires approval state to survive restarts and to work for external agents too.

Approval is not the same as execution authorization at the moment the provider is called. Approval approves one specific operation under one specific policy context.

## Decision

### Authority

- The Agenrail `pending_approvals` record (sanitized preview, canonical payload digest, policy version, expiry, owner decision/identity/timestamp, single-use state) is the sole source of truth.
- Both native ADK tools and external REST agent requests use the shared `ToolExecutionService` to create/query approvals.
- POC 3 must determine whether ADK long-running/confirmation events can support the resume flow cleanly; otherwise implement an explicit operation-result second-turn/resume contract.
- Do not rely on experimental ADK confirmation APIs for business-critical approvals.

### Canonical approval binding

The canonical digest must cover all execution-relevant fields:

- Client identity.
- Tool/connector identity and version.
- Canonicalized arguments.
- Relevant secret slot identity and version.
- Policy version.
- Any execution parameters that can change the operation's effect.

Use a deterministic canonical serialization **before** hashing (for example, schema-ordered keys, normalized scalar types, explicit null/absence rules, UTF-8, no insignificant whitespace); do not hash arbitrary JSON encoding whose key order or representation may vary. Use SHA-256 or stronger for the digest and store the digest plus the canonicalization version.

If any covered field changes after approval—including policy version, secret version, or payload—execution is rejected and requires a new approval.

### Execution state machine

```text
requested -> waiting_approval -> approved -> executing -> succeeded
    |              |                |            |-------> failed
    |              |                |            |-------> uncertain
    |              |                |                        |
    |              |                |         reconciliation--+
    |              |                |              |--> succeeded / failed
    |              |                +--> rejected
    |              +-------------------> expired
    +--> allowed ----------------------> executing
    +--> denied (terminal, no provider call)
```

- `uncertain` is explicitly supported and is not treated as failure or success.
- Denied/rejected/expired approvals never call the provider.
- Approval replay and concurrent execution attempts are prevented by atomic state transitions and idempotency keys.

### Execution guarantees

Do not promise universal exactly-once provider side effects. The realistic guarantee is:

- **Exactly-once within Agenrail's own state transitions.**
- **At-most-once dispatch** where the provider supports idempotency.
- **Explicit reconciliation** for ambiguous external outcomes.

Required mechanisms:

1. Durable idempotency key per operation.
2. Atomic claim of an approved operation before dispatch.
3. Provider-side idempotency wherever supported.
4. Provider status lookup/reconciliation where available.
5. `uncertain` state when the outcome cannot be established; never blindly re-dispatch.

Immediately before the provider call, revalidate token/client state, tool/connector version, schema, policy version, budget reservation, secret version/status, approval expiry/state, and canonical payload digest. No database write transaction may remain open while waiting for approval or while calling an external provider.

### Required tests (Gate 2 / POC 3 and Gate 3)

- Agent cannot select or override its tenant.
- An allowed action executes once.
- An approval-required action persists pending and does **not** call the provider before approval.
- Rejected and expired approvals never execute.
- Approval replay/duplicate execution attempts do not execute twice.
- Two concurrent approval requests and two concurrent execution attempts are safe.
- Owner approval followed by a policy change is rejected on revalidation.
- Approval followed by secret rotation is rejected (or explicitly rebound per version) on revalidation.
- Payload modification after approval is rejected.
- Process restart preserves pending approvals.
- Crash after provider response but before database commit leads to `uncertain`/reconciliation, not blind retry.
- Both ADK-native and external agent requests pass through the same execution service.

## Consequences

- Approval state must be durable and auditable.
- Any schema change must include canonicalization versioning.
- POC 3 is a hard prerequisite for gateway/approval implementation.

## Evidence

- `../architecture-validation.md` §3.2, §5
- `../phase0-evidence/spikes/adk-spike/`
- `../phase0-evidence/outputs/adk-spike.txt`
