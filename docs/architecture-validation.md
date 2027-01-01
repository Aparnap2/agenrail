# Architecture validation — Phase 0

_Date: 2026-12-31_  
_Status: Evidence-level review completed; amendments folded into ADRs/plan; repository split and Go upgrade executed. **Gate 1 bootstrap is complete, merged as PR #1, and tagged `v0.1.0-gate1` (`c975e9f`).** Gate 2 (G2-1–G2-5 incl. POC 3) is implemented on stacked branches `feat/gate2a-sqlite-vector-matrix` → `feat/gate2b-adk-session-recovery` → `feat/gate2c-poc3-execution-approvals` → `feat/gate2d-tenant-security-proof` → `docs/gate2-exit-review` (all pending merge); evidence indexed in [gate2-evidence/README.md](gate2-evidence/README.md). Gate 3 remains blocked until human review/merge and explicit authorization (see exit review §6)._

This document records what was actually verified in Phase 0 against pinned module source and executable spikes, plus the corrections required by the evidence-level review. Spike source, module files, commands, outputs, and environment are preserved under [`phase0-evidence/`](phase0-evidence/README.md).

## 1. Repository state and split (executed 2026-12-31)

Before the split:

- `/home/aparna/Desktop/Agenrail` was the PocketBase fork (`module github.com/pocketbase/pocketbase`, branch `master`, HEAD `7f2773ec`, changelog top `v0.40.6`).
- GitHub `Aparnap2/Agenrail` was GitHub-classified as a fork of `pocketbase/pocketbase`.
- The launch kit was not extracted; untracked launch files sat in the PocketBase checkout.

Executed split:

- Renamed the GitHub fork to **`Aparnap2/pocketbase`** (still a fork of `pocketbase/pocketbase`).
- Local PocketBase fork remains **`/home/aparna/Desktop/Agenrail`** with:
  - `origin = https://github.com/Aparnap2/pocketbase.git`
  - `upstream = https://github.com/pocketbase/pocketbase.git`
- Created separate, non-fork product repository **`Aparnap2/agenrail`**.
- Initialized product workspace at **`/home/aparna/Desktop/agenrail`** from the branded launch kit plus Phase 0 docs/evidence.
- PocketBase fork root contains only PocketBase source; it must never receive Agenrail product code.

See [ADR-0005](architecture-decisions/0005-repo-split-and-naming.md).

## 2. Approved dependency and toolchain baseline

| Component | Pinned version | Status / evidence |
|---|---|---|
| Go toolchain | **>= 1.27.3**; baseline **1.27.5** | Local upgraded from 1.27.1 to 1.27.5 with verified SHA-256 download. `go.mod` uses `go 1.27.3` + `toolchain go1.27.5` once module is created. CI/release must record 1.27.5. PocketBase v0.40.6 changelog says CI minimum 1.27.3; ADK v2.11.0 `go.mod` declares `go 1.26.12`. |
| PocketBase | **`github.com/pocketbase/pocketbase v0.40.6`** | Pinned tagged release; never the fork's untracked `master`. |
| Google ADK Go | **`google.golang.org/adk/v2 v2.11.0`** | Pinned for Gate 2 (runtime). |
| sqlite-vec ncruces bindings | **`github.com/asg017/sqlite-vec-go-bindings v0.1.7-alpha.2`** | Conditional on ADR-0002; alpha pre-release accepted as technical risk for vector path. |
| ncruces SQLite driver | **`github.com/ncruces/go-sqlite3 v0.19.0`** (exact) | Required by sqlite-vec WASM ABI; conditional on ADR-0002. Do not let `go get -u` move it. |
| PocketBase default SQLite | `modernc.org/sqlite v1.60.1` | From PocketBase v0.40.6 `go.mod`; production reliability baseline. |
| ADK session DB deps | `github.com/glebarez/sqlite v1.11.0`, `gorm.io/gorm v1.31.2` | Gate 2; verified by spike. |

Gate 1 bootstrap intentionally uses only PocketBase in the default dependency graph. ADK/session and ncruces/sqlite-vec pins are added when their gates begin; all are recorded here and in ADR-0001.

## 3. Verified findings

### 3.1 PocketBase imported as a Go library (default driver baseline)

Spike: [`phase0-evidence/spikes/pb-spike`](phase0-evidence/spikes/pb-spike/main.go) using `pocketbase v0.40.6`.

Verified:

