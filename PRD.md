# Agenrail — Product Requirements Document

**Status:** Final v1 product specification  
**Working name:** Agenrail  
**Document version:** 1.0  
**Product type:** Self-hosted, open-source, single-binary agent operations and security control plane  
**Primary runtime:** Google Agent Development Kit (ADK) for Go v2  
**Backend:** PocketBase imported as a Go library  
**License recommendation:** Apache-2.0, subject to dependency license review

---

## 1. Executive summary

Agenrail is a self-hosted application for solo AI agencies managing approximately 1–30 active client deployments. It gives the agency owner one place to provision clients, isolate credentials and knowledge, control agent tool access, approve risky actions, monitor runs, and understand operational cost and health.

The product ships as one Go executable with its frontend embedded in the binary. It uses PocketBase as the application backend and Google ADK Go as the primary native agent runtime. It also exposes a stable, authenticated HTTP tool gateway so agents running outside the application can use the same client-scoped tools and policies.

The product is not an agent builder, workflow canvas, general CRM, billing system, or replacement for every agent framework. Its job is to govern and operate agents across client boundaries.

### Product promise

> One self-hosted binary to provision, secure, govern, and monitor AI agents across every client in a solo agency.

### Product category

**Multi-client Agent Operations & Security Control Plane.**

The product's differentiation is the combination of:

1. Client-scoped identity, secrets, files, and knowledge.
2. A managed tool gateway with enforceable allowlists and credential injection.
3. Durable human approval for risky actions.
4. Spend reservation, run history, and operational triage.
5. A compact self-hosted deployment that a solo operator can maintain.

---

## 2. Target customer and problem

### 2.1 Ideal customer profile

- Solo AI agency owner or a very small technical agency.
- Approximately 1–30 active client deployments.
- Operates agents built with Go, Python, JavaScript/TypeScript, n8n, or other frameworks.
- Comfortable self-hosting on a VPS or local server.
- Needs clear separation between client credentials, documents, agent permissions, and execution records.
- Does not want to maintain a large enterprise platform.

### 2.2 Primary user

**Workspace owner / operator (solo AI agency).** One owner account is supported in v1. Multi-seat roles and enterprise RBAC are explicitly out of scope.

### 2.3 Current pain

The owner currently spreads client operations across password managers, spreadsheets, cloud drives, intake forms, automation logs, chat messages, and provider dashboards. The result is poor tenant separation, delayed detection of failures, unclear permission boundaries, and no consistent approval or spend control.

### 2.4 Jobs to be done

- Create a new client environment from a reusable service blueprint.
- Collect credentials and documents without exchanging secrets over email or chat.
- Give an agent only the specific tools and client resources it needs.
- Require owner approval before sensitive actions.
- See failed runs, blocked actions, missing heartbeats, expiring credentials, and budget warnings in one place.
- Offboard a client with a controlled export, revocation, and deletion workflow.

---

## 3. Product principles

1. **Client-first, not agent-first.** The client is the root of identity, data ownership, policy, and operational views.
2. **Control plane, not workflow engine.** Agents and workflows can be authored elsewhere. This product governs their access and operations.
3. **Gateway is the security boundary.** Any action requiring governance must pass through the Agenrail Gateway. Agents must not receive raw client provider credentials.
4. **ADK is the native runtime, not the product boundary.** ADK Go is the first-class in-process runtime. External agents can use the same versioned HTTP gateway.
5. **Durable approvals.** Approval state lives in the Agenrail database and survives restarts. An in-memory callback or development UI is never the source of truth.
6. **Fail closed.** Unknown tools, invalid credentials, expired tokens, invalid policy, and unmetered high-risk actions are denied or sent to approval according to explicit policy; they are never silently permitted.
7. **One operator, low maintenance.** Prefer boring dependencies, narrow interfaces, small domain modules, explicit migrations, and a small number of deployable processes.
8. **No false security guarantees.** Document what encryption, deletion, spend caps, and backup protection actually guarantee.

---

## 4. Scope

### 4.1 V1 includes

- Single agency workspace and single owner account.
- First-boot owner setup and currency selection.
- Client CRUD and lifecycle states.
- Versioned blueprints with configuration snapshots.
- Client-scoped agent tokens with hashing, scopes, expiry, and revocation.
- Client-scoped encrypted secret vault with envelope encryption.
- Expiring, revocable, scoped client intake links.
- Local document uploads, extraction, chunking, embedding, and client-filtered retrieval.
- Google ADK Go v2 as the primary native agent execution runtime.
- A stable REST tool gateway for external agents.
- Connector registry and structured tool execution.
- Tool allowlists, argument validation, risk classification, spend checks, and approvals.
- Durable run and tool-step records.
- Loop/failure guardrails and heartbeats.
- Morning Triage dashboard and client detail drawer.
- PocketBase realtime updates for approvals and run status.
- Daily backups, restore procedure, key-backup warning, and operational health checks.
- Linux, macOS, Windows builds and one Docker image.
- Production frontend embedded through `//go:embed`.

### 4.2 Explicit v1 non-goals

- Visual workflow or node canvas.
- General-purpose agent authoring studio.
- Full CRM, pipeline management, proposals, contracts, or client messaging suite.
- Invoicing, GST, accounting, or payment collection.
- Multi-seat enterprise RBAC, teams, or delegated administrators.
- Hosted SaaS control plane operated by the vendor.
- Arbitrary unrestricted HTTP proxying.
- Arbitrary code execution or shell tools.
- Full support for every agent framework's private runtime APIs.
- S3 as a required v1 file backend; local filesystem is the default. Keep a storage interface for future S3 support.
- Guaranteed hard spend caps for providers/tools that do not expose a reliable preflight estimate or usage measurement.

