# Agenrail — Execution TODO

_Generated: 2026-12-31. Source of truth for product scope: `PRD.md` and `CODING_AGENT_PROMPT.md` (use the branded Agenrail versions from the launch kit). This file is the working checklist. Gate 2 task breakdown lives in [`docs/gate2-execution-plan.md`](docs/gate2-execution-plan.md); Gate 2 is implemented (G2-1–G2-5) on stacked PRs #3–#6 + exit review, pending merge. Evidence: [`docs/gate2-evidence/README.md`](docs/gate2-evidence/README.md)._

## Current state snapshot (updated 2026-12-31 after Gate 1 merge and Gate 2 planning)

- `/home/aparna/Desktop/Agenrail` is the **PocketBase fork source tree** (`module github.com/pocketbase/pocketbase`, branch `master`, HEAD `7f2773ec`, changelog top `v0.40.6`); GitHub fork is `Aparnap2/pocketbase` with `origin` and `upstream`. It has **no modifications**.
- GitHub `Aparnap2/agenrail` is the **non-fork product repository**; `/home/aparna/Desktop/agenrail` is the product workspace initialized from the branded launch kit + Phase 0 docs/evidence. Go is upgraded to `1.27.5`.
- Product `main` initialized and pushed (`c5d6bba chore: initialize Agenrail product repository`). Gate 1 PR #1 merged (`c975e9f feat(bootstrap): implement Gate 1 application skeleton`) and tagged `v0.1.0-gate1`.
- Launch kit is extracted into product workspace with branded `PRD.md`, `CODING_AGENT_PROMPT.md`, `AGENTS.md`, README/docs/brand/seo; Phase 0 review amendments and evidence package added.
- Gate 1 code exists: `cmd/agenrail` (`serve`, `version`), `internal/{app,config,httpapi,migrations,version}`, embedded Svelte placeholder in `web/` with committed `web/dist/`, dependency guard `scripts/check-dependencies.sh`, and `.github/workflows/ci.yml`.
- Local Gate 1 gates pass (Go 1.27.5): `go mod verify`, dependency guard, gofmt, vet, tests, race tests, five CGO-free cross-builds, frontend check/build, and binary smoke test (health/version/embedded UI/404 admin/graceful restart persistence).
- Tools: Go `1.27.5` at `/home/aparna/.local/bin/go` (`GOROOT=/home/aparna/.local/go1.27.5`), Node `v22.20.0`, pnpm `12.11.2`, Docker `29.10.2`, Git `2.43.0`, GNU Make `4.3`.
- **Gates 2–5 implemented and merged (Gate 5 pending merge review).** Gate 2: PRs #3–#8. Gate 3: PR #9. Gate 4: PR #10. Gate 5: this branch. Evidence under `docs/gate2-evidence/`, `docs/gate3-evidence/`, `docs/gate4-evidence/`, `docs/gate5-evidence/`.

> ✅ **Split executed 2026-12-31:** fork renamed `Aparnap2/pocketbase` with local `origin`/`upstream`; separate non-fork product repo `Aparnap2/agenrail`; product workspace `/home/aparna/Desktop/agenrail`; launch kit + Phase 0 docs/evidence copied and pushed. No product code in the fork.

---

## 0. Blockers — Repository split and setup

- [x] **0.1** Rename the GitHub fork so it is no longer called "Agenrail" (keeps redirects and fork relationship):
  ```bash
  gh repo rename pocketbase --repo Aparnap2/Agenrail
  # verify
  gh repo view Aparnap2/pocketbase --json name,isFork,parent
  ```
- [x] **0.2** Update the local clone's `origin` and add `upstream`:
  ```bash
  git remote set-url origin https://github.com/Aparnap2/pocketbase.git
  git remote add upstream https://github.com/pocketbase/pocketbase.git
  git fetch upstream
  git remote -v   # expect origin=your fork, upstream=pocketbase/pocketbase
  ```
- [x] **0.3** Remove the untracked Agenrail launch files from the PocketBase clone (`PRD.md`, `CODING_AGENT_PROMPT.md`, `agenrail-launch-kit.zip`) or move them out; they belong in the product repo.
- [x] **0.4** Create a **new, non-fork** GitHub repo named `agenrail`:
  ```bash
  gh repo create Aparnap2/agenrail --public --description "Agenrail — The control plane for client AI agents"
  ```
