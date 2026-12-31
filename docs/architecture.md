# Architecture

> **Status:** This describes the target architecture. Gate 1 implements only the PocketBase application shell, minimal product routes (`/health`, `/api/agenrail/v1/version`), embedded Svelte placeholder, and initial migration. Gate 2 proofs are planned in [gate2-execution-plan.md](gate2-execution-plan.md); Gate 3 features are blocked until those proofs pass.

## Architectural boundary

Agenrail is the control plane. Agent frameworks remain responsible for agent reasoning and workflow design. Agenrail owns client identity, secrets, tool authorization, approvals, budget enforcement, operational records, and client-scoped knowledge access.

## Main components

### PocketBase application

PocketBase is imported as a Go library and supplies application lifecycle, authentication primitives, collections, migrations, custom HTTP routes, hooks, realtime SSE, and scheduling where appropriate. Domain logic must live in ordinary Go services rather than being embedded in route handlers.

### Native agent runtime

Google ADK Go v2 is the first-class native runtime. Agenrail wraps it behind an `AgentRuntime` interface. ADK tools call the shared in-process `ToolExecutionService`; they do not implement their own authorization logic.

### External agent API

External runtimes use a versioned REST contract. Authentication resolves the agent token to a trusted client context. The request body cannot select its tenant.

### Shared tool execution service

Both ADK tool wrappers and REST handlers call the same service. The service performs:

1. Agent-token and tenant-context validation at the adapter boundary.
2. Tool registry lookup and allowlist check.
3. JSON-schema argument validation.
4. Risk-policy evaluation.
5. Spend reservation and concurrency/idempotency checks.
6. Approval creation where required.
7. Connector execution and scoped credential injection.
8. Response sanitization, ledger updates, and audit recording.

### Persistence

PocketBase's default pure-Go SQLite driver (`modernc.org/sqlite`) is the production reliability baseline. sqlite-vec is behind a `VectorStore` interface. A custom ncruces driver for PocketBase's databases is permitted only after the Gate 2 connection-pool/PRAGMA/realtime/auth/restore/crash/URI/Windows/migration-rollback matrix (ADR-0002) passes; otherwise vectors use a separate local `vectors.db`. Cross-compilation is not runtime portability evidence.

ADK runtime sessions use a separate `adk_sessions.db` through a factory/interface (ADR-0003). `agent_runs` and `tool_steps` are the operational source of truth; ADK session history never authorizes execution, approval, or budget changes.

### Frontend

The Svelte + TypeScript SPA is built before release and embedded in the Go binary via `//go:embed`. The app must not require Node.js at runtime.

## Runtime topology

```text
Owner browser
     |
Embedded Svelte UI
     |
PocketBase application ---- SSE updates
     |
Domain services
     |
ToolExecutionService <---- ADK Go tools
     |                   <---- External agent REST API
     |
Policy / Approval / Budget / Secret services
     |
Connector registry
     |
Provider APIs
```

## Storage boundaries

- Relational application state: PocketBase/SQLite.
- Vector state: `VectorStore` adapter, same SQLite database only if verified; otherwise separate `vectors.db`.
- Uploaded files: local filesystem using opaque server-generated names.
- Secrets: ciphertext and wrapped DEKs in relational storage; KEK outside ordinary database rows.
- ADK sessions: persistent session service in `adk_sessions.db`; never assume the in-memory development service is production-safe.

## Data flow invariants

- Client ID comes from authenticated server context.
- No provider secret is placed in ADK prompts, session state, arguments, or event history.
- Never hold a database write transaction while calling a provider or waiting for approval.
- Tool responses are sanitized before persisting run events.
- Stream tokens in memory and persist bounded, completed events rather than one row per token.