---

## 5. Product architecture and technology decisions

### 5.1 High-level architecture

```text
                         Workspace Owner
                              |
                    Embedded Svelte UI
                              |
                   PocketBase application
                auth / collections / hooks / SSE
                              |
      +-----------------------+------------------------+
      |                       |                        |
 Client & Blueprint      Security Services       Operations Services
      |                       |                        |
      |                 Secret Vault               Runs & Tool Steps
      |                 Policy Engine              Spend Ledger
      |                 Approval Engine            Heartbeats
      |                 Agent Gateway              Audit Events
      |                       |                        |
      +-----------------------+------------------------+
                              |
                       Tool Execution API
                              |
                 +------------+-------------+
                 |                          |
          Native ADK Go Runtime       External Agents
          (in-process, v1 primary)    (versioned REST API)
                 |                          |
                 +------------+-------------+
                              |
                      Connector Registry
                              |
                Approved third-party providers
```

### 5.2 Backend and application framework

- Use PocketBase as an imported Go library, not a fork.
- Use PocketBase collections, authentication, migrations, custom routes, hooks, and realtime features where appropriate.
- Register custom routes through the documented `app.OnServe()` lifecycle.
- Register recurring work through `app.Cron()` or a narrowly scoped application scheduler.
- Keep domain logic in ordinary Go services; HTTP handlers and PocketBase hooks must be thin adapters.
- Pin a tested PocketBase release. PocketBase is pre-v1 and its documentation warns that backward compatibility is not guaranteed. Every upgrade must include changelog review, backup/restore verification, and migration tests.

### 5.3 Native agent runtime

- Google ADK Go v2 is the primary native agent runtime in v1.
- The application creates and runs approved native agents through ADK's documented Go APIs.
- Register Agenrail Gateway-backed ADK tools. Those tools call the same internal `ToolExecutionService` used by the external REST gateway; native calls should not make unnecessary loopback HTTP requests.
- Treat ADK events as runtime instrumentation. Map relevant lifecycle and tool events into Agenrail's own `agent_runs`, `tool_steps`, spend, and audit records.
- Persist the ADK session state needed for restart/recovery. Determine the correct session service through a compatibility spike. Do not assume ADK's default in-memory session service is production persistence.
- Do not store provider secrets in ADK session state, agent instructions, prompts, tool arguments, or event logs.
- Bind immutable server-derived tenant identity to each execution context. Never accept `client_id` from agent-supplied tool arguments as the authority for access.
- Keep an internal `AgentRuntime` interface so future runtimes can be added without rewriting policy, tools, or run records.

### 5.4 ADK Web debug interface

- ADK Web is for local development and debugging only.
- It must not be exposed as the production owner dashboard or public management surface.
- Provide a development command or build-tagged executable mode to launch the ADK Web/API experience for local agent testing.
- Bind the debug server to localhost by default. If remote debugging is ever added, require explicit opt-in and strong authentication.
- The production UI remains Agenrail's embedded Svelte application.
- Do not assume ADK's web launcher is a drop-in PocketBase route; integrate it as a separate local development mode unless the current documented API supports a safe embedded integration.

### 5.5 Frontend

- Svelte + TypeScript + Vite.
- Build to `web/dist` (or equivalent) and embed in the Go binary with `//go:embed`.
- Serve the production SPA from PocketBase's HTTP router.
- The UI must not contain tenant authorization logic as the only enforcement mechanism. Backend authorization is authoritative.

### 5.6 Database and vector storage

- PocketBase's default pure-Go SQLite driver is the reliability baseline.
- Preferred vector implementation is sqlite-vec through the ncruces Go bindings, behind a `VectorStore` interface.
- Before replacing PocketBase's default SQLite driver, run a compatibility spike covering both PocketBase databases (`data.db` and `auxiliary.db`), migrations, WAL mode, file locking, concurrent reads/writes, realtime, backup/restore, and cross-compilation.
- If the ncruces driver passes all required tests, it may be used as PocketBase's custom driver through the documented `DBConnect` configuration.
- If it fails any required test, retain PocketBase's default driver and use a separate local `vectors.db` backed by the ncruces/sqlite-vec combination. This remains a single-binary, self-hosted product. Enforce tenant filtering in the vector query itself, not just after retrieving results.
- Do not add CGO as a hidden requirement for release builds.
- Limit database connection pools and write transactions intentionally. Never hold a write transaction while calling an external provider or waiting for a human approval.
- Token streaming is buffered in memory; write completed, sanitized execution events rather than one database row per token.

### 5.7 File storage

- Local filesystem storage under the application data directory is the v1 implementation.
- Use opaque generated file names, safe path handling, size limits, MIME sniffing, and file authorization on every download.
- Do not trust original file names as paths.
- Define a `FileStore` interface so S3 can be added later without changing domain code.

---

## 6. Core user journeys

### 6.1 First boot

1. Owner starts the binary.
2. The app creates or opens the application data directory.
3. The app reads `AGENRAIL_MASTER_KEY`; if absent, it generates a cryptographically random 32-byte key and writes it atomically to `pb_data/.master.key` with restrictive permissions.
4. The owner visits the first-boot page and submits email, password, and agency currency.
5. A race-safe, one-time bootstrap creates the owner account and workspace settings.
6. The UI displays a persistent warning until the owner acknowledges the need to back up the master key securely.
7. The owner is routed to Morning Triage.

