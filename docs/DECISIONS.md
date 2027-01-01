# Architecture decisions

This file records decisions already established by the product specification. Implementation-specific compatibility findings are in `docs/architecture-decisions/0001..0005` with exact dependency versions, test evidence, and dates.

## D-001 — Agenrail is a control plane, not a workflow builder

**Decision:** Agenrail governs client identity, data, credentials, tool permissions, approvals, budgets, and operations. It does not provide a visual workflow canvas or replace agent runtimes.

**Reason:** A narrow boundary is easier to secure and maintain as a solo-developer project.

## D-002 — PocketBase is imported as a Go library

**Decision:** Use PocketBase's application lifecycle, auth, collections, migrations, hooks, routes, realtime, and scheduling where appropriate. Do not fork PocketBase.

**Reason:** Reduce custom backend surface while preserving Go-level extension points.

## D-003 — ADK Go v2 is the primary native runtime

**Decision:** Use Google ADK Go v2 for native in-process agents behind an `AgentRuntime` interface. Keep an external REST integration path.

**Reason:** Reuse a Go-native agent runtime without making all client agents depend on ADK.

## D-004 — One shared tool execution service

**Decision:** Native ADK tools and external agent requests must call the same `ToolExecutionService` and policy engine.

**Reason:** Avoid policy drift and alternate execution paths.

## D-005 — ADK Web is development-only

**Decision:** The production owner dashboard is Agenrail's Svelte application. ADK Web is launched only in a localhost-bound development mode.

**Reason:** ADK Web is a debugging interface, not the production multi-client operations console.

## D-006 — PocketBase's default SQLite driver is the reliability baseline

**Decision:** Keep the default pure-Go driver until production wiring is approved; the G2-1 matrix approved same-DB ncruces + sqlite-vec as eligible for production (ADR-0002). A separate local `vectors.db` behind `VectorStore` remains the fallback if that path is not adopted.

**Reason:** Preserve reliable PocketBase migrations, WAL behavior, backups, and portability rather than forcing a single-file design prematurely.

## D-007 — Approvals are durable Agenrail records

**Decision:** Pending approvals, exact payload snapshots, expiry, approver identity, and execution state live in Agenrail persistence. ADK confirmation APIs are not the source of truth. The execution state machine includes `requested`, `waiting_approval`, `approved`, `executing`, `succeeded`, `failed`, `uncertain` (with reconciliation), `rejected`, `expired`, `allowed`, and `denied`. Canonical deterministic payload digest, durable idempotency key, atomic claim, revalidation before provider calls, and no open DB write transaction during provider calls are required (ADR-0004).

**Reason:** Approval must survive process restarts, prevent duplicate side effects where possible, and work for external agents.

## D-008 — Client tenant identity is server-derived

**Decision:** Resolve tenant context from validated tokens or owner-authorized context. Ignore client IDs from agent-controlled payloads for authorization.

**Reason:** Prevent cross-client access through forged tenant identifiers.

## D-009 — Naming and repository boundaries

**Decision:** Product repository is `Aparnap2/agenrail`; PocketBase fork is `Aparnap2/pocketbase`. Product-owned identifiers/docs use **Agenrail** (`AGENRAIL_*`, `agenrail_settings`, `agenrail_owners`, CLI `agenrail serve|version|doctor|dev-agent`). No product code in the PocketBase fork (ADR-0005).

**Reason:** Avoid mixing the vendored engine with the product and keep configuration unambiguous.

## Resolved Phase 0 decisions (reviewed 2026-12-31)

- **Dependencies/toolchain (ADR-0001, accepted with conditions):** Go `>= 1.27.3` with baseline/CI/release `1.27.5` (`go 1.27.3` + `toolchain go1.27.5`), PocketBase `v0.40.6`, ADK Go `v2.11.0`, and — only for the Gate 2 vector experiment/path — ncruces `v0.19.0` exact + sqlite-vec bindings `v0.1.7-alpha.2`; ADK sessions via `glebarez/sqlite v1.11.0` + `gorm.io/gorm v1.31.2`. CI asserts resolved ncruces version when sqlite-vec is in the graph; exact `go.sum` committed; compatibility test required before any upgrades.
- **SQLite/vector driver (ADR-0002, accepted):** Same-DB ncruces (`v0.19.0`) + sqlite-vec (`v0.1.7-alpha.2`) is approved as eligible for production after the full G2-1 connection-pool/PRAGMA/realtime/auth/restore/crash/URI/Windows/rollback matrix; default production driver wiring remains unchanged until later approval.
- **ADK sessions (ADR-0003, accepted):** `session/database` over separate `adk_sessions.db` via the `internal/sessions` factory (glebarez/sqlite + GORM, fail-closed, secret-sanitizing wrapper); `agent_runs`/`tool_steps` remain operational source of truth; recovery reconciliation (orphan/session-missing/interrupted/crash) and retention/cleanup proved in G2-2. Persistence across reopen is not run recovery.
- **Approvals (ADR-0004, accepted):** Agenrail DB is authoritative; execution state machine incl. `uncertain`; canonical/v1 digest over tenant/tool/connector/args/secret/policy/exec-params; tenant-scoped idempotency key; atomic claim; pre-dispatch revalidation; provider reconciliation — proved end-to-end in POC 3 (G2-3, pending merge) through one shared service for ADK-native and external callers.
- **CLI/config naming and repo split (ADR-0005, executed):** Repo split completed; naming standardized; no `AGENCY_*` aliases in Gate 1.
- **Revised gates:** Gate 1 bootstrap (authorized), Gate 2 architecture-critical integration (mandatory before gateway), Gate 3 security-sensitive product implementation (after Gate 2). See `architecture-validation.md` §7 and `implementation-plan.md` §3.