- `pocketbase.NewWithConfig(pocketbase.Config{DefaultDataDir, HideStartBanner})` builds and starts as a standalone Go application.
- `app.OnServe().BindFunc(...)` registers custom routes (`GET /health`, `POST /p0/items`, `GET /p0/items/{id}`).
- `migrations.Register(up, down, filename)` registers an app migration that runs on first boot and is not re-run on restart.
- Raw SQL persistence through `core.App.DB()` succeeded; data survived a full process stop/start.
- Default driver runs SQLite in WAL mode (`data.db-wal` and `data.db-shm` observed for both `data.db` and `auxiliary.db`).
- Default `serve` exposes PocketBase's `/_/` superuser UI and installer URL. Gate 1 implements a product server path that does not mount PocketBase's UI or invoke the installer; regression test asserts `/_/` is not served.

### 3.2 ADK Go v2 agent, custom tool, events, and persistent sessions

Spike: [`phase0-evidence/spikes/adk-spike`](phase0-evidence/spikes/adk-spike/main.go) using `google.golang.org/adk/v2 v2.11.0`.

Verified APIs (against actual module source):

- `agent/llmagent.New(llmagent.Config{Name, Model, Tools, ...})` creates an agent.
- `tool/functiontool.New(functiontool.Config{Name, Description}, handler)` wraps a typed Go function as a tool. Handler signature is `func(agent.Context, TArgs) (TResults, error)`.
- `model.LLM` is `Name() string`, `Capabilities() model.Capabilities`, `GenerateContent(ctx, *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error]`.
- `runner.New(runner.Config{AppName, Agent, SessionService, AutoCreateSession: true})`; `Runner.Run(ctx, userID, sessionID, msg, agent.RunConfig{}, opts...)` returns `iter.Seq2[*session.Event, error]`.
- `session/database.NewSessionServiceFromDB(*gorm.DB)` + `database.AutoMigrate(service)` provides a persistent SQLite-backed `session.Service`. The `session.Service` interface is `Create/Get/List/Delete/AppendEvent`; `session.Events` exposes `All() iter.Seq[*Event]`, `Len()`, `At(i)` (not direct range).
- `functiontool.Config` has `IsLongRunning` and `RequireConfirmation` / `RequireConfirmationProvider`; package `tool/toolconfirmation` exposes `FunctionCallName` (`adk_request_confirmation`) and `OriginalCallFrom`. This is experimental/confirmation-shaped and was **not** proven as a durable approval contract.

Spike result with a deterministic fake model driving one function call:

- 3 runner events yielded; 1 function call event, 1 function response event, custom Go tool executed exactly once.
- Reopening the same SQLite file through a fresh `database.NewSessionServiceFromDB` + `Get` returned the session with **4 persisted events** (user message + 3 agent/tool events).

**Correction C — persistence is not recovery:** this proves basic session/event persistence across reopen, not recovery of partially completed runs, tool executions, or approvals. Recovery behavior is defined in [ADR-0003](architecture-decisions/0003-adk-session-persistence.md) and must be proven in Gate 2.

Not yet verified: real ADK Web/launcher local-only mode; long-running tool pause/resume across process restart; approval continuation contract; sanitization tests.

### 3.3 sqlite-vec + ncruces driver

Spike: [`phase0-evidence/spikes/vec-spike`](phase0-evidence/spikes/vec-spike/main.go).

Verified with `sqlite-vec-go-bindings v0.1.7-alpha.2` + `ncruces/go-sqlite3 v0.19.0`:

- `CREATE VIRTUAL TABLE ... USING vec0(...)`, insert float32 embeddings, KNN query (`MATCH ? AND k = 1`) returned the expected row with distance 0.
- `vec_version()` returned `v0.1.7-alpha.2`.
- Works through `database/sql` driver name `"sqlite3"`.

### 3.4 PocketBase + ncruces + sqlite-vec in one database connection path (experiment)

Spike: [`phase0-evidence/spikes/pb-ncruces`](phase0-evidence/spikes/pb-ncruces/main.go).

Verified with PocketBase `Config.DBConnect` set to a custom `dbx.Open("sqlite3", "file:"+dbPath+"?_pragma=...")` function (imports both ncruces driver and sqlite-vec embed):

- Health route 200; app boots and migrations run against the ncruces driver.
- `PRAGMA journal_mode` → `wal`; `PRAGMA foreign_keys` → `1` on the inspected connection.
- `SELECT vec_version()` works on the inspected PocketBase DB connection (`v0.1.7-alpha.2`).
- 60 concurrent HTTP INSERTs (12 parallel clients) all returned `201`; 60 concurrent HTTP reads all returned `200`; no server errors.
- PocketBase `app.CreateBackup(ctx, "p0-backup.zip")` (implemented via `VACUUM INTO`) succeeded; zip contained `data.db` and `auxiliary.db`; restored `data.db` contained the pre-backup row.
- Process restart preserved data and did not re-run migrations.

Critical DSN gotcha:

- Passing `dbPath + "?_pragma=..."` without a `file:` URI prefix makes ncruces treat the whole string as the filename (created a literal `data.db?_pragma=...` file and did not apply WAL). Use `file:<escaped-path>?_pragma=...`. Path escaping for special characters / Windows drive paths still needs verification.