Acceptance criteria:
- Setup is possible without editing an `.env` file.
- Only one initial owner can be created.
- Bootstrap cannot be repeated after successful creation.
- Key creation is atomic and fails closed if permissions cannot be secured.
- A restart with the same data directory and key can decrypt existing secrets.
- A missing or changed key produces a clear recovery error; the application must not silently replace the key and make secrets appear valid.

### 6.2 Create a client from a blueprint

1. Owner selects Create Client.
2. Owner selects one starter blueprint.
3. Owner enters client name, optional slug, and spend cap.
4. The app clones a versioned blueprint snapshot into a client-specific configuration.
5. The app creates the client, scoped agent token, required secret slots, policy snapshot, and intake link.
6. Owner copies the one-time intake URL and sends it to the client.

Starter blueprints:
- Lead Qualification.
- Support RAG.
- Booking Follow-Up.

Blueprints must declare required secret slots, allowed tools, approval rules, intake checklist, default heartbeat window, and optional sample agent configuration.

### 6.3 Client intake

1. Client opens an unguessable, expiring, revocable intake URL.
2. Server validates a hashed token, expiry, scope, and use state.
3. Client uploads approved documents and submits required credentials through TLS.
4. Secret values are encrypted immediately and never returned to the browser after save.
5. Intake token can be revoked or expire automatically.
6. The owner sees intake completion and indexing status.

Intake pages must not expose client records, other secrets, owner data, or other clients' information.

### 6.4 Agent execution

1. A native ADK agent or external agent submits a tool request.
2. Server authenticates the agent token and resolves the client from the token record.
3. Server validates tool name, scope, arguments, client policy, budget, and connector state.
4. Server denies, queues for approval, or executes.
5. For execution, the gateway decrypts the required secret in memory and injects it into the approved connector request.
6. Gateway sanitizes the result, writes tool-step and spend records, and returns a bounded result to the agent.
7. The agent continues or completes its run.

### 6.5 Human approval

1. A sensitive action creates a durable pending approval before execution.
2. The gateway returns an operation/approval identifier and does not call the upstream provider.
3. PocketBase realtime notifies the owner UI.
4. Owner inspects a sanitized payload preview and approves or rejects.
5. Approval decision is persisted with owner identity, timestamp, policy version, expiry, and payload digest.
6. The execution worker revalidates the approval, tool policy, credential state, budget reservation, and idempotency key before calling the provider.
7. Result is recorded and made available to the run.

The control plane must not assume it can pause and resume an arbitrary external framework's internal reasoning loop. External agents use an explicit asynchronous operation contract. Native ADK integration should use the documented Go long-running tool/event mechanisms where compatible, but Agenrail's database remains the source of truth for approval state. If ADK's resume semantics do not map cleanly, implement an explicit second-turn/result-resume contract. Do not rely solely on experimental ADK tool confirmation.

### 6.6 Offboard a client

1. Owner initiates Export & Purge and confirms the client slug.
2. App creates a sanitized export of configuration, documents, and permitted non-secret logs.
3. App revokes all client agent tokens and intake links.
4. App prevents new runs and executions.
5. App deletes live secrets and wrapped DEKs, document files, vector records, and client operational records according to the selected retention policy.
6. App records a purge audit event that does not include secrets.
7. App reports what was deleted and what remains in historical backups until backup expiry.

Do not claim immediate absolute cryptographic erasure if older backups still contain wrapped keys or data. Backup retention must be explicit.

---

## 7. Functional requirements

Priority definitions: **P0** = required for v1 launch; **P1** = important but may follow initial usable release; **P2** = later.

### 7.1 Workspace and authentication

| ID | Priority | Requirement |
|---|---|---|
| AUTH-01 | P0 | One-time owner bootstrap with email/password and default currency. |
| AUTH-02 | P0 | Owner authentication through PocketBase auth. |
| AUTH-03 | P0 | Owner-only routes for clients, secrets, approvals, audit, and settings. |
| AUTH-04 | P0 | Rate-limit login and bootstrap endpoints. |
| AUTH-05 | P0 | Do not expose PocketBase superuser/admin interfaces as the product UI. |

### 7.2 Clients and blueprints

| ID | Priority | Requirement |
|---|---|---|
| CLI-01 | P0 | Create, read, update, pause, resume, and offboard clients. |
| CLI-02 | P0 | Enforce lifecycle: intake, building, live, paused, offboarded. |
| CLI-03 | P0 | Clone a versioned blueprint into an immutable initial client snapshot. |
| CLI-04 | P0 | Client slug is unique and immutable after creation unless an explicit safe migration is implemented. |
| CLI-05 | P0 | Store client spend cap and currency context. |
| CLI-06 | P1 | Support blueprint export/import as validated JSON. |

Starter blueprints must ship with sensible, explicit policies. Dangerous tools are denied by default. A blueprint is a template, not a permanent policy override: the owner may customize a client's snapshot.

### 7.3 Agent tokens

| ID | Priority | Requirement |
|---|---|---|
| TOK-01 | P0 | Generate high-entropy opaque bearer tokens; store only a strong hash. |
| TOK-02 | P0 | Show the plaintext token only once at creation/rotation. |
| TOK-03 | P0 | Support multiple tokens per client with label, scopes, created/last-used/expiry/revocation metadata. |
| TOK-04 | P0 | Resolve client identity from the token record, never from request-supplied `client_id`. |
| TOK-05 | P0 | Revocation takes effect on the next authenticated request. |
| TOK-06 | P0 | Never write token values to logs, run records, analytics, or exports. |

### 7.4 Secret vault

