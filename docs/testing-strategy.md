# Agenrail testing strategy

_Status: adopted testing strategy (2026-12-31). Gate 1 checks remain the baseline; Gate 2 evidence is added incrementally in isolated PRs as described in [gate2-execution-plan.md](gate2-execution-plan.md)._

Agenrail's highest-risk failures are not ordinary UI bugs. They are cross-client data leakage, credential exposure, duplicate external actions, lost approvals, and incorrect recovery after crashes. Testing is therefore risk-based and organized around explicit release gates.

## 1. Properties tests must prove

1. A client cannot access another client's data or credentials.
2. Every governed tool execution passes through policy enforcement.
3. Approval survives restarts and cannot authorize altered arguments.
4. External side effects are not blindly repeated after ambiguous failures.
5. Backups, upgrades, and recovery preserve operational integrity.

## 2. Test layers

| Layer | Scope | Examples |
|---|---|---|
| Static and build checks | Formatting, vet, dependency pins, race detector, CGO-free cross-builds, secret scanning | `gofmt`, `go vet ./...`, `go mod verify`, dependency guard, `go test -race ./...` |
| Unit and property tests | Pure logic with no network | DSN builder, encryption, authorization, canonicalization, policy evaluation, state transitions, budget accounting |
| Integration tests | Real SQLite/PocketBase/repositories; external providers mocked at HTTP boundary | Migrations, connection-pool matrix, vector tenant filtering, durable approval persistence, crash recovery |
| E2E and operator workflows | Small, high-value critical journeys | Client isolation, approval lifecycle, install/upgrade, operator recovery |

Use real SQLite and real application repositories for integration tests. Mocks are appropriate for external providers, but must not replace tests of internal execution and persistence boundaries. No unit or integration test uses real customer credentials or live provider calls.

## 3. Subsystem test expectations

### A. Application bootstrap and platform (Gate 1 baseline)

| Test | Expected result |
|---|---|
| Clean database startup | Migrations apply successfully |
| Restart | No duplicate migrations or data loss |
| Migration rollback/reapply | Schema returns to a valid state |
| Graceful shutdown | Process exits cleanly |
| Invalid configuration | Clear error; no unsafe startup |
| Production routes | PocketBase installer/admin/default APIs remain inaccessible |
| Static frontend | SPA and assets load correctly |
| Cross-compilation | Supported OS/architecture targets build |
| Dependency guard | Unexpected version changes fail CI |

Additional hardening tests: concurrent startup against the same data directory, corrupted or partially initialized database, unwritable data directory, port already in use, missing/invalid embedded frontend assets.

### B. SQLite and vector store (Gate 2A — G2-1)

| Test | Expected result |
|---|---|
| Connection-pool registration | Every connection can use `sqlite-vec` |
| Pool churn | New connections retain the vector module and required PRAGMAs |
| Concurrent writes | No corruption or unexpected lock failures |
| Concurrent KNN queries | Correct tenant-filtered results under concurrent access |
| Restart | Vector tables and indexes remain usable |
| Backup and restore | Restored database supports vector operations |
| WAL recovery | Database recovers after process interruption |
| PRAGMA verification | Required settings are active on every relevant connection of both DBs |
| Migration rollback | App and vector schema remain consistent |
| Tenant filtering | Queries cannot return another client's vectors |

A pool test must create more connections than the configured pool size, force connection recycling via idle/lifetime limits, and verify `vec_version()` and KNN queries on each newly created connection. Approval must not rest solely on a successful single-connection test.

### C. ADK runtime and session persistence (Gate 2B — G2-2)

Test session creation and persistence, reopen after restart, interrupted runs, ADK-session-without-run and run-without-session mismatches, concurrent runs for different clients, retention/cleanup, secret sanitization, and backup/restore. Recovery must be explicit for every condition: an unrecoverable runtime context produces a controlled failure, never a silent fresh session.

### D. Agent gateway and tool execution (Gate 2C, then Gate 3)

Test the full pipeline: invalid/revoked tokens, unauthorized tools, forged client IDs, invalid arguments, policy deny/approval, insufficient budget, unknown connector endpoints, missing credentials, provider success, provider timeout, duplicate idempotency keys, and failed-execution audit records.

Connector-specific cases: wrong HTTP method, redirect to an unapproved domain, DNS resolution to private/internal ranges, oversized request/response, malformed provider response, rate limiting, and timeout/retry exhaustion. Endpoint restrictions are enforced by the gateway independently of agent behavior.