**Limitation:** the spike verified one inspected connection's pragmas and vector query. It did **not** prove that every pooled connection registers the vector module or receives per-connection pragmas. Those tests are mandatory in Gate 2 (see §5 and ADR-0002).

### 3.5 Cross-compilation (CGO-free) — compilation only

Evidence: [`phase0-evidence/outputs/cross-compile.txt`](phase0-evidence/outputs/cross-compile.txt). Verified with `CGO_ENABLED=0` on Go 1.27.5:

| Binary set | Compile targets verified |
|---|---|
| PocketBase default-driver spike | linux/amd64, linux/arm64, darwin/amd64, darwin/arm64, windows/amd64 |
| PocketBase + ncruces + sqlite-vec spike | linux/amd64, linux/arm64, darwin/amd64, darwin/arm64, windows/amd64 |
| ADK v2.11.0 + glebarez/sqlite + gorm spike | linux/amd64, linux/arm64, darwin/amd64, darwin/arm64, windows/amd64 |
| sqlite-vec + ncruces spike | linux/amd64, linux/arm64, darwin/amd64, darwin/arm64, windows/amd64 |
| Combined module importing PocketBase + ADK + ncruces + sqlite-vec | linux/amd64, linux/arm64, darwin/amd64, darwin/arm64, windows/amd64 |

**Correction A — cross-compilation is not runtime portability:** only compilation was verified for non-native targets. Linux/amd64 was the native runtime target. Runtime execution on Linux/arm64, macOS amd64/arm64, and Windows amd64 is **not yet verified**. Release work must add native execution tests where practical.

## 4. Failed / incompatible combinations

1. **sqlite-vec bindings declare the wrong ncruces version.** `sqlite-vec-go-bindings v0.1.7-alpha.2` `go.mod` requires `ncruces/go-sqlite3 v0.17.1`, but its bundled `sqlite3.wasm` ABI does not match that version:
   - v0.17.1: runtime failure `import func[env.go_busy_timeout]: signature mismatch` (wasm expects 2 params, v0.17.1 exports 3).
   - v0.25.0–v0.32.0: runtime failure `"go_final" is not exported in module "env"`.
   - v0.33.0+: compile failure `undefined: sqlite3.Binary` (API removed).
   - v0.39.1 (latest): compile failure (`sqlite3.Binary` no longer exists).
   - **v0.19.0 works** (has `sqlite3.Binary` and matching `go_final` / `go_busy_timeout` ABI).
   - Captured matrix: [`phase0-evidence/outputs/ncruces-version-matrix.txt`](phase0-evidence/outputs/ncruces-version-matrix.txt).
2. **ncruces DSN without `file:` prefix silently corrupts behavior** (pragmas become filename) — must build proper `file:` URI.
3. **Go 1.27.1 was below PocketBase's security floor (1.27.3)** — local toolchain upgraded to 1.27.5 on 2026-12-31; CI/release must use 1.27.5.
4. **PocketBase default driver's `_defensive=1` flag is modernc-specific**; ncruces config in the spike omits it and uses `_pragma=` SQL pragmas instead. Any defensive-mode requirement needs separate verification.
5. **Default PocketBase `serve` exposes `/_/` installer UI** — product server path disables it and tests assert it is unavailable.

## 5. Gate 2 proof of concept / compatibility matrix (required before production selection)

**Results (2026-12-31, pending merge review): every matrix below passed** — A01–A15 ([sqlite-vector evidence](gate2-evidence/sqlite-vector/summary.md)), B01–B10 ([adk-sessions evidence](gate2-evidence/adk-sessions/summary.md)), C01–C15 ([poc3 evidence](gate2-evidence/poc3/summary.md)), D01–D14 ([tenant-security evidence](gate2-evidence/tenant-security/summary.md)). Full index: [gate2-evidence/README.md](gate2-evidence/README.md). Non-native runtime execution remains compile-only (Windows path handling unit-tested only).

### 5.1 ncruces connection-pool matrix (ADR-0002 release gate)

All tests must run against the exact driver configuration intended to ship. **Any failure selects the default driver + separate `vectors.db` fallback.**