| ID | Priority | Requirement |
|---|---|---|
| SEC-01 | P0 | Encrypt each secret value with a unique random 32-byte DEK using AES-256-GCM. |
| SEC-02 | P0 | Wrap each DEK using a 32-byte KEK using AES-256-GCM. |
| SEC-03 | P0 | Use versioned, record-bound AAD for secret ciphertext and wrapped DEK. |
| SEC-04 | P0 | Store ciphertext, nonce, wrapped DEK, wrapping nonce, key version, AAD version, slot, timestamps, and expiry. |
| SEC-05 | P0 | Support `AGENRAIL_MASTER_KEY`; generate and persist a key on first boot when absent. |
| SEC-06 | P0 | Apply restrictive file permissions and atomic key-file creation. |
| SEC-07 | P0 | Never expose decrypted secrets through API responses or frontend state after save. |
| SEC-08 | P0 | Decrypt only inside a connector execution boundary and minimize plaintext lifetime. |
| SEC-09 | P0 | Provide a secret test/verification operation that never returns the secret. |
| SEC-10 | P1 | Support key rotation and secret rewrapping. |

Recommended AAD format (versioned; implementation may refine it consistently):

```text
v1:client_secrets:value:{client_id}:{secret_id}
v1:client_secrets:dek:{client_id}:{secret_id}
```

Key handling constraints:
- The auto-generated key stored next to the database protects against database-only disclosure, not full host/filesystem compromise.
- Support externally supplied master key for production deployments.
- Never include `.master.key` in an ordinary backup archive beside encrypted database contents.
- Explain that backup restoration requires the matching master key.
- Go cannot guarantee erasure of every copy of a secret from memory. Minimize copies, prefer byte buffers over strings where practical, clear buffers best-effort, and never claim guaranteed memory zeroization.

### 7.5 Intake links and files

| ID | Priority | Requirement |
|---|---|---|
| IN-01 | P0 | Generate cryptographically random, hashed, expiring, revocable single-client intake tokens. |
| IN-02 | P0 | Scope links to specified upload and secret slots. |
| IN-03 | P0 | Support file type, size, and count limits. |
| IN-04 | P0 | Sanitize names and use opaque server-generated storage paths. |
| IN-05 | P0 | Authorize every file read/download against owner or client scope. |
| IN-06 | P0 | Track upload and indexing status. |
| IN-07 | P1 | Allow owner to regenerate or revoke intake links. |

### 7.6 Agent gateway and connectors

The v1 gateway must execute named, typed tools, not arbitrary upstream URLs.

| ID | Priority | Requirement |
|---|---|---|
| GW-01 | P0 | Provide a versioned REST API for external agents. |
| GW-02 | P0 | Expose the same internal tool execution service to ADK tools and HTTP agents. |
| GW-03 | P0 | Enforce token scope, client policy, tool allowlist, and argument schema. |
| GW-04 | P0 | Connector registry specifies provider, approved domains/endpoints, methods, required secret slots, schema, risk, timeouts, response sanitization, and cost policy. |
| GW-05 | P0 | Deny unknown tools and unknown connector endpoints. |
| GW-06 | P0 | Prevent SSRF: no agent-controlled URL, host, port, redirect target, or arbitrary header forwarding. |
| GW-07 | P0 | Never return provider credentials or raw sensitive headers to the agent. |
| GW-08 | P0 | Enforce bounded request/response sizes and timeouts. |
| GW-09 | P0 | Support idempotency keys for side-effecting requests. |
| GW-10 | P0 | Record outcome, latency, sanitized error, and cost metadata. |
| GW-11 | P1 | Support connector health checks and explicit verification. |

Initial connector set should be small and demonstrative, not a broad integration catalog. At minimum, implement a safe `knowledge.search` connector and a mock/test connector demonstrating a side effect behind approval. Real provider connectors can be added as separate, tested modules.

### 7.7 Policies and approvals

| ID | Priority | Requirement |
|---|---|---|
| POL-01 | P0 | Tool-level policy: allow, require approval, deny. |
| POL-02 | P0 | Default deny for unconfigured tools. |
| POL-03 | P0 | Validate arguments against connector schema before policy/execution. |
| POL-04 | P0 | Store a sanitized payload preview and canonical payload digest for approval. |
| POL-05 | P0 | Approval has expiry, state, owner decision, timestamp, policy version, and execution linkage. |
| POL-06 | P0 | Reject expired or already-consumed approvals. |
| POL-07 | P0 | Revalidate policy, budget, token, client state, secret expiry, and payload digest at execution time. |
| POL-08 | P0 | An approval cannot be replayed with changed arguments. |
| POL-09 | P0 | Persist approval before notifying or executing. |
| POL-10 | P0 | Approval/rejection actions are owner-authenticated and audited. |

### 7.8 Spend and budget controls

| ID | Priority | Requirement |
|---|---|---|
| BUD-01 | P0 | Maintain append-only spend ledger entries for reservation, release, adjustment, and actual usage. |
| BUD-02 | P0 | Reserve known/quoted maximum cost atomically before side effects. |
| BUD-03 | P0 | Prevent concurrent requests from overspending through transactional reservation. |
| BUD-04 | P0 | Record estimated and actual amounts separately. |
| BUD-05 | P0 | Track source currency and workspace/client budget currency; do not silently invent FX conversions. |
| BUD-06 | P0 | Show 80% warning and cap reached state. |
| BUD-07 | P0 | For unknown cost, follow explicit per-tool policy: deny, require approval, or allow with an acknowledged unmetered status. |
| BUD-08 | P1 | Add provider-specific token/usage pricing adapters. |

The product must distinguish **estimated**, **reserved**, and **actual/reported** cost. Do not label an estimate as a billable actual. A hard cap can only be claimed where the system can reliably quote/reserve or measure cost.