### E. Durable approval system (Gate 2C — G2-3)

```plaintext
requested
   |
   v
waiting_approval
   |
   +---- rejected
   |
   +---- expired
   |
   v
approved
   |
   v
executing
   |
   +---- succeeded
   +---- failed
   +---- uncertain
```

Required checks: approval survives restart; bound to the correct client; digest covers canonical arguments, connector/tool identity and version, secret slot/version, policy version, and execution-affecting parameters; changed arguments or policy invalidate approval; revoked token, expired approval, or concurrent claim cannot execute; duplicate requests do not duplicate provider calls; crash points reconcile honestly.

**Critical distinction:** test database state transitions and external provider effects separately. A successful database transaction does not prove an external operation happened exactly once. Never claim exactly-once external side effects; prove durable internal transitions, provider idempotency where supported, and explicit `uncertain` reconciliation.

### F. Secret vault and encryption (Gate 3)

Test unique per-secret DEKs, AES-256-GCM encryption, master-key wrapping, ciphertext authentication failure, AAD binding to client/secret record, wrong master key, key-version handling, rotation, revoked/expired secrets, and that plaintext never appears in logs, API responses, audit records, or ADK state. Verify master-key file permissions, atomic first-boot creation, and that a missing master key never silently replaces data encryption keys. Test backup restore with the correct and wrong master key.

### G. Tenant isolation (Gate 2D — release-blocking)

Create at least two clients with separate tokens, documents, secrets, runs, approvals, and vector records. For every client-owned resource, test read, create, update, delete, search, realtime subscription, file download, agent tool execution, and approval inspection using both valid and forged identifiers. Client A must not access or mutate Client B's data even with a known record ID.

Include negative tests for missing/null `client_id`, empty scopes, reused cross-client tokens, cross-tenant foreign-key references, search filters omitting tenant scope, and unauthorized realtime subscriptions. Isolation is enforced at repository/query level, not only in HTTP/UI handlers.

### H. Spend ledger and budgets (Gate 3)

Test reserve-before-execute, concurrent budget overspend prevention, reservation release on safe pre-execution failure, reconciliation against actual provider cost, explicit unmetered operations, rejection when budget policy requires it, duplicate webhook/provider events, and cached `spend_used` matching the authoritative ledger after reconciliation.

### I. Frontend and UX (Gate 4)

Cover navigation (client drawer, routes, command palette), approvals (approve/reject/expired/pending/uncertain), runs (success/failure/interrupted/retrying), secrets (masking, reveal authorization, rotation errors), knowledge (upload, failed ingestion, empty search), client status, accessibility (keyboard, focus, labels, contrast), responsive layouts, and loading/empty/timeout/unauthorized/server-error states.

**UX acceptance rule:** never communicate that an action succeeded before the backend confirms it. For approvals, distinguish `approved` from `executing` and `succeeded`.

## 4. Failure injection and recovery tests

| Crash point | Required recovery |
|---|---|
| Before tool request is persisted | No execution |
| After request persisted | Resume or safely re-evaluate |
| After approval created | Approval remains available |
| After approval granted | Execution can be claimed safely |
| During provider call | Reconcile; do not blindly retry |
| After provider success, before DB update | Reconcile provider outcome |
| After DB success, before agent response | Return stored result on replay |
| During budget reconciliation | Ledger remains consistent |

Also inject SQLite busy/locked errors, filesystem full, permission denied, network loss, provider 429/5xx, DNS failure, slow or malformed responses, corrupt database, and backup restoration. Use deterministic fake providers with controllable behavior for most crash/retry tests; use a small number of real-provider sandbox tests only for integration validation.

## 5. CI pipeline

Keep fast feedback on every push and reserve expensive checks for dedicated jobs. Keep the existing pinned toolchain and frontend versions from `.github/workflows/ci.yml`.

```yaml
name: Agenrail CI

on:
  push:
  pull_request:

jobs:
  go-quality:
    steps:
      - checkout
      - setup-go
      - go mod verify
      - dependency guard
      - gofmt check
      - go vet ./...
      - go test ./...

  race:
    steps:
      - checkout
      - setup-go
      - go test -race ./...

  frontend:
    steps:
      - checkout
      - setup-node
      - pnpm install --frozen-lockfile
      - pnpm run check
      - pnpm run build

  integration:
    steps:
      - checkout
      - setup-go
      - go test -tags=integration ./...

  security:
    steps:
      - checkout
      - secret scanning
      - dependency vulnerability scanning

  cross-build:
    strategy:
      matrix:
        os: [linux, darwin, windows]
        arch: [amd64, arm64]
    steps:
      - checkout
      - setup-go
      - build target

  e2e:
    steps:
      - checkout
      - build application
      - start isolated test instance
      - execute critical workflows
```