## Gate 1 implementation record (2026-12-31)

- **Module/toolchain:** `github.com/Aparnap2/agenrail`, `go 1.27.3`, `toolchain go1.27.5`, `pocketbase v0.40.6` only. `go.sum` committed; `go mod verify` passes. Dependency guard `scripts/check-dependencies.sh` enforces Gate 1 absence of ADK/GORM/ncruces/sqlite-vec and holds exact pins ready for Gate 2.
- **Lifecycle:** `app.New` calls `migrations.Register()`, `pocketbase.NewWithConfig` with `DefaultDataDir`/`HideStartBanner`, `Bootstrap()`, and `RunAllMigrations()`. `App.Handler` triggers `OnServe` against a fresh product router instead of using `apis.Serve`, so PocketBase's default routes, UI, installer, and default CLI commands are never mounted. `OnTerminate` clears bootstrap on close. `Close` is idempotent.
- **Routes:** `GET /health`, `GET /api/agenrail/v1/version`, embedded SPA at `/` with 404 for `/api/*`, `/_/*`, and missing file assets. Responses set `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, and a self-only CSP.
- **Migration:** `1767225600_create_agenrail_meta.go` creates `agenrail_meta` via PocketBase app migrations; tests prove clean apply, no rerun on restart, rollback, and reapply.
- **Embedded UI:** Svelte 5 + Vite 8 placeholder; committed `web/dist` embedded with `//go:embed all:dist`; clean-checkout Go build requires no Node. Frontend `svelte-check` + build + committed-diff check run in CI.
- **Evidence:** Local Go 1.27.5 gates pass (format, vet, unit, race, verify, dependency guard, five CGO-free cross-builds); binary smoke confirmed health/version/SPA, 404 for admin/installer/default API, `data.db`/`auxiliary.db` creation, restart persistence, and exit code 0 on SIGTERM.
- **Closure:** Gate 1 merged as PR #1 (`c975e9f`) and tagged `v0.1.0-gate1`; the G2-1 SQLite/vector matrix is implemented on `feat/gate2a-sqlite-vector-matrix` (pending merge); later Gate 2 tasks are pending.

## Gate 2 implementation record (2026-12-31, pending merge review)

- **G2-1 (PR #3):** matrix A01–A15 passed; same-DB ncruces approved eligible (ADR-0002). Production `internal/app` driver unchanged.
- **G2-2 (PR #4):** `internal/sessions` factory + recovery/retention B01–B10 passed (ADR-0003).
- **G2-3 (PR #5):** POC 3 `internal/execution` prototype C01–C15 passed incl. SIGKILL crash matrix and `uncertain` reconciliation (ADR-0004). No exactly-once external claim.
- **G2-4 (PR #6):** adversarial tenant proof D01–D14 passed (tokens hash-only, repository-level isolation, vector injection, bootstrap/hooks, loopback ADK Web).
- **G2-5 (exit review):** evidence index + final capture; all 11 exit criteria met. Gate 3 blocked until human review/merge and explicit authorization. Known wiring caveat: modernc vs glebarez `sqlite` driver-name collision — Gate 3 must build PocketBase with `no_default_driver` + ncruces before linking glebarez packages.

## Gate 3–5 implementation record (2026-12-31)

- **Gate 3 (PR #9):** vault (envelope encryption, canary-verified KEK), clients/tokens/intake/files, gateway (default-deny policy, spend ledger, SSRF-hardened HTTP connector, loop breaker, heartbeats), ADK runtime adapter, knowledge/RAG — all behind the Gate 2 execution seam on production providers. Production PocketBase runs on same-DB ncruces (ADR-0002); canonical builds use `-tags no_default_driver` (ADR-0006).
- **Gate 4 (PR #10):** operator UI — Morning Triage, Client Drawer, approvals, run inspector, command palette, intake page, SSE audit stream. No frontend-only authorization.
- **Gate 5 (this branch):** consistent backup/restore (key excluded, canary-verified), sanitized export + dependency-ordered purge with audit log, maintenance jobs (expiry, stuck-execution reconciliation, retention, heartbeat), Docker image, tagged release pipeline (`scripts/release.sh` + workflow). Known deferred items are recorded in the Gate 3/5 evidence summaries (real provider connectors are code-registered; embedding provider is interface + offline embedder; blueprint JSON import deferred).

## Still open

- **Embedding provider abstraction / offline behavior:** design during Gate 2/Gate 3 planning.
- **ADK Web production launcher:** loopback addressing + production absence proven in G2-4 (D11); a production local-only launcher remains Gate 3 work.
