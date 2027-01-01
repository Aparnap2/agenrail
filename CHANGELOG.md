# Changelog

All notable changes to Agenrail will be documented here.

This project is in pre-release development. No stable release has been published yet.

## Unreleased — Gates 2–5 (Gate 5 pending merge review)

- **G2-1 (PR #3):** SQLite/vector-store matrix A01–A15; ADR-0002 finalized — same-DB ncruces `v0.19.0` + sqlite-vec `v0.1.7-alpha.2` approved eligible (production wiring unchanged). Evidence: `docs/gate2-evidence/sqlite-vector/`.
- **G2-2 (PR #4):** ADK session factory/recovery/retention B01–B10 on `adk_sessions.db`; ADR-0003 accepted. Evidence: `docs/gate2-evidence/adk-sessions/`.
- **G2-3 (PR #5):** POC 3 unified execution + durable approvals C01–C15 (`internal/execution` prototype); ADR-0004 accepted. Evidence: `docs/gate2-evidence/poc3/`.
- **G2-4 (PR #6):** tenant hardening + adversarial proof D01–D14 (token lifecycle, repository-level isolation, vector filters, bootstrap/hooks, ADK Web loopback). Evidence: `docs/gate2-evidence/tenant-security/`.
- **G2-5 (exit review):** evidence index (`docs/gate2-evidence/README.md`), final whole-module capture, Gate 3 authorization request. Gate 3 remains blocked pending human review/merge and explicit authorization.
- Added `docs/testing-strategy.md` (risk-based strategy, release gates, failure-injection matrix).
- **Gate 3 (PR #9):** secure product core — envelope-encryption vault, clients/tokens/intake/files, gateway/policy/spend ledger, ADK runtime, knowledge/RAG, owner/agent/intake HTTP APIs, `doctor`/`dev-agent` commands (evidence: `docs/gate3-evidence/secure-core/`).
- **Gate 4 (PR #10):** operator experience — Morning Triage, Client Drawer, approvals/runs/secrets/knowledge surfaces, command palette, intake page, SSE realtime (evidence: `docs/gate4-evidence/operator-experience/`).
- **Gate 5 (this branch):** backup/restore with checksum manifest + key-canary verification (keys excluded), sanitized client export + dependency-ordered purge, maintenance jobs, Dockerfile, tagged release pipeline (evidence: `docs/gate5-evidence/release-readiness/`).
- Dependency guard `gate2` mode now requires the exact ADK/glebarez/GORM/ncruces/sqlite-vec pins; CI uses gate2 and cross-builds `./internal/...`.
- Earlier in this cycle: added `docs/gate2-execution-plan.md` with isolated Gate 2A–2D test tasks, missing-test inventory, decision rules, and exit criteria.
- Updated docs index, implementation plan, TODO, and changelog to reference the Gate 2 plan.
- Refreshed README, roadmap, getting-started, architecture, security, operations, agent-integration, and ADR docs for Gate 1 completion (`v0.1.0-gate1`) and Gate 2 plan-only status.
- Added `brand/agenrail-logo-dark.svg` and dark-mode logo selection for README/docs; documented brand palette/usage and refreshed SEO metadata notes.

## v0.1.0-gate1 — Gate 1 application bootstrap

- Added Go module `github.com/Aparnap2/agenrail` pinned to Go 1.27.3 (`toolchain go1.27.5`) and PocketBase `v0.40.6`.
- Added `agenrail serve` and `agenrail version` with validated `AGENRAIL_DATA_DIR`, `AGENRAIL_LISTEN_ADDR`, and `AGENRAIL_LOG_LEVEL` configuration and graceful shutdown.
- Embedded PocketBase as a library with the default pure-Go SQLite driver. PocketBase admin UI (`/_/`), installer, default REST routes, and default CLI commands are not exposed.
- Added `GET /health`, `GET /api/agenrail/v1/version`, security headers, and initial `agenrail_meta` migration.
- Added embedded Svelte 5/Vite 8 placeholder; committed `web/dist/` builds without Node.
- Added tests for config, routes, disabled PocketBase surfaces, clean data dir, restart persistence, migration idempotency, rollback/reapply, and graceful shutdown.
- Added CI workflow pinned to Go 1.27.5 with formatting, vet, unit/race tests, dependency guard, CGO-free cross-builds, and frontend checks.
- Added Phase 0 compatibility evidence package and architecture decision records.

Initial launch-kit work:

- Established provisional Agenrail product identity and positioning.
- Added product requirements and coding-agent execution prompt.
- Added architecture, security, integration, configuration, and operations documentation.
- Added provisional SVG brand assets and SEO metadata templates.