This is an outline, not a replacement for the repository's existing CI configuration.

## 6. Test data and environments

| Environment | Purpose |
|---|---|
| Unit | Fast isolated tests |
| Integration | Real SQLite, PocketBase, ADK, vector store |
| E2E | Full binary, embedded frontend, simulated providers |

Maintain deterministic fixtures: agency owner; Client A and Client B; multiple agent tokens with different scopes; separate client credentials; separate documents and vector records; successful and failed runs; pending/approved/rejected/expired approvals; metered and unmetered tool executions. Never use real customer credentials in automated tests.

## 7. Release-blocking checklist

Track each item with a link to its test, CI run, or review record. Checking a box without evidence does not count.

**Platform**
- [ ] Clean startup and migration
- [ ] Restart and persistence
- [ ] Backup and restore
- [ ] Graceful shutdown
- [ ] Dependency pins and cross-builds

**Architecture**
- [ ] SQLite/vector connection-pool matrix
- [ ] ADK session recovery
- [ ] POC 3 end-to-end execution
- [ ] Durable approval and resume
- [ ] Crash recovery and uncertain outcomes

**Security**
- [ ] Cross-tenant isolation tests
- [ ] Token scope and revocation
- [ ] Secret encryption and key recovery
- [ ] No secret leakage in logs or runtime state
- [ ] Connector endpoint restrictions
- [ ] Approval digest and replay protection

**Operations**
- [ ] Spend reservation and reconciliation
- [ ] Audit trail completeness
- [ ] Provider timeout and retry behavior
- [ ] Client offboarding and purge
- [ ] Health and failure visibility

**Frontend**
- [ ] Approval lifecycle UI
- [ ] Run inspection
- [ ] Client isolation in UI and API
- [ ] Loading and error states
- [ ] Keyboard and responsive usability

## 8. Tooling

Prefer native Go tests and Playwright; avoid adding a separate framework per subsystem.

| Tool | Use |
|---|---|
| Go `testing` | Unit and integration tests |
| `httptest` | HTTP/API tests |
| `go test -race` | Race detection |
| Playwright | Browser E2E |
| GitGuardian | Secret detection (already in CI) |
| `govulncheck` | Go vulnerability analysis |
| `testing.F` | Fuzz parsers, canonicalization, token and policy inputs |
| Testcontainers | Optional external-service integration |

## 9. Execution roadmap

| Phase | Testing deliverable | Exit condition |
|---|---|---|
| Gate 1 | Bootstrap tests | Complete (`v0.1.0-gate1`) |
| Gate 2A | SQLite/vector connection-pool and recovery tests (G2-1) | Driver decision supported by evidence |
| Gate 2B | ADK session recovery suite (G2-2) | Session recovery behavior proven |
| Gate 2C | POC 3 durable execution and approval tests (G2-3) | Execution and approval contract proven |
| Gate 2D | Tenant isolation and security suite (G2-4) | Cross-client access denied at repository/query level |
| Gate 3 | Vault, gateway, policy tests | Security-sensitive core validated |
| Gate 4 | Frontend component and E2E tests | Critical operator workflows usable |
| Gate 5 | Recovery, upgrade, security release tests | Release criteria satisfied |

Gate 2 tests are delivered in separate PRs:

1. PR A — SQLite/vector connection-pool and recovery tests (G2-1, `feat/gate2a-sqlite-vector-matrix`).
2. PR B — ADK session recovery tests (G2-2, `feat/gate2b-adk-session-recovery`).
3. PR C — POC 3 execution and durable approval tests (G2-3, `feat/gate2c-poc3-execution-approvals`).
4. PR D — Tenant isolation and security tests (G2-4, `feat/gate2d-tenant-security-proof`).

Do not begin Gate 3 because tests compile or pass individually. Gate 3 begins only when combined Gate 2 evidence proves the execution contract and a human explicitly authorizes it.

## 10. Testing mistakes to avoid

1. Mocking the database in security tests. Tenant isolation must run against real repositories and real SQLite queries.
2. Testing only successful provider calls. The most dangerous failures occur when a provider succeeds but Agenrail crashes before recording the outcome.
3. Treating approval as a UI feature. Approval is an execution-authorization protocol whose integrity is tested at the gateway and persistence layers.