### 7.9 Runs, events, and health

| ID | Priority | Requirement |
|---|---|---|
| RUN-01 | P0 | Create an `agent_runs` record for each execution. |
| RUN-02 | P0 | Store tool-step lifecycle and sanitized details. |
| RUN-03 | P0 | Track states: running, waiting_approval, succeeded, failed, loop_stopped, canceled. |
| RUN-04 | P0 | Track each tool step: requested, waiting_approval, approved, executing, succeeded, failed, rejected, expired. |
| RUN-05 | P0 | Persist completed tool events, not token-by-token writes. |
| RUN-06 | P0 | Stop repeated identical failing tool execution after configurable threshold (default 3) within one run. |
| RUN-07 | P0 | Include idempotency and duplicate execution protection. |
| RUN-08 | P0 | Accept signed or token-authenticated heartbeats and calculate missed heartbeat status. |
| RUN-09 | P0 | Stream state changes through PocketBase realtime/SSE. |
| RUN-10 | P0 | Keep ADK runtime session IDs linked to Agenrail run records, without making ADK event history the only audit log. |

### 7.10 Client knowledge and RAG

| ID | Priority | Requirement |
|---|---|---|
| RAG-01 | P0 | Ingest PDF, TXT, Markdown, and common text-based documents within configured limits. |
| RAG-02 | P0 | Extract text, chunk, embed through a pluggable embedding provider, and store metadata. |
| RAG-03 | P0 | Every chunk and vector is tied to exactly one client and source document. |
| RAG-04 | P0 | Apply `client_id` filtering inside the vector search query. |
| RAG-05 | P0 | Return source document and chunk metadata with retrieval results. |
| RAG-06 | P0 | Support document deletion and corresponding chunk/vector deletion. |
| RAG-07 | P0 | Track indexing failures and retry safely. |
| RAG-08 | P1 | Add OCR only as a separately controlled capability; it is not required for v1. |

Embedding provider API keys are agency-level configuration or a client secret according to the provider contract. The system must not assume that every client's provider key is the embedding key.

### 7.11 Triage and UI

| ID | Priority | Requirement |
|---|---|---|
| UI-01 | P0 | Morning Triage is the default authenticated screen. |
| UI-02 | P0 | Action queue appears above client health table. |
| UI-03 | P0 | Queue includes pending approvals, failed/loop-stopped runs, missing heartbeats, expiring secrets, and clients above 80% budget. |
| UI-04 | P0 | Client detail drawer contains Overview, Secrets, Knowledge, Runs, and Approvals tabs. |
| UI-05 | P0 | Global command palette opens with Cmd+K/Ctrl+K. |
| UI-06 | P0 | Realtime changes update approval/run state without full page refresh. |
| UI-07 | P0 | Secrets are masked; plaintext is never shown again after initial intake/save. |
| UI-08 | P0 | All destructive operations require explicit confirmation. |
| UI-09 | P1 | Empty states include next actions, not decorative charts. |

### 7.12 Backup, restore, and offboarding

| ID | Priority | Requirement |
|---|---|---|
| OPS-01 | P0 | Create daily consistent backups of databases and client files. |
| OPS-02 | P0 | Provide documented restore procedure and automated restore test. |
| OPS-03 | P0 | Do not package the master key beside encrypted data by default. |
| OPS-04 | P0 | Warn that restoring encrypted secrets requires the matching external/key-file backup. |
| OPS-05 | P0 | Track backup success/failure in triage. |
| OPS-06 | P0 | Offboarding revokes tokens and intake links before purge. |
| OPS-07 | P0 | Export excludes plaintext secrets and bearer tokens. |
| OPS-08 | P0 | Purge report distinguishes live deletion from backup retention. |

---

## 8. Data model

All client-owned records must contain a non-null `client_id` relation or an equivalent enforced ownership path. Workspace-level records are explicitly marked as owner/workspace-owned (not client data) and must never be confused with client data.

Recommended collections/tables:

| Entity | Important fields |
|---|---|
| `agenrail_settings` | workspace name, default currency, setup state, key-backup acknowledgement, created_at |
| `agenrail_owners` | PocketBase auth fields; single owner constraint |
| `blueprints` | slug, name, version, schema JSON, required slots, tools, risk policies, intake checklist, heartbeat window, active flag |
| `clients` | name, slug, lifecycle, blueprint reference/version, policy snapshot, currency, spend cap, cached spend aggregates, created_at |
| `agent_tokens` | client_id, token_hash, prefix, label, scopes, expires_at, last_used_at, revoked_at |
| `client_secrets` | client_id, slot, ciphertext, nonce, wrapped_dek, dek_nonce, key_version, aad_version, expires_at, last_verified_at |
| `intake_links` | client_id, token_hash, scope JSON, expires_at, max_uses/used_at, revoked_at |
| `client_docs` | client_id, storage_key, original_name, content_type, size, checksum, indexing_status, created_at |
| `client_doc_chunks` | client_id, document_id, chunk_index, text or protected text reference, metadata, vector_id |
| `agent_runs` | client_id, runtime, agent_id, runtime_session_id, status, started_at, finished_at, error_summary, estimated/reserved/actual cost |
| `tool_steps` | client_id, run_id, tool, status, sanitized_arguments, payload_digest, latency_ms, cost metadata, error_summary, idempotency_key |
| `pending_approvals` | client_id, run_id, tool_step_id, payload_preview, payload_digest, policy_version, status, expires_at, decided_by, decided_at |
| `spend_ledger` | client_id, run_id, tool_step_id, entry_type, amount, currency, provider_currency, external_usage_id, created_at |
| `audit_events` | client_id nullable for agency-wide events, actor_type, actor_id, action, target_type, target_id, sanitized metadata, created_at |
| `agent_heartbeats` | client_id, token_id/agent_id, last_seen_at, expected_interval, status |