- [x] **0.5** Clone the new product repo to a separate directory (do not reuse the PocketBase dir):
  ```bash
  git clone https://github.com/Aparnap2/agenrail.git ~/Desktop/agenrail
  cd ~/Desktop/agenrail
  ```
- [x] **0.6** Extract the launch kit into the product repo root (use branded kit files, replacing the unbranded `PRD.md` / `CODING_AGENT_PROMPT.md`):
  ```bash
  unzip -q /path/to/agenrail-launch-kit.zip -d /tmp/agenrail-kit
  cp -a /tmp/agenrail-kit/agenrail-launch-kit/. .
  # verify: AGENTS.md, PRD.md, CODING_AGENT_PROMPT.md, README.md, docs/, brand/, seo/
  ```
- [x] **0.7** Commit and push the initialized project:
  ```bash
  git add . && git diff --staged --stat && git commit -m "chore: initialize Agenrail project"
  git push -u origin main   # or master; pick one and keep it consistent
  ```
- [x] **0.8** Confirm repo root contains only launch-kit files (no PocketBase source, no old zip), and `docs/IMPLEMENTATION_PLAN.md` + `docs/DECISIONS.md` exist.
- [x] **0.9** Open the product repo in the coding agent of choice (Codex / Claude Code / OpenCode), with `AGENTS.md`, `PRD.md`, `CODING_AGENT_PROMPT.md` readable.
- [x] **0.10** Decide branch convention (`feat/...` per phase, PR to main) and protect `main` at the repo level.
- [x] **0.11** Move this `TODO.md` into the new Agenrail repo root as the tracking checklist (not in the PocketBase fork).

---

## 1. Phase 0 — Architecture and compatibility validation (docs only, wait for review)

> **Status (2026-12-31): validation executed; evidence-level review completed; repo split/Go 1.27.5 upgrade executed; Gate 1 bootstrap complete, merged as PR #1 (`c975e9f`), and tagged `v0.1.0-gate1`. Gates 2–4 merged (PRs #3–#10); Gate 5 implemented pending merge review.**

- [x] **1.1** Inspect the initialized repo tree; record baseline.
- [x] **1.2** Propose Go module path/name and dependency structure (PocketBase imported as library, no second backend framework).
- [x] **1.3** Pin exact versions:
  - [x] PocketBase release tag to import (do not depend on fork-only changes).
  - [x] `google.golang.org/adk/v2` tag → read its `go.mod` for the authoritative Go toolchain requirement; compare to installed Go 1.27.1 and PocketBase's `go 1.27`.
  - [x] `ncruces/go-sqlite3` and `sqlite-vec-go-bindings` versions (if used).
  - [x] Record versions in `docs/DECISIONS.md` (exact module versions + date + evidence).
- [x] **1.4** Verify PocketBase library integration against docs/source of pinned tag: `pocketbase.New()`, `OnServe`, migrations registration, custom route registration, data dir config, auth.
- [x] **1.5** Verify Google ADK Go v2 actual APIs: agent/runner constructors, custom function tool registration, event streaming, session service interface, persistent session options, tool confirmation/long-running tool semantics (do not trust remembered signatures).
- [x] **1.6** SQLite driver + sqlite-vec compatibility investigation:
  - [x] Can pinned PocketBase use `DBConnect` with ncruces `database/sql` driver for both `data.db` and `auxiliary.db`?
  - [x] Does sqlite-vec registration coexist with that connection lifecycle?
  - [x] Migrations, collections, realtime, WAL concurrency, locking, transactions, backup/restore, crash/reopen.
  - [x] CGO-free cross-compilation of candidate setup.
  - [x] Decision: custom driver for PocketBase **only if all pass**, else default driver + separate `vectors.db` behind `VectorStore`.
- [x] **1.7** Verify migration and WAL behavior with PocketBase default driver (baseline).
- [x] **1.8** Identify cross-compilation constraints (linux/darwin/windows, amd64/arm64, CGO_ENABLED=0, sqlite driver behavior).
- [x] **1.9** Propose application directory structure (adapt the reference layout in `CODING_AGENT_PROMPT.md` §3.1; avoid empty speculative packages).
- [x] **1.10** List open technical risks/decisions: ADK session persistence choice, approval resume mechanism (durable Agenrail records authoritative), embedding provider abstraction/offline behavior, CLI/config naming.
- [x] **1.11** Write concise implementation plan (`docs/implementation-plan.md`) and ADRs (`docs/architecture-decisions/`).
- [x] **1.12** Report: verified / failed / needs PoC / recommended versions / exact commands / Phase 1 tasks. **Stop for human review before Phase 1.**

