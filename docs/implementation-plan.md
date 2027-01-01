# Implementation plan (Phase 0 output, post-review)

_Date: 2026-12-31_  
_Status: Evidence-level review completed and amendments folded into docs/ADRs. Repository split and Go upgrade executed. **Gate 1 (application bootstrap) is complete, merged as PR #1 (`c975e9f`), and tagged `v0.1.0-gate1`.** Gate 2 architecture-critical integration is **implemented (G2-1–G2-5) on stacked branches pending merge** ([gate2-execution-plan.md](gate2-execution-plan.md), evidence in [gate2-evidence/README.md](gate2-evidence/README.md)); Gate 3 remains blocked until human review/merge and explicit authorization._

Source of truth for scope and acceptance remains `PRD.md` and `CODING_AGENT_PROMPT.md`. Launch-kit `docs/IMPLEMENTATION_PLAN.md` holds the long-range slice summary; this file records the validated technical plan, the three revised gates, and the current Gate 1 work.

## 1. Approved dependency and toolchain set

| Dependency | Version | When added |
|---|---|---|
| Go | `>= 1.27.3`; baseline/CI/release `1.27.5` | Gate 1 (`go 1.27.3`, `toolchain go1.27.5`) |
| `github.com/pocketbase/pocketbase` | `v0.40.6` | Gate 1 |
| `google.golang.org/adk/v2` | `v2.11.0` | Gate 2 |
| `github.com/glebarez/sqlite` / `gorm.io/gorm` | `v1.11.0` / `v1.31.2` | Gate 2 (ADK session factory) |
| `github.com/ncruces/go-sqlite3` | `v0.19.0` (exact) | Gate 2 experiment only |
| `github.com/asg017/sqlite-vec-go-bindings` | `v0.1.7-alpha.2` | Gate 2 experiment only |

Details, ABI incompatibilities, and conditions are in [ADR-0001](architecture-decisions/0001-dependency-pins.md) and `docs/architecture-validation.md`. **Gate 1 intentionally keeps the default binary dependency graph to PocketBase only**; ADK, GORM, ncruces, and sqlite-vec are not imported until Gate 2.

## 2. Target module/package structure

Module path: `github.com/Aparnap2/agenrail` (confirmed after repository split).

```text
 cmd/agenrail/                # CLI entrypoint: serve, version, doctor, dev-agent
 internal/
   app/                       # PocketBase bootstrap/wiring/lifecycle, config
   httpapi/                   # PocketBase route registration (thin handlers)
   migrations/                # app-owned migrations (registered with PocketBase)
   auth/                      # owner bootstrap, agent token, intake token
   tenancy/                   # trusted TenantContext + authorization helpers
   clients/                   # client CRUD/lifecycle/blueprints snapshots
   blueprints/                # versioned starter templates
   secrets/                   # KEK/DEK envelope encryption, AAD, rotation
   intake/                    # scoped expiring intake links
   files/                     # FileStore interface + local FS
   knowledge/                 # extraction, chunking, embedding, retrieval
   vectors/                   # VectorStore interface + sqlite-vec adapter
   tools/                     # connector registry, schemas, validation
   gateway/                   # shared ToolExecutionService + REST handlers
   policy/                    # allow / require-approval / deny evaluation
   approvals/                 # durable approval state machine
   budget/                    # spend ledger + reservations
   runs/                      # run/tool-step lifecycle, loop breaker, heartbeats
   runtime/                   # AgentRuntime interface + ADK adapter
   audit/                     # sanitized append-only audit events
   backup/                    # backup/restore/retention
 web/                         # Svelte + TypeScript + Vite SPA (embedded)
 docs/                        # docs + architecture decisions + phase0 evidence
```

Create packages only when a vertical slice needs them; avoid speculative empty packages. Services own behavior; PocketBase hooks/routes are thin adapters.

## 3. Revised gates (from the evidence-level review)

### Gate 1 — Application bootstrap (complete, `v0.1.0-gate1`)

Only after repository split and Go upgrade. Scope (all implemented):

- `cmd/agenrail` (`serve`, `version`), `internal/config`, `internal/app`, `internal/httpapi`, `internal/migrations`, `internal/version`.
- Product routes: `GET /health`, `GET /api/agenrail/v1/version`, embedded SPA `/`; security headers; PocketBase admin/installer/default API routes not mounted.
- App migration `1767225600_create_agenrail_meta.go` creates `agenrail_meta`; tests cover clean-dir application, restart idempotency, rollback/reapply, persistence.
- Embedded Svelte 5/Vite 8 placeholder with committed `web/dist/` and `//go:embed`; `.gitignore` no longer ignores `web/dist/`.
- CI `.github/workflows/ci.yml` pinned to Go 1.27.5 + Node 22/pnpm 12.11.2; dependency guard `scripts/check-dependencies.sh gate1|gate2`.

Original scope list:

1. Product repository `Aparnap2/agenrail` with branded launch kit, Phase 0 docs/evidence, naming standardized on **Agenrail** (`AGENRAIL_*`, `agenrail_settings`, `agenrail_owners`).
2. Go module `github.com/Aparnap2/agenrail` with `go 1.27.3` + `toolchain go1.27.5`, pinned `pocketbase v0.40.6`, committed `go.sum`.
3. `cmd/agenrail` with `serve` and `version`; canonical env config (`AGENRAIL_DATA_DIR`, `AGENRAIL_LISTEN_ADDR`, `AGENRAIL_LOG_LEVEL`); graceful shutdown using application lifecycle.
4. PocketBase embedded as a library with the default pure-Go SQLite driver; no PocketBase superuser admin UI/installer exposed on the product server path.
5. `/health` and version endpoint; one initial app migration registered through PocketBase migrations; persistence across restart tested.
6. Embedded Svelte placeholder built to `web/dist` and embedded with `//go:embed` (no Node at runtime).
7. Local gates and CI skeleton pinned to Go 1.27.5: `gofmt`, `go vet ./...`, `go test ./...`, `go test -race ./...`, CGO-free cross-builds, frontend placeholder build/check if present.

**Explicitly not in Gate 1:** ADK runtime/tools, ncruces/sqlite-vec, secret vault, owner bootstrap/encryption, clients, tokens, connectors, gateway, approvals, spend, real agent execution. Do not expand Gate 1 into the platform.

### Gate 2 — Architecture-critical integration (required before gateway)