### Data model rules

- Use foreign keys or equivalent referential constraints where supported.
- Add indexes for client-scoped list queries, status queues, expiry checks, and run timelines.
- Use UTC timestamps in storage.
- Avoid storing full raw tool payloads if they may contain PII or secrets. Store only necessary sanitized previews and digests.
- `clients.spend_used` is a cache/aggregate, never the ledger source of truth.
- Do not cascade-delete client data until the export and purge workflow has completed successfully.
- Keep blueprint snapshots immutable once assigned to a client; changes require an explicit client policy update.

---

## 9. API contracts

All APIs are versioned. PocketBase owner routes require owner authentication. Agent routes require a scoped bearer token. Intake routes require a narrowly scoped intake token.

### 9.1 Owner-facing routes

Indicative routes (use PocketBase conventions and consistent naming):

```text
POST   /api/agency/bootstrap
GET    /api/agency/bootstrap/status
GET    /api/agency/settings
PATCH  /api/agency/settings

GET    /api/clients
POST   /api/clients
GET    /api/clients/{clientID}
PATCH  /api/clients/{clientID}
POST   /api/clients/{clientID}/pause
POST   /api/clients/{clientID}/resume
POST   /api/clients/{clientID}/tokens
POST   /api/clients/{clientID}/intake-links
POST   /api/clients/{clientID}/export-purge

GET    /api/clients/{clientID}/secrets
POST   /api/clients/{clientID}/secrets
POST   /api/clients/{clientID}/secrets/{secretID}/verify

GET    /api/approvals
POST   /api/approvals/{approvalID}/approve
POST   /api/approvals/{approvalID}/reject

GET    /api/runs
GET    /api/runs/{runID}
GET    /api/clients/{clientID}/documents
POST   /api/clients/{clientID}/documents
DELETE /api/clients/{clientID}/documents/{documentID}
```

### 9.2 Agent-facing routes

```text
POST /api/agent/v1/runs
POST /api/agent/v1/tool-executions
GET  /api/agent/v1/tool-executions/{executionID}
POST /api/agent/v1/heartbeats
POST /api/agent/v1/runs/{runID}/complete
```

Example tool request:

```json
{
  "run_id": "run_123",
  "idempotency_key": "op_456",
  "tool": "whatsapp.send_message",
  "arguments": {
    "recipient": "+910000000000",
    "message": "Your appointment is confirmed."
  }
}
```

The client is resolved from the bearer token. The API must reject a `client_id` field if supplied as an authority; it must not trust it to select tenant context.

For approval-required or asynchronous operations, return `202 Accepted` with an opaque execution/approval ID and an explicit status URL. Never keep a database transaction open while awaiting owner action.

### 9.3 Tool execution contract

A tool definition must specify:
- Stable tool name and version.
- Description and JSON schema for arguments.
- Required secret slots.
- Allowed HTTP domain, path, and method(s), if calling an external provider.
- Risk level and default policy.
- Timeout, retry, and size limits.
- Response sanitizer.
- Cost behavior: fixed, quoted, reported-after-call, or unknown.
- Idempotency semantics.

No connector may accept arbitrary agent-controlled URLs or arbitrary outbound headers.

---

## 10. Security and threat model

### 10.1 Tenant isolation invariants

- Every client-owned collection and file has an explicit client owner.
- Client identity is derived from a verified owner session, agent token, or intake token.
- Agent requests cannot pick or override their `client_id`.
- Every repository/service method that reads or writes client data receives an authorized tenant context.
- Vector search includes the tenant filter inside the query.
- File downloads are separately authorized.
- Realtime subscriptions are owner-authorized; agent tokens cannot subscribe to owner events.
- Tests attempt cross-client ID substitution across every API family.

### 10.2 Secret handling

- AES-256-GCM with a unique DEK per secret.
- KEK from `AGENRAIL_MASTER_KEY` or generated 32-byte key file.
- Versioned AAD binds ciphertext to the record, client, and field purpose.
- Secrets are decrypted only after token, tenant, connector, policy, and budget checks.
- Plaintext is injected only into the connector's approved auth field.
- Strip provider authorization headers and sensitive response fields before logging/returning.
- Do not log request headers, secret values, token strings, or raw untrusted payloads.
- Keep the master key outside ordinary database backups.

### 10.3 Gateway and network security

- No unrestricted URL proxy.
- No arbitrary redirect following; if redirects are allowed for a connector, validate every redirect target against the connector's domain allowlist.
- Deny private, loopback, link-local, metadata, and reserved IP ranges unless a connector explicitly requires a safe internal target and has a narrowly documented configuration.
- DNS resolution and redirect behavior must not permit SSRF.
- Set timeouts, response size caps, and content-type restrictions.
- Do not allow user-supplied `Host`, `Authorization`, proxy, or hop-by-hop headers.

### 10.4 Approval integrity

- Persist request payload digest and exact policy version.
- Approval is tied to a specific immutable payload digest.
- Revalidate current client state, token, tool policy, budget, and secret status immediately before execution.
- Approval is single-use and expires.
- Repeated approval requests are idempotent.
- External side effects require idempotency keys where supported.

### 10.5 Audit and privacy

- Append-only audit events for security-sensitive actions.
- Sanitize metadata before persistence.
- Retention configuration must be documented.
- Tool arguments may contain personal information; store only what is needed for operations and support redaction/retention.
- Export must exclude raw secrets, wrapped DEKs, bearer tokens, and unnecessary private state.

