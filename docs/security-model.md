# Security model

> **Current status:** Gate 1 exposes only `/health`, `/api/agenrail/v1/version`, and the embedded placeholder; PocketBase admin/installer/default API routes are not mounted. Tenant isolation, secret storage, gateway, and approval enforcement below are Gate 2–5 targets and are not implemented yet. Gate 2 adversarial proofs are planned in [gate2-execution-plan.md](gate2-execution-plan.md).

This document states the intended security invariants. It is not a certification or a claim that unimplemented code already enforces them.

## Threat model

Agenrail is intended to protect client data from accidental cross-client access, leaked application database files, compromised or over-privileged agent tokens, unsafe tool arguments, and unreviewed agent side effects.

It does not claim to protect against a fully compromised host, malicious root administrator, compromised application binary, or provider-side breach.

## Tenant isolation

- Every client-owned record has a non-null `client_id`.
- Tenant identity is derived from a validated token or owner-authorized client context.
- Agent-supplied `client_id` values are ignored for authorization.
- Repository methods require tenant context for client-owned reads and writes.
- File downloads re-check client ownership at request time.
- Vector queries include the client filter in the query itself.
- Realtime subscriptions are authorized server-side.
- Cross-tenant isolation tests are release-blocking.

## Credential storage

The intended design uses envelope encryption:

- A 32-byte KEK is supplied through `AGENRAIL_MASTER_KEY` or generated during bootstrap.
- A unique random 32-byte DEK encrypts each secret using AES-256-GCM.
- The DEK is wrapped by the KEK.
- A versioned AAD value binds each secret ciphertext and wrapped key to its client and record identity.
- Nonces, key versions, and AAD versions are stored explicitly.

The generated master key must be written atomically with restrictive permissions and backed up outside the application data directory. Loss of the KEK can make stored secrets unrecoverable.

### Limit of local master-key protection

If the KEK is stored on the same host as the encrypted database, encryption primarily protects against database-only disclosure. It is not protection against complete filesystem or host compromise. Deployments needing stronger separation should supply the key from an external secret manager or protected environment.

Go cannot guarantee that every copy of a plaintext secret is erased from memory. The implementation must minimize plaintext lifetime, avoid unnecessary string copies, never log credentials, and make best-effort buffer clearing without claiming guaranteed memory zeroization.

## Gateway and connector security

- Do not implement an arbitrary URL or unrestricted HTTP proxy.
- Each connector declares allowed upstream origins, endpoint paths, HTTP methods, required secret slots, argument schemas, response filters, timeouts, and risk classification.
- Reject redirects unless a connector explicitly and safely supports them.
- Resolve DNS and validate outbound destinations to mitigate SSRF and DNS rebinding.
- Block loopback, link-local, private, metadata-service, and otherwise disallowed destinations by default.
- Bound request/response sizes, concurrency, and execution time.
- Never return raw provider credentials to agents.

## Approval integrity

Approval records are durable application records in Agenrail's database. They are bound by a deterministic canonical serialization and SHA-256 (or stronger) digest covering client identity, tool/connector identity and version, canonicalized arguments, relevant secret slot identity and version, policy version, and execution parameters that can change the effect. The canonicalization version is stored with the digest. Any covered field change after approval invalidates the approval and requires a new one.

The execution state machine explicitly includes `uncertain`: outcomes after a crash or ambiguous provider response are reconciled, never blindly retried. Execution uses a durable idempotency key, atomic claim, provider idempotency/reconciliation where supported, and revalidation of token/client state, tool version, schema, policy version, budget reservation, secret version/status, approval expiry/state, and payload digest immediately before the provider call. No database write transaction may remain open while waiting for approval or calling an external provider. Exactly-once side effects are not promised universally; the realistic guarantee is exactly-once for Agenrail's own state transitions, at-most-once dispatch where the provider supports it, and explicit reconciliation otherwise.

Expired, rejected, revoked, or already-consumed approvals cannot execute. ADK's experimental confirmation behavior must not be the sole durable approval mechanism.

## Spend enforcement

Reserve estimated spend transactionally before execution where a reliable estimate exists. Reconcile actual usage after execution. A hard cap is only enforceable when the connector/provider provides a reliable preflight estimate or usage measurement. Unmetered actions must be labelled honestly and may be denied or require approval by policy.

## Audit and logging

- Do not log secret values, bearer tokens, authorization headers, or raw sensitive payloads.
- Store sanitized inputs and outputs with explicit retention boundaries.
- Record token issuance/revocation, secret rotation, policy changes, approvals, exports, and purge actions.
- Protect audit records from ordinary client-facing mutation paths.

## Offboarding and backups

Deleting a live wrapped DEK does not delete old copies in historical backups. Export excludes plaintext secrets. Purge revokes tokens and intake links, removes live client data and wrapped DEKs, and follows a documented backup retention policy. Do not claim immediate irreversible cryptographic erasure unless backup-key destruction and retention controls actually provide it.

## Release gates

- Cross-tenant tests pass for API, repository, files, vectors, realtime, and background jobs.
- Secret values do not appear in logs or persisted agent events.
- SSRF and connector allowlist tests pass.
- Approval payload-substitution and replay tests pass.
- Backup restore works with the correct KEK and fails clearly without it.