_Implemented on stacked branches pending merge (PRs #3–#6 + exit review): see [Gate 2 execution plan](gate2-execution-plan.md) and the [evidence index](gate2-evidence/README.md). All A/B/C/D criteria passed; ADR-0002/0003/0004 finalized._

Required before any gateway/security-sensitive product implementation:

- **ncruces connection-pool matrix** in ADR-0002 (`every connection vec_version()`, cross-connection vector table use, concurrent inserts/KNN, pool churn, per-connection pragmas, restart, backup/restore, migration rollback, realtime/auth, crash recovery, URI/Windows paths, cross-build, benchmark). Any required failure selects default driver + separate `vectors.db`.
- **ADK session recovery contract** in ADR-0003 (mismatched session/run detection, crash during tool execution, durable pending approvals, no duplicate side effects, sanitization, retention/cleanup tests).
- **POC 3 — unified tool execution and durable approval** in ADR-0004: ADK tool → `ToolExecutionService` → server-derived tenant → policy → allowed mock connector once; approval-required persists pending and does not call provider; approve → revalidate every covered field → dispatch once; denied/rejected/expired never calls provider; crash-after-provider-before-commit becomes `uncertain` and reconciles.
- **Duplicate prevention and `uncertain` outcomes:** canonical deterministic payload digest covering client/tool+version/arguments/secret slot+version/policy version/execution parameters; durable idempotency key; atomic claim/state machine; provider idempotency/reconciliation; no open DB write tx during provider calls; concurrent approval/execution tests; policy/secret/payload mutation invalidation tests.
- **Tenant identity** is server-derived everywhere; agent input cannot select tenant.
- Remaining POC 1/2 items: auth/owner bootstrap shape, collection hooks, realtime, rollback on clean data dir, local-only ADK Web launcher.
- Update ADR-0002 with the final production driver decision and reproducible evidence.

Gate 2 must not be skipped, and Gateway/external agent API work cannot start until it passes.

### Gate 3 — Security-sensitive product implementation (after Gate 2)

Secret vault/envelope encryption integration, client tokens/intake/tenant isolation, connector registry, gateway/policy, approvals/resume, spend reservation/reconciliation, real providers, operations UI/backup/export. Isolated crypto primitives and unit tests may proceed independently, but **no real credentials or provider execution integration before Gate 2 proof**.

The remaining long-range slices (from launch-kit `docs/IMPLEMENTATION_PLAN.md` / `PRD.md`) map onto Gate 3 after Gate 2 acceptance:

| Slice | Scope |
|---|---|
| 3 | Client model, blueprints, token hashes, intake, files, cross-tenant matrix |
| 4 | Shared gateway, connector registry, policy, approval state machine, spend ledger |
| 5 | ADK adapter (in-process tools → shared gateway), event mapping, explicit result/resume contract |
| 6 | Svelte dashboard, realtime approvals/runs, heartbeats |
| 7 | RAG ingestion, `VectorStore`, tenant-filtered retrieval (driver selected by Gate 2) |
| 8 | Backup/restore/export/purge, Docker, cross-platform builds, release docs |

## 4. Decisions confirmed by review

- **ADR-0001** — accepted with conditions: exact pins, Go `>=1.27.3` / baseline `1.27.5`, `toolchain` directive, CI resolved-ncruces assertion when sqlite-vec exists, go.sum checksums, compatibility test before upgrades, alpha sqlite-vec risk documented.
- **ADR-0002** — approved experimentally; production same-DB ncruces only after the full connection-pool/PRAGMA/realtime/auth/restore/crash/URI/Windows/rollback matrix. Default PocketBase driver remains baseline; fallback separate `vectors.db` behind `VectorStore`.
- **ADR-0003** — accepted with recovery amendments; separate `adk_sessions.db` via factory/interface; `agent_runs`/`tool_steps` authoritative; recovery and retention tests required.
- **ADR-0004** — accepted with execution/idempotency amendments; durable approval state machine with `uncertain`; deterministic canonical digest; atomic claim and revalidation; no write tx during provider calls.
- **ADR-0005** — accepted and executed: repo split done; `Agenrail` naming, `AGENRAIL_*` env, canonical CLI names.

## 5. Gate 1 detailed tasks

1. **Repo initialization and docs** (done before Gate 1 coding): separate product repo, launch kit, Phase 0 evidence, amended docs/ADRs, standardized naming.
2. **Toolchain + module pins**: `go.mod` with `go 1.27.3`, `toolchain go1.27.5`, `github.com/pocketbase/pocketbase v0.40.6`; commit `go.sum`; `go mod verify`; no ADK/ncruces in Gate 1 graph.
3. **Config and CLI**: `agenrail serve`, `agenrail version`; validate canonical env (`AGENRAIL_DATA_DIR` default `./agenrail_data`, `AGENRAIL_LISTEN_ADDR` default `127.0.0.1:8090`, `AGENRAIL_LOG_LEVEL` default `info`); unknown/invalid values fail clearly without printing secrets; no legacy `AGENCY_*` aliases.
4. **Bootstrap/lifecycle**: embedded PocketBase app using `NewWithConfig`; own command entrypoint (do not expose PocketBase default `serve`/`superuser` commands or UI/installer); bind data dir, run migrations at the correct lifecycle point; graceful shutdown.
5. **Routes**: `/health` (200 JSON, liveness-safe) and version endpoint (`/api/agenrail/v1/version` or documented path) exposing product version and build metadata without secrets.
6. **Initial migration**: versioned app migration (e.g. `agenrail_meta` or equivalent minimal table) proving migration registration, clean-dir application, no re-run on restart, and rollback/failure test where practical.
7. **Embedded UI placeholder**: minimal Svelte/Vite build in `web/`, production output embedded; document build step; commit strategy so Go build works from a clean checkout (see note below).
8. **Tests**: health/version behavior, clean data dir creation, persistence across restart, `/_/` and installer routes unavailable, migration idempotency, invalid config handling.
9. **CI + local gates**: workflow pinned Go 1.27.5, `gofmt` check, `go vet`, `go test`, `go test -race`, CGO-free builds (linux/amd64 + arm64, darwin/amd64 + arm64, windows/amd64), frontend placeholder check/build; additive dependency-guard script ready for Gate 2.

### Embedding-artifact note (resolved)

`web/dist/` is no longer ignored and is committed with the Gate 1 build output. `web/embed.go` embeds `all:dist`; a clean checkout builds with `go build ./cmd/agenrail` without Node. Rebuilding the frontend (`pnpm run build` in `web/`) overwrites `web/dist/`, and CI checks `git diff --exit-code -- web/dist` after rebuilding so committed assets cannot drift from source. `web/dist/` is deliberately excluded from `.gitignore`; local data remains under ignored `agenrail_data/`.

### Gate 1 acceptance criteria

- `CGO_ENABLED=0 go build ./cmd/agenrail` succeeds for linux/darwin/windows (amd64; arm64 where applicable) using Go 1.27.5.
- App starts from an empty data dir, serves `/health` and version, applies the initial migration once, persists a test record/state across restart, and exposes no PocketBase default installer/admin surface.
- `gofmt` clean, `go vet ./...` clean, `go test ./...` and `go test -race ./...` pass.
- `go mod verify` passes; `go.mod`/`go.sum` contain only approved Gate 1 pins.
- CI workflow runs the above; docs/state updated (`TODO.md`, this plan, Section 13-style learnings in repo docs if maintained).
- Gate 1 complete (merged as PR #1, tagged `v0.1.0-gate1`). Gate 2 architecture-critical integration has an execution plan only ([gate2-execution-plan.md](gate2-execution-plan.md)); do not start Gate 2 implementation or Gate 3 work without explicit authorization.

## 6. Risks / watch items

- **ncruces + sqlite-vec ABI fragility**: exact version pin v0.19.0; alpha sqlite-vec bindings; Gate 2 matrix; keep `VectorStore` boundary and default-driver fallback.
- **PocketBase pre-v1 churn**: pin v0.40.6, changelog review + backup/restore migration tests per upgrade.
- **ADK experimental confirmation/long-running semantics**: not a durable approval contract; Gate 2 POC 3 defines explicit result/resume contract.
- **PocketBase default admin/installer exposure**: product server path must disable/avoid; test asserts it.
- **SQLite URI path escaping** for ncruces `file:` DSNs, especially Windows paths and special characters.
- **No secrets in ADK state/prompts/events/logs**: sanitization tests and boundaries in Gate 2/3.
- **Cross-compilation is not runtime portability** (validation §3.5): non-native runtime tests remain future work.

## 7. Gate 1 command checklist

```bash
go version                      # expect go1.27.5
go mod verify
gofmt -l .
go vet ./...
go test ./...
go test -race ./...
CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build ./cmd/agenrail
CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build ./cmd/agenrail
CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build ./cmd/agenrail
CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build ./cmd/agenrail
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./cmd/agenrail
```
