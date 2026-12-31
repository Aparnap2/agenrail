# Changelog

All notable changes to Agenrail will be documented here.

This project is in pre-release development. No stable release has been published yet.

## Unreleased — Gate 2 planning

- Added `docs/gate2-execution-plan.md` with isolated Gate 2A–2D test tasks, missing-test inventory, decision rules, and exit criteria (planning only; no Gate 2 implementation or dependency additions).
- Updated docs index, implementation plan, and TODO to reference the Gate 2 plan.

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
