# Roadmap

This roadmap is a planning baseline. A feature is complete only when implementation, tests, operator documentation, and release evidence exist. The current gate status is:

| Gate | Scope | Status |
|---|---|---|
| Gate 1 | Application bootstrap | **Complete** — merged as PR #1, tagged `v0.1.0-gate1` (`c975e9f`) |
| Gate 2 | Architecture proof | **Complete** — merged via PRs #3–#8 (`c975e9f`→`b34e285`); evidence in [gate2-evidence/README.md](gate2-evidence/README.md) |
| Gate 3 | Secure product core | **Complete** — merged as PR #9 (`c69fcd3`); evidence in [gate3-evidence/secure-core/summary.md](gate3-evidence/secure-core/summary.md) |
| Gate 4 | Operator experience | **Complete** — merged as PR #10 (`9a3e925`); evidence in [gate4-evidence/operator-experience/summary.md](gate4-evidence/operator-experience/summary.md) |
| Gate 5 | Production readiness and release | **Implemented on this branch, pending merge** — backup/restore, export/purge, health jobs, Docker + release pipeline; evidence in [gate5-evidence/release-readiness/summary.md](gate5-evidence/release-readiness/summary.md) |

Do not start secret handling, provider integrations, or production gateway execution until Gate 2 proves the architecture-critical paths.

## Gate 1 — Application bootstrap (complete)

- Go module `github.com/Aparnap2/agenrail` pinned to Go 1.27.3 (`toolchain go1.27.5`) and PocketBase `v0.40.6`.
- Embedded PocketBase library lifecycle with the default pure-Go SQLite driver; product routes only (`/health`, `/api/agenrail/v1/version`, embedded SPA), with PocketBase admin UI/installer/default API/default CLI commands unexposed.
- Initial `agenrail_meta` migration, config validation for `AGENRAIL_*`, graceful shutdown, embedded Svelte placeholder, dependency guard, and Go 1.27.5 CI gates.

## Gate 2 — Architecture proof (complete, pending merge)

The defining risk is whether Agenrail can safely execute, pause, recover, and resume an agent tool call across tenant boundaries and process crashes. POC 3 is the central milestone. The isolated tasks, missing-test matrix, decision rules, and exit criteria are in [gate2-execution-plan.md](gate2-execution-plan.md):

- **Gate 2A — SQLite/vector-store matrix:** prove or reject same-database `ncruces v0.19.0` + `sqlite-vec v0.1.7-alpha.2` across pooled connections, PRAGMAs, churn, concurrency, backup/restore, crash, realtime/auth, migration rollback, and URI/Windows paths. Otherwise retain the default driver and use a separate `vectors.db` behind `VectorStore`.
- **Gate 2B — ADK session persistence and recovery:** persistent `adk_sessions.db` through a factory/interface; restart recovery, session/run mismatch detection, sanitization, retention/cleanup, backup/restore. Agenrail's `agent_runs`, `tool_steps`, and audit records remain authoritative.
- **Gate 2C — POC 3 unified execution and durable approvals (central):** one shared execution service for ADK tools and prototype external requests, server-derived tenant identity, low-risk execution, durable pending approvals, resume after approval, canonical digest, atomic claim, revalidation before provider calls, duplicate/replay rejection, crash recovery, and explicit `uncertain` reconciliation. Do not claim universal exactly-once external side effects.
- **Gate 2D — Tenant identity and security proof:** invalid/expired/revoked/mis-scoped tokens rejected, agent-supplied `client_id` ignored, repository/query-level cross-tenant isolation for records/files/sessions/vectors, approval mutation invalidation, and revalidation of policy/budget/token/client/secret state.
- **Gate 2 exit review:** update ADRs and validation with evidence; Gate 3 is authorized only after all Gate 2 proofs are reviewed and remaining limitations are documented.

## Gate 3 — Secure product core (blocked by Gate 2)

Recommended order:

1. Client and workspace data model.
2. Agent token issuance, hashing, scoping, expiry, and revocation.
3. Secret vault with envelope encryption and key-version support.
4. Tenant-scoped repositories and authorization tests.
5. Connector registry and tool schemas.
6. Agent gateway and policy engine.
7. Durable approval state machine.
8. Spend reservation, ledger, and reconciliation.
9. Audit events and operational run records.
10. Client-isolated document ingestion and retrieval.

Do not expose arbitrary unrestricted HTTP proxying as a shortcut. Tools must use known connectors, allowlisted endpoints, validated arguments, and controlled credential injection.

## Gate 4 — Operator control plane

- Client workspace and client drawer.
- Secret management and verification.
- Agent tokens and scoped identities.
- Knowledge upload and retrieval.
- Run history and tool-step inspection.
- Approval queue.
- Spend and budget visibility.
- Client health and heartbeat status.
- Morning triage dashboard.
- Global command palette.

Keep the product focused on operational control, not a workflow canvas or general-purpose CRM.

## Gate 5 — Operational readiness and release

- Backup and restore procedures, including encryption-key recovery.
- Client export and offboarding purge.
- Audit-log integrity and retention.
- Secret rotation and token revocation.
- Provider timeout, retry, and uncertain-outcome handling.
- Rate limiting and abuse protection.
- Installation and upgrade testing.
- Docker and native binary testing.
- Security review and documented threat model.
- Release documentation and a reproducible release pipeline.

## Explicitly deferred

Visual workflow builder, full CRM, invoicing/GST, multi-seat enterprise RBAC, arbitrary HTTP proxying, arbitrary code execution, required S3 storage, and broad agent-runtime-specific integrations.