### 10.6 Known limits

- A master key stored on the same host as the database does not protect against full host compromise.
- Deleting a live wrapped DEK does not erase copies in historical backups.
- Best-effort memory clearing is not a guarantee that all plaintext copies are removed from process memory.
- Spend caps cannot be hard guarantees for unmetered providers or actions that do not provide a trustworthy preflight estimate.
- Agenrail can only govern actions routed through its gateway. Agents with direct provider credentials or unrestricted direct provider access can bypass the policy layer.

---

## 11. Background jobs and realtime

Use PocketBase realtime/SSE for UI updates where supported. Use cron jobs for bounded maintenance work.

Required jobs:
- Detect stale/missing agent heartbeats.
- Detect expiring secrets and intake links.
- Recalculate budget warning aggregates from the ledger.
- Perform daily backup and record status.
- Clean expired temporary uploads and expired approval records according to retention rules.
- Retry failed document indexing with bounded attempts.
- Detect stuck `executing` steps and mark them for recovery/reconciliation; do not blindly repeat side effects.

All jobs must be idempotent, observable, and safe to run after restart. Do not call external provider APIs while holding SQLite write transactions.

---

## 12. UX requirements

### 12.1 Surface A: Morning Triage

Default landing page. Action queue appears above a compact client health table.

Action queue priority:
1. Security and execution failures.
2. Pending high-risk approvals.
3. Failed or loop-stopped runs.
4. Missing heartbeats.
5. Expiring secrets.
6. Clients above 80% of configured budget.

Client health table columns:
- Client.
- Lifecycle state.
- Agent status.
- Last heartbeat.
- Spend used / cap.
- Pending approvals.
- Last run / latest error.

Avoid dashboard clutter. Charts are secondary to actionable work.

### 12.2 Surface B: Client detail drawer

Five tabs:

- **Overview:** lifecycle, blueprint/version, agent status, budget, heartbeat.
- **Secrets:** masked slots, expiry, verification, rotate, intake link.
- **Knowledge:** documents, indexing status, chunk count, delete/reindex.
- **Runs:** timeline, tool steps, latency, cost, errors, runtime/session reference.
- **Approvals:** pending requests and decision history.

### 12.3 Surface C: Global command palette

Open with Cmd+K / Ctrl+K. Initial actions:
- Create client.
- Search/open client.
- Open pending approvals.
- Generate intake link.
- Pause/resume client.
- Rotate agent token.
- View failed runs.
- Open settings.

### 12.4 Client intake page

A separate token-protected public page. It is not a fourth internal owner surface. It should show only the checklist, required credential slots, file upload controls, and submission status for the single client and scope bound to the link.

---

## 13. Non-functional requirements and launch metrics

| Metric | V1 target / definition |
|---|---|
| Cold startup | Under 10 seconds on a documented reference VPS, excluding first-time download and optional embedding warm-up. |
| First client ready | Under 60 seconds using a bundled blueprint, excluding time spent by a client entering credentials or uploading files. |
| Idle memory | Target under 100 MB on a documented reference VPS; benchmark and report rather than promise universally. |
| Agent policy overhead | Target under 50 ms P95 for local authorization/policy checks, excluding model/provider network latency. |
| Cross-tenant tests | 100% pass for the defined isolation test matrix. |
| Unauthorized tool actions | Zero successful execution in adversarial integration tests. |
| Sensitive action approvals | 100% pass through policy evaluation before side effect. |
| Secret leakage tests | Zero known secret/token values in logs, exported records, or tool responses. |
| Backup recovery | Repeated restore test with matching master key succeeds. |
| Token revocation | Takes effect on the next request after committed revocation. |

Performance numbers must include hardware, dataset size, vector count, concurrency, and build version. Ten clients alone is not a workload definition.

---

## 14. Packaging, deployment, and release

- Go executable is the primary distribution artifact.
- Embed built frontend assets using `//go:embed`.
- Provide Linux, macOS, and Windows binaries for agreed architectures.
- Provide one Docker image with a persistent mounted data directory.
- No required external database server.
- No required Node.js runtime in production.
- No required CGO in release builds.
- Support `AGENRAIL_MASTER_KEY`, `AGENRAIL_DATA_DIR`, `AGENRAIL_LISTEN_ADDR`, and documented model/embedding provider settings.
- Provide `agenrail serve`, `agenrail version`, `agenrail doctor`, and a local-only `agenrail dev-agent` (or equivalent) command where practical.
- Pin Go module dependencies. Do not run `go get -u` as an unreviewed release step.
- Build reproducibly in CI and run dependency/license scanning.

### PocketBase upgrade policy

PocketBase is pre-v1. Pin a known working version, read every upgrade changelog, back up before upgrade, and run migrations plus restore tests against a copy of real-shape data. Do not automatically upgrade PocketBase on startup.

### ADK upgrade policy

Pin `google.golang.org/adk/v2` to a tested release. Check the tagged module's `go.mod` for its actual Go version requirement. Official ADK documentation and repository metadata may not always show identical minimum Go versions; the pinned release and CI build are authoritative.

---

## 15. Delivery plan

### Phase 0 — Compatibility and threat-model spikes

Deliver short, executable proofs before the main build:
- ADK Go v2 agent with one custom tool.
- ADK event/session mapping to an Agenrail run.
- Durable approval pause/resume proof.
- PocketBase custom database driver test or documented fallback.
- sqlite-vec ncruces proof with isolated tenant queries.
- Backup/restore proof with master key external to archive.

