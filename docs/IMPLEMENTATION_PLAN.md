# Implementation plan

Implementation must follow the full acceptance criteria in `PRD.md` and `CODING_AGENT_PROMPT.md`. This is the high-level delivery sequence.

## Slice 0 — Establish facts and compatibility

- Inspect repository state and current Go/frontend conventions.
- Pin exact PocketBase, ADK Go v2, and SQLite/vector dependencies.
- Verify PocketBase database-driver integration and sqlite-vec behavior.
- Verify ADK tool invocation, event mapping, persistence, and resume behavior.
- Write compatibility evidence and update `DECISIONS.md`.

## Slice 1 — Runnable application shell

- Establish `cmd/agenrail` and application wiring.
- Import PocketBase as a library.
- Add migrations, local data directory, health endpoint, and embedded UI serving shell.
- Add repeatable local development commands and CI build.

## Slice 2 — Owner bootstrap and encryption

- Implement race-safe first-boot owner setup.
- Implement external/generated KEK handling.
- Implement AES-256-GCM envelope encryption with versioned AAD.
- Add encryption, key-loss, and reopen tests.

## Slice 3 — Client isolation and intake

- Add tenant context and scoped repository methods.
- Add clients, blueprints, token hashes, secret slots, intake links, and local file storage.
- Add cross-tenant tests for collections, routes, files, and realtime.

## Slice 4 — Gateway and policy engine

- Define connector registry and JSON schemas.
- Implement shared `ToolExecutionService`.
- Add allow/approve/deny policy, SSRF controls, idempotency, spend reservation, and audit events.
- Add durable approvals and external REST API.

## Slice 5 — Native ADK runtime

- Implement ADK adapter and Gateway-backed tools.
- Persist sessions.
- Map sanitized events to Agenrail run and tool-step records.
- Test restart, approval completion, and operation-result/resume behavior.

## Slice 6 — Operations UI and realtime

- Implement Morning Triage, Client Drawer, and Command Palette.
- Add approval and run realtime updates.
- Add heartbeat and expiry/budget alert jobs.

## Slice 7 — Knowledge and retrieval

- Implement upload validation, document extraction, chunking, embedding interface, and `VectorStore`.
- Enforce client filtering in retrieval queries.
- Add data-deletion and rebuild/indexing behavior.

## Slice 8 — Backup, offboarding, and packaging

- Implement consistent backup and verified restore.
- Implement client export, revocation, purge, and retention semantics.
- Build binaries and Docker image for the supported target matrix.
- Publish release notes, dependency notices, docs, and checksums.

## Release gate

No stable release until tenant-isolation tests, secret/log tests, connector/SSRF tests, approval replay tests, backup/restore drills, and cross-platform builds pass.
