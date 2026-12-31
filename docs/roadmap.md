# Roadmap

This roadmap is a planning baseline. A feature is complete only when implementation, tests, operator documentation, and release evidence exist.

## Phase 0 — Compatibility and threat-model spikes

- Verify PocketBase custom database driver requirements against pinned module versions.
- Test sqlite-vec registration, WAL, migrations, locking, concurrency, restore, and cross-compilation.
- Verify ADK Go v2 sessions, tool invocation, callbacks/events, persistence, and restart/resume behavior.
- Test durable approvals independent of ADK experimental confirmation APIs.
- Record decisions and exact dependency versions.

## Week 1 — Secure foundation

- Go/PocketBase bootstrap.
- Owner first-boot setup.
- Master-key handling and envelope encryption.
- Migrations, tenant context, repository layer.
- Encryption and cross-tenant tests.

## Week 2 — Clients and intake

- Clients and lifecycle.
- Versioned blueprints and snapshots.
- Scoped agent tokens.
- Secret slots and client intake links.
- Secure file intake.

## Week 3 — Gateway and governance

- Connector registry and schemas.
- Shared `ToolExecutionService`.
- Native ADK tool adapter and external REST adapter.
- Policy engine, spend reservations, approval state machine.
- Runs, tool steps, idempotency, and loop controls.

## Week 4 — Operations and release

- Morning Triage, Client Drawer, Command Palette.
- SSE updates.
- Document ingestion and client-scoped retrieval.
- Backup/restore, health jobs, and offboarding.
- Cross-platform release builds and Docker image.

## Explicitly deferred

Visual workflow builder, full CRM, invoicing/GST, multi-seat enterprise RBAC, arbitrary HTTP proxying, arbitrary code execution, required S3 storage, and broad agent-runtime-specific integrations.