Exit: short ADRs record decisions, tested dependency versions, commands, and known limitations.

### Week 1 — Secure foundation

- Go application importing PocketBase.
- Owner bootstrap.
- Master key lifecycle and envelope encryption.
- Initial schema/migrations.
- Tenant context, repository boundaries, and cross-tenant tests.
- ADK runtime spike and persistent session decision.

Exit: owner can sign in; a test secret survives restart and decrypts only for the correct record/client; tenant isolation tests pass.

### Week 2 — Clients and intake

- Client lifecycle and blueprints.
- Versioned blueprint snapshots.
- Agent token issuance/revocation.
- Intake links.
- Secret slots and file upload.
- Starter blueprints.

Exit: owner can create a client, collect a secret securely, upload a file, and issue an agent token.

### Week 3 — Agent gateway and governance

- Connector registry.
- ADK tool wrappers.
- External-agent REST contract.
- Policy engine.
- Approval state machine.
- Spend ledger and reservations.
- Loop breaker, idempotency, run/tool-step persistence.
- Heartbeat API.

Exit: an ADK agent and an external test client can use the same governed tool; forbidden actions are denied; sensitive actions wait for approval and cannot execute before approval.

### Week 4 — Operations, RAG, and release

- Document extraction/chunking/embedding.
- Client-filtered vector retrieval.
- Morning Triage and client drawer.
- SSE updates and command palette.
- Backups, restore test, health jobs, export/purge.
- Cross-platform build and Docker image.

Exit: end-to-end client lifecycle passes from bootstrap through client offboarding on a clean machine.

The week count is a planning target, not a guarantee. Security, tenant isolation, and data recovery gates take precedence over calendar dates.

---

## 16. V1 acceptance checklist

A release candidate is acceptable only when all P0 items pass and the following end-to-end scenario works:

1. Start the binary with an empty data directory.
2. Complete owner setup and see the master-key backup warning.
3. Create a client from a starter blueprint.
4. Generate an intake link and submit one secret plus one document.
5. Confirm secret ciphertext is stored and plaintext is not retrievable from owner list APIs.
6. Create a scoped agent token.
7. Execute a permitted knowledge-search tool from an ADK agent.
8. Attempt a tool belonging to another client and verify denial.
9. Attempt an unapproved high-risk tool and verify it enters the approval queue without contacting the provider.
10. Approve the request and verify exactly one upstream execution occurs.
11. Reject a second request and verify no upstream execution occurs.
12. Trigger three repeated failing calls and verify the loop breaker stops the run.
13. Verify spend reservation and ledger reconciliation.
14. Restart the application and verify runs, approvals, secrets, and client state recover correctly.
15. Restore a backup using the matching master key.
16. Export and purge a client and verify token revocation, live file/vector deletion, and a clear backup-retention report.
17. Build and run the documented release targets without CGO.

---

## 17. Risks and explicit trade-offs

| Risk | Impact | Mitigation |
|---|---|---|
| PocketBase is pre-v1 | Upgrade/migration churn | Pin versions, maintain migration tests, backup/restore before upgrades. |
| ADK API changes | Runtime integration breakage | Pin ADK v2; hide runtime behind an adapter; maintain integration tests. |
| ADK Web used in production | Debug endpoints may expose sensitive state | Development-only command, localhost binding, excluded from production UI. |
| sqlite-vec/ncruces and PocketBase driver incompatibility | Database correctness or WAL issues | Compatibility spike; fallback to separate `vectors.db`; isolate behind interface. |
| Agent bypasses gateway | Policy and secret controls ineffective | Never distribute raw provider credentials to agents; document direct-access limitations. |
| Approval race/replay | Duplicate side effects | Immutable payload digest, transactional state, idempotency keys, revalidation at execution. |
| Inaccurate provider costs | False budget guarantees | Separate estimates/reservations/actuals; per-connector metering policy. |
| Host compromise | Attacker can access local master key | External KEK option, filesystem permissions, host hardening, no false guarantee. |
| Backup includes key and data together | Backup compromise exposes secrets | Exclude key from ordinary archive; separate secure key backup procedure. |
| RAG tenant-filter omission | Cross-client document leakage | Tenant filter at vector query; adversarial isolation tests. |

---

## 18. Technical references

Use official documentation and pinned source versions as the implementation authority:

- [ADK Go quickstart](https://adk.dev/get-started/go/)
- [ADK Go repository](https://github.com/google/adk-go)
- [ADK Web interface](https://adk.dev/runtime/web-interface/) — explicitly development/debugging use, not production.
- [ADK Go plugins](https://adk.dev/plugins/)
- [ADK sessions](https://adk.dev/sessions/session/)
- [ADK custom tools](https://adk.dev/tools-custom/)
- [ADK long-running function tools](https://adk.dev/tools/function-tools/)
- [PocketBase Go overview](https://pocketbase.io/docs/go-overview/)
- [PocketBase custom routing](https://pocketbase.io/docs/go-routing/)
- [PocketBase jobs scheduling](https://pocketbase.io/docs/go-jobs-scheduling/)
- [ncruces/go-sqlite3](https://github.com/ncruces/go-sqlite3)
- [sqlite-vec Go bindings](https://github.com/asg017/sqlite-vec-go-bindings)
- [sqlite-vec Go usage](https://github.com/asg017/sqlite-vec/blob/main/site/using/go.md)

**Version-specific note:** At the time this PRD was prepared, ADK's Go quickstart and repository README reported slightly different minimum Go versions. Inspect the exact pinned ADK v2 tag's `go.mod` and verify the complete dependency graph in CI before selecting the project's Go toolchain.