- [ ] Open multiple DB connections; every connection executes `vec_version()` and sees `vec0`.
- [ ] Create vector table on connection A; query from connection B.
- [ ] Concurrent vector inserts across pooled connections: no missing-module/locking errors.
- [ ] Concurrent KNN queries with tenant filter: correct tenant-filtered results.
- [ ] Connection pool churn (idle/lifetime limits) creates new connections that retain vector functionality.
- [ ] Per-connection `PRAGMA foreign_keys=1`, WAL, busy_timeout verified on all relevant connections, not one diagnostic query.
- [ ] Restart and reopen: vector table/index remain queryable.
- [ ] Backup and restore to a fresh data directory: restored vectors queryable; PocketBase DBs consistent.
- [ ] Migration rollback and re-apply against the exact shipping driver configuration.
- [ ] Realtime/SSE under write load and PocketBase auth flows pass with ncruces.
- [ ] Crash (`SIGKILL`) recovery and WAL checkpoint behavior.
- [ ] `file:` URI escaping including Windows paths and special characters.
- [ ] CGO-free build matrix; native runtime testing where practical.
- [ ] Non-blocking benchmark: same-DB vs separate-DB retrieval latency and ingestion throughput.

### 5.2 ADK session recovery (ADR-0003)

- [ ] ADK session exists but Agenrail run missing: detect inconsistency, no silent execution.
- [ ] Agenrail run exists but ADK session missing: mark context unavailable, controlled recovery.
- [ ] Crash during tool execution: reconcile state before any retry.
- [ ] Crash while approval pending: approval remains available.
- [ ] Crash after approval: recover without duplicate side effects.
- [ ] Secret sanitization test: no sensitive data persisted in session state/events/prompts/tool arguments/logs.
- [ ] Retention/cleanup policy tested without deleting active/pending/uncertain sessions.

### 5.3 POC 3 — unified execution and durable approval (ADR-0004)

Required chain:

```text
ADK agent -> Agenrail ToolExecutionService -> trusted tenant identity -> policy
  allowed -> mock connector executes once -> run/step/audit persisted
  approval -> pending persisted, provider NOT called -> owner approves
           -> revalidate -> execute once -> result available
  denied -> no provider call
```

Required tests:

- Agent cannot select or override its tenant.
- Allowed action executes once.
- Approval-required action does not call provider before approval.
- Rejected/expired approvals never execute.
- Replay/duplicate execution attempts do not execute twice.
- Concurrent approval/execution attempts are safe.
- Process restart preserves pending approvals.
- Changed payload/policy version/secret version invalidates approval.
- Crash after provider response before DB commit becomes `uncertain` and reconciles; no blind retry.
- Both ADK-native and external agent requests use the same execution service.

### 5.4 Remaining POC 1/2 items

- **POC 1 (PocketBase embed):** auth/owner bootstrap, collection hooks, realtime subscriptions, migration rollback on clean data dir in product repo shape.
- **POC 2 (ADK runtime):** local-only ADK Web/launcher binding, error propagation events, per-run context binding.

## 6. Evidence package and reproduction

All spike source, `go.mod`/`go.sum`, captured outputs, and environment details are in [`phase0-evidence/`](phase0-evidence/README.md). Key outputs:

- [`environment.txt`](phase0-evidence/outputs/environment.txt)
- [`dependency-versions.txt`](phase0-evidence/outputs/dependency-versions.txt)
- [`adk-spike.txt`](phase0-evidence/outputs/adk-spike.txt)
- [`vec-spike.txt`](phase0-evidence/outputs/vec-spike.txt)
- [`pb-spike-smoke.txt`](phase0-evidence/outputs/pb-spike-smoke.txt)
- [`pb-ncruces-smoke.txt`](phase0-evidence/outputs/pb-ncruces-smoke.txt)
- [`ncruces-version-matrix.txt`](phase0-evidence/outputs/ncruces-version-matrix.txt)
- [`cross-compile.txt`](phase0-evidence/outputs/cross-compile.txt)

The `ncruces` compatibility result is unusually version-sensitive; do not upgrade it without rerunning the relevant spike and CI guard.

## 7. Revised implementation gates

- **Gate 1 — Application bootstrap (complete, merged as PR #1, tagged `v0.1.0-gate1`):** Go module + pins, PocketBase embed with default SQLite driver, health/version endpoints, initial migration, embedded Svelte placeholder, no PocketBase installer/admin UI, CI (vet/test/race/cross-build and frontend checks). No real secret handling or provider execution.
- **Gate 2 — Architecture-critical integration (complete, pending merge — all A/B/C/D criteria passed; see [gate2-evidence/README.md](gate2-evidence/README.md) and the [exit review](gate2-evidence/exit-review/summary.md)).**
- **Gate 3 — Security-sensitive product implementation (after Gate 2):** secret vault/envelope encryption integration, client tokens/tenant isolation, connector registry, gateway/policy, approvals, spend reservation/reconciliation, real providers. Isolated encryption primitives and unit tests may be developed independently but must not integrate real credentials/provider execution before Gate 2.

## 8. Open decisions after review

- **Embedding provider abstraction / offline behavior:** still open for design.
- **ADK Web production launcher:** loopback addressing and production absence proven in G2-4 (D11); production wiring remains Gate 3.