Exit criteria: docs exist, every claim has evidence (commands run or source/doc reference), dependency versions pinned, no speculative APIs.

Review checklist:
- [x] Confirm dependency pins (Go >= 1.27.3, PocketBase v0.40.6, ADK v2.11.0, ncruces v0.19.0 + sqlite-vec v0.1.7-alpha.2)
- [x] Confirm ADR-0002 approach (same-DB matrix then fallback vs separate vectors.db now)
- [x] Confirm ADR-0003 (separate `adk_sessions.db`)
- [x] Confirm ADR-0005 naming (`AGENRAIL_*`, module path)
- [x] Execute repo split (§0) before Phase 1

---

## 1a. Evidence-level review amendments (2026-12-31)

- [x] Fold review findings into `docs/architecture-validation.md`, `docs/implementation-plan.md`, ADRs 0001–0005, `docs/DECISIONS.md`.
- [x] Standardize product-owned naming on **Agenrail** (`AGENRAIL_*`, `agenrail_settings`, `agenrail_owners`).
- [x] Preserve reproducible Phase 0 evidence under `docs/phase0-evidence/` (sources, go.mod/go.sum, commands, outputs, environment, README).
- [x] Upgrade Go to `1.27.5`; CI/release baseline recorded.
- [x] Add explicit findings: cross-compile is not runtime portability; ncruces per-connection initialization must be tested; ADK persistence is not run recovery.
- [x] Gate split: Gate 1 bootstrap (complete, merged, tagged `v0.1.0-gate1`), Gate 2 architecture-critical integration (before gateway; plan only, not started), Gate 3 security-sensitive product (after Gate 2).
- [x] Approval contract: full state machine incl. `uncertain`, canonical deterministic digest, idempotency, atomic claim, revalidation, no open DB write tx during provider calls.
- [x] Gate 1 implementation + CI (merged as PR #1 `c975e9f`; tagged `v0.1.0-gate1`; Gate 2 execution plan prepared at `docs/gate2-execution-plan.md`).

## 2. Proofs of concept (must pass before building the vault/product)

- [x] **POC 1 — PocketBase embedded in Go** (proven by Gate 1; remaining auth/hooks/realtime/rollback items tracked under Gate 2)
  - [x] Start PocketBase from a standalone Go app.
  - [x] Register a custom API route.
  - [x] Register an application migration.
  - [x] Persist and retrieve a test record.
  - [x] Restart process → data still present.
- [ ] **POC 2 — ADK Go execution**
  - [ ] Create minimal ADK agent.
  - [ ] Register custom Go tool.
  - [ ] Execute agent through pinned ADK API.
  - [ ] Capture tool execution events (mapped to run/step).
  - [ ] Capture errors and result; verify session persistence across restart (per spike decision).
- [ ] **POC 3 — Unified execution (critical)**
  - [ ] ADK agent invokes an Agenrail tool.
  - [ ] Tool checks client identity (server-derived from token/run context).
  - [ ] Gateway checks permissions (allow/approve/deny).
  - [ ] Gateway executes an allowed action (mock connector).
  - [ ] PocketBase records the execution (run/tool_step/spend/audit).
  - [ ] Approval-required action is persisted as pending and **paused** (provider not called); resumable after approval.
- [ ] **POC gate:** all three pass in automated/integration tests before feature build; record evidence.

---

## 3. Implementation phases (one branch + PR per phase; merge after review)

Suggested branch naming: `feat/<phase-slug>` from `main`. Gates per phase: `gofmt -l`, `go vet ./...`, `go test ./...`, `go test -race ./...`.

### Gate 1 — Application bootstrap, PocketBase, migrations (complete, `v0.1.0-gate1`)

- [x] Go module `github.com/Aparnap2/agenrail` (`go 1.27.3`, `toolchain go1.27.5`, PocketBase `v0.40.6` only; commit `go.mod`/`go.sum`).
- [x] `cmd/agenrail` with `serve` and `version`; canonical env `AGENRAIL_DATA_DIR`, `AGENRAIL_LISTEN_ADDR`, `AGENRAIL_LOG_LEVEL`; graceful shutdown.
- [x] PocketBase embedded via `NewWithConfig`; disable/hide superuser admin UI + installer on product server path; no default PocketBase CLI commands exposed.
- [x] `/health` + version endpoint; initial versioned app migration; clean data dir + restart persistence tests.
- [x] Embedded Svelte placeholder in `web/` with reproducible clean-checkout Go build; no Node at runtime.
- [x] Tests: config validation, health/version, clean-dir migration, restart persistence, no `/_/`/installer exposure, migration idempotency.
- [x] CI pinned Go 1.27.5: gofmt check, vet, tests, `-race`, CGO-free cross-builds, frontend placeholder check/build; dependency guard script ready for Gate 2.
- **Done when:** local gates + CI-equivalent all green, single binary starts on clean data dir, health/version respond, restarts preserve data, and no PocketBase default admin/installer surface is exposed. **Stop and report Gate 1; do not start Gate 2.**

### Gate 2 — Architecture-critical integration (required before gateway; complete, pending merge)

_Execution plan: [`docs/gate2-execution-plan.md`](docs/gate2-execution-plan.md). Evidence index: [`docs/gate2-evidence/README.md`](docs/gate2-evidence/README.md)._

- [x] Full ncruces/sqlite-vec connection-pool matrix (ADR-0002) with reproducible evidence; final production driver decision recorded.
- [x] ADK session `adk_sessions.db` factory/interface + recovery contract + retention/cleanup tests (ADR-0003).
- [x] POC 3 unified execution + durable approval state machine incl. `uncertain`, canonical digest, idempotency, atomic claim, revalidation, concurrency/crash tests (ADR-0004).
- [x] Remaining POC 1/2 items (owner bootstrap shape, hooks, realtime, rollback, local-only ADK Web).
- **Done when:** Gate 2 matrix/POCs pass and ADR-0002 is finalized. Gateway/security-sensitive product work remains blocked until the stacked PRs are reviewed/merged and Gate 3 is explicitly authorized.

### Gate 3 / Slice 2 — Master key, envelope encryption, secret vault
- [x] Master key load from env or atomic generation to `.master.key` with `0600` (fail visibly if can't secure).
- [x] Per-secret random DEK, AES-256-GCM encrypt value, wrap DEK under KEK, versioned AAD binding client/secret/purpose.
- [x] Persist ciphertext/nonces/wrapped DEK/key version/AAD version.
- [x] Decryption only after auth+policy+budget checks; zero plaintext in API responses/logs.
- [x] Tests: valid round-trip; wrong KEK; tampered ciphertext/nonce; wrong client AAD; wrong secret ID; wrong purpose/version; missing/malformed key; missing key restart shows clear recovery error (never silently replaces key); permission behavior where testable.
- **Done when:** secret round-trip survives restart; tampering/cross-client swaps fail; PRD SEC-01..09 tests pass.

### Gate 3 / Slice 3 — Client model, tenant isolation, tokens
- [x] Tenant context type; repository/service methods require trusted tenant context.
- [x] `clients`, `blueprints`, `agent_tokens`, `intake_links` (hashed tokens, prefix, label, scopes, expires, last used, revoked).
- [x] Lifecycle states: intake → building → live → paused → offboarded; transition enforcement.
- [x] Client CRUD + pause/resume; unique immutable slug.
- [x] Cross-tenant adversarial tests for all record families; request `client_id` cannot override token identity.
- [x] Realtime channel auth (owner-only).
- **Done when:** TOK-01..06, CLI-01..05 and cross-tenant matrix pass.

### Gate 3 / Slice 4 — Blueprints and client intake
- [x] Starter blueprints: Lead Qualification, Support RAG, Booking Follow-Up (required slots, tools, approval rules, checklist, heartbeat window).
- [x] Versioned blueprint clone → immutable client configuration snapshot; policies editable via explicit policy update.
- [x] Intake links: random, hashed, expiring, revocable, scoped to slots/uploads, max uses.
- [x] Intake public page/API scoped only to bound client; no owner/other-client data.
- [x] File intake: type/size/count limits, MIME sniffing, sanitized names, opaque storage keys, `FileStore` interface + local FS implementation.
- [x] Secret submission via intake encrypted immediately; owner sees completion/indexing status.
- **Done when:** create client from blueprint → intake secret + document works; isolation tests pass.

### Gate 3 / Slice 5 — ADK runtime integration
- [x] `AgentRuntime` interface + ADK Go v2 adapter.
- [x] Persistent ADK session service per Phase 0 decision (never in-memory in production).
- [x] ADK tools call shared in-process `ToolExecutionService` (no loopback HTTP).
- [x] Map sanitized ADK events → `agent_runs` / `tool_steps`; link runtime session ID; never persist secrets/prompts/raw payloads.
- [x] Durable approval pause/resume contract (explicit operation-result resume if ADK confirmation doesn't map cleanly).
- [x] Local-only `dev-agent` command binding localhost (ADK Web), excluded from production `serve`.
- **Done when:** ADK agent runs permitted tool, queues approval-required tool, resumes after approval, survives restart; runtime tests pass.

### Gate 3 / Slice 6 — Agent gateway and policy engine
- [x] Connector registry: stable name/version, JSON schema, required secret slots, allowed origin/path/method, risk, timeouts, response sanitizer, cost policy, idempotency.
- [x] Minimal connectors: `knowledge.search` (safe) + mock/test side-effect connector behind approval.
- [x] Shared `ToolExecutionService`: token auth → tenant resolve → tool lookup/allowlist → schema validation → policy → spend reservation → approval/create or execute → sanitize → ledger/audit.
- [x] Policy engine: per-tool allow / require approval / deny; **default deny** for unconfigured tools.
- [x] SSRF hardening: no agent-controlled URL/host/port/headers; DNS + redirect validation; block private/loopback/link-local/metadata; bounds on request/response/time; strip auth headers.
- [x] Versioned external REST routes: `/api/agent/v1/runs`, `/tool-executions`, `/tool-executions/{id}`, `/heartbeats`, `/runs/{id}/complete`.
- [x] Owner routes for clients/secrets/approvals/runs/documents per PRD §9.1.
- [x] Idempotency keys for side-effecting calls; `202 Accepted` + status URL for approval/async.
- **Done when:** native ADK tool and external REST client share same gateway; forbidden denied; approval required never calls provider; SSRF tests pass.

### Gate 3 / Slice 7 — Approval engine and spend ledger
- [x] Durable `pending_approvals`: sanitized payload preview, canonical payload digest, policy version, expiry, state, owner decision + timestamp.
- [x] Approve/reject owner routes; audit actions; realtime notify.
- [x] Revalidate at execution: approval unused/unexpired, payload digest matches, client state, token, policy, budget, secret state.
- [x] Single-use approvals; resume execution exactly once (idempotency).
- [x] Append-only `spend_ledger`: reservation/release/adjustment/actual; atomic reservation prevents concurrent overspend; client aggregate is cache only.
- [x] Distinguish estimated/reserved/actual; unknown-cost policy (deny / approval / acknowledged unmetered); currency handling without invented FX; 80% warning + cap reached state.
- [x] Loop breaker: stop repeated identical failing tool after threshold (default 3) within a run; duplicate execution protection.
- [x] Heartbeat endpoint + missed-heartbeat detection.
- [x] Tests: rejected/expired/replayed/changed-payload approval never calls provider; approved calls once; concurrent budget tests.
- **Done when:** POL-01..10, BUD-01..07, RUN-01..08 tests pass.

### Gate 3 / Slice 8 — RAG and document management
- [x] Document ingest: PDF/TXT/Markdown/text within limits; extraction, chunking, embedding via pluggable provider, metadata.
- [x] `VectorStore` interface + sqlite-vec adapter (separate `vectors.db` unless Phase 0 proved same-driver safe); **tenant filter inside the query**.
- [x] Every chunk/vector tied to exactly one client + source document; retrieval returns source metadata.
- [x] Document delete → chunk/vector delete; indexing status + bounded retry; delete/reindex lifecycle.
- [ ] Embedding provider key config (agency-level or client secret per contract). — interface wired to offline hash embedder; real provider key config deferred (see Gate 3 evidence).
- [x] Tests: client A cannot retrieve B via crafted queries/known chunk IDs.
- **Done when:** RAG-01..07 and cross-tenant vector tests pass.

### Gate 3 / Slice 9 — Svelte dashboard and realtime
- [x] Svelte + TypeScript (Vite or kit convention) in `web/`, built and `//go:embed`-ed.
- [x] Morning Triage: action queue above compact client health table; priority order per PRD §12.1.
- [x] Client detail drawer: Overview / Secrets / Knowledge / Runs / Approvals tabs.
- [x] Command palette: Cmd+K/Ctrl+K actions per PRD §12.3.
- [x] Realtime approvals/run updates via PocketBase SSE; no full page refresh.
- [x] First-boot setup page + master-key backup warning (persistent until acknowledged).
- [x] Client intake page (separate token-scoped public page).
- [x] Masked secrets; plaintext never shown after save; destructive actions require explicit confirmation; loading/empty/error/unauthorized states.
- [x] Frontend lint/typecheck/tests/build; no frontend-only authorization.
- **Done when:** UI-01..09 pass; queue updates live; UI reflects real behavior.

### Gate 3 / Slice 10 — Backups, binaries, Docker, release
- [x] `FileStore` + local FS finalized; daily consistent backup (DB backup API, not blind WAL copy) + file snapshot + manifest/checksums.
- [x] Restore procedure + automated restore test; restore with matching external master key succeeds; without key fails clearly; **key excluded from backup archive by default**.
- [x] Backup status in triage; health jobs (heartbeats, expiring secrets/intake links, budget recalc, cleanup, indexing retry, stuck `executing` reconciliation without blind side-effect repeat).
- [x] Export & Purge: sanitized export (no plaintext secrets/tokens), revoke tokens/links first, delete live data in dependency order, audit event, honest backup-retention report.
- [x] CLI: `agenrail serve`, `version`, `doctor`, local-only `dev-agent`.
- [x] Docs: getting started, config, operations, connector development, approval workflow, upgrades, security limits.
- [x] Cross-platform builds (linux/darwin/windows, agreed arches) with `CGO_ENABLED=0`; Docker image with persistent data dir; CI release workflow; license/dependency scan.
- **Done when:** PRD §16 v1 acceptance checklist items 1–17 pass end-to-end on a clean machine; release artifacts built without CGO.

---

## 4. Cross-cutting test and quality gates (apply to every phase)

- [ ] `gofmt` clean; `go vet ./...`; `go test ./...`; `go test -race ./...`.
- [ ] Frontend: lint, typecheck, unit tests, production build.
- [ ] CI on PR; branch protection on `main`; no merge on red.
- [ ] Security test matrix from `CODING_AGENT_PROMPT.md` §9: encryption tamper/AAD cases, tenant isolation across API/files/vectors/runs/approvals, gateway SSRF/allowlist/secret-leak/idempotency/budget-race, runtime event mapping/restart/loop breaker, migration/backup/restore/purge/realtime.
- [ ] No secrets/tokens/raw payloads in logs, records, exports, or test artifacts.
- [ ] Every external API mocked in unit/integration tests; no live provider calls in tests.
- [ ] Update `docs/DECISIONS.md` when architecture changes; update operator docs when behavior changes.
- [ ] Manual human review of security-sensitive diffs (crypto, auth, gateway, approvals, purge).

---

## 5. Open decisions to resolve in Phase 0

- [x] Exact pinned PocketBase + ADK Go v2 + Go toolchain versions (Go >=1.27.3/baseline 1.27.5, PB v0.40.6, ADK v2.11.0).
- [ ] PocketBase SQLite driver: default driver is baseline; ncruces same-DB decision deferred to Gate 2 matrix, fallback separate `vectors.db`.
- [ ] ADK production session service and restart/resume mapping to durable approvals (Gate 2; separate `adk_sessions.db` + recovery tests).
- [ ] Embedding provider abstraction and offline/local behavior.
- [x] Final CLI command names and env var names: `agenrail serve|version|doctor|dev-agent`; canonical `AGENRAIL_*` (ADR-0005).
- [x] Module path `github.com/Aparnap2/agenrail`.

---

## 6. Final release gate (from PRD §16)

- [x] Full 17-step end-to-end scenario passes (condensed automated equivalent: Gate 3 E2E + Gate 5 backup/purge/release tests — see gate5 evidence): clean start → bootstrap + key warning → create client from blueprint → intake secret + document → ciphertext-only storage → scoped token → ADK knowledge search → cross-client denial → pending approval without provider call → approve → exactly one execution → reject second → loop breaker at 3 → spend reservation/reconciliation → restart recovery → backup restore with key → export/purge with revocation + retention report → CGO-free release builds.
