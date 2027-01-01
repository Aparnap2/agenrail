# G2-1 — SQLite / vector-store compatibility matrix evidence

_Date: 2026-12-31_
_Baseline: `v0.1.0-gate1` / `748cf33` on `main`_
_Branch: `feat/gate2a-sqlite-vector-matrix`_
_Scope: isolated experiment harness, `internal/vectors` boundary, and evidence only. The production `internal/app` PocketBase driver is unchanged._

## 1. Environment and exact configuration

- Environment capture: [environment.txt](environment.txt)
- Go `1.27.5` (`go 1.27.3` + `toolchain go1.27.5`), Linux/amd64 native runtime, CGO disabled for all cross-builds.
- PocketBase `v0.40.6`.
- `github.com/ncruces/go-sqlite3 v0.19.0` (exact; sqlite-vec ABI compatibility pin).
- `github.com/asg017/sqlite-vec-go-bindings v0.1.7-alpha.2`.
- No ADK, GORM, or glebarez modules were added for G2-1.
- `scripts/check-dependencies.sh gate2` enforces the exact pins of every Gate 2 module that is present; gate1 mode continues to forbid them.
- No external network access, real credentials, providers, or production route changes were used.

### PocketBase harness configuration

`internal/vectors/gate2` is prototype-only test scaffolding:

- `pocketbase.NewWithConfig` with `HideStartBanner: true`, `DefaultDataDir: cfg.DataDir`, and `DBConnect: gate2.Connect`.
- PocketBase pool defaults are left in place for shipping-config tests (`120` max open / `15` idle for `data.db`; `20` / `3` for `auxiliary.db`). The pool-churn test explicitly reduces limits to force recycling.
- `migrations.Register()` plus `RunAllMigrations()` apply PocketBase system migrations and Agenrail's app migration.
- `gate2.NewApp` is not imported by `cmd/agenrail` or `internal/app`.

### Exact DSN and PRAGMA configuration

`gate2.Connect` delegates to `vectors.FileDSN(path, vectors.SQLitePragmas()...)` and opens `dbx.Open("sqlite3", dsn)` (ncruces driver with sqlite-vec registered). The DSN uses a `file:` URI with percent-encoded path bytes and ordered `_pragma` query parameters:

```text
file:<encoded-path>?_pragma=busy_timeout%2810000%29&_pragma=journal_mode%28WAL%29&_pragma=journal_size_limit%28200000000%29&_pragma=synchronous%28NORMAL%29&_pragma=foreign_keys%28ON%29&_pragma=temp_store%28MEMORY%29&_pragma=cache_size%28-32000%29
```

Pragma order is `busy_timeout(10000)`, `journal_mode(WAL)`, `journal_size_limit(200000000)`, `synchronous(NORMAL)`, `foreign_keys(ON)`, `temp_store(MEMORY)`, `cache_size(-32000)`. PocketBase's default `modernc`-only `_defensive=1` is omitted because it is not an ncruces setting.

## 2. Reproduction

Run from the repository root:

```sh
docs/gate2-evidence/sqlite-vector/capture.sh
```

The script records every command and exit status in [commands.txt](commands.txt) and regenerates the raw outputs listed below. All commands exited `0`.

- Matrix tests (verbose): [matrix-output.txt](matrix-output.txt) — 38 passing tests/subtests, 0 failing.
- Benchmarks: [benchmark-output.txt](benchmark-output.txt).
- CGO-free cross-builds: [cross-build.txt](cross-build.txt).
- Formatting: [formatting.txt](formatting.txt) (empty = clean).
- Module verification: [module-verify.txt](module-verify.txt) (`all modules verified`).
- Dependency guard: [dependency-guard.txt](dependency-guard.txt) (`dependency guard: gate2 pins OK`).
- Resolved module versions: [module-versions.txt](module-versions.txt).
- `go vet ./...`: [vet.txt](vet.txt) (empty = clean).
- Unit tests: [unit-tests.txt](unit-tests.txt).
- Race tests: [race-tests.txt](race-tests.txt).
- Frontend checks/build/dist diff: [frontend-check.txt](frontend-check.txt), [frontend-build.txt](frontend-build.txt), [frontend-dist-diff.txt](frontend-dist-diff.txt) (empty diff).

## 3. Matrix results

| ID | Test(s) | Result | Notes |
|---|---|---|---|
| A01 | `TestA01PooledConnectionsExposeVectorModule` | PASS | 12 simultaneous `data.db` and 6 `auxiliary.db` pooled connections; every connection ran `vec_version()` (`v0.1.7-alpha.2`) and created/dropped a temp `vec0` table. |
| A02 | `TestA02CreateVectorTableOnOneConnectionQueryFromAnother` | PASS | Create/insert on connection A, query on B; insert on B, query on A. |
| A03 | `TestA03ConcurrentVectorInsertsAcrossPooledConnections` | PASS | 6 workers × 8 raw inserts across pooled connections plus 6 workers × 8 concurrent `VectorStore.Upsert` calls; row count and `integrity_check` verified. |
| A04 | `TestA04ConcurrentTenantFilteredKNN` | PASS | 8 goroutines × 25 tenant-filtered KNN queries; only the caller tenant is returned with the expected nearest item. |
| A05 | `TestA05PoolChurnRetainsVectorModuleAndPragmas` | PASS | Pool limited to 2 data / 1 aux connection; 30 iterations past 5 ms lifetime/idle limits. Each new connection passed `vec_version()`, `vec0`, full PRAGMA checks, and a store KNN query; pool stats show recycled connections. |
| A06 | `TestA06PerConnectionPragmasOnBothDatabases` | PASS | Verified on every acquired connection of `data` concurrent/nonconcurrent and `auxiliary` concurrent/nonconcurrent handles: `foreign_keys=1`, `journal_mode=wal`, `busy_timeout=10000`, `synchronous=1` (NORMAL), `temp_store=2` (MEMORY), `cache_size=-32000`, `journal_size_limit=200000000`. |
| A07 | `TestA07RestartReopenPreservesVectorAndPocketBaseData` | PASS | Close and reopen after vector + `agenrail_meta` writes; vector KNN and data query work; initial migration applied count remains 1. |
| A08 | `TestA08BackupRestoreIntoFreshDataDir` | PASS | `CreateBackup` (`VACUUM INTO`/zip) restored to a fresh data dir; collection, record, and vector are queryable; both restored DBs pass `integrity_check`. |
| A09 | `TestA09MigrationRollbackReapplyWithVectorData` | PASS | App migration `Down(1)` drops `agenrail_meta`, vectors remain queryable; `Up()` reapplies the migration, vectors remain intact, DB passes `integrity_check`. |
| A10 | `TestA10PocketBaseRealtimeSSEUnderConcurrentWriteLoad` | PASS | Real PocketBase `/api/realtime` SSE connection + subscription; 20 concurrent collection saves plus vector upserts; subscriber received all 20 create events. |
| A11 | `TestA11PocketBaseAuthFlowsWithNcruces` | PASS | Test-only `apis.NewRouter(pb)`; user login success, wrong-password rejection, superuser login, and `/auth-refresh` token response verified against ncruces-backed DB. |
| A12 | `TestA12CrashRecoverySIGKILLDuringWrites` | PASS | Subprocess writes vector + metadata and fsyncs each ack line, then receives `SIGKILL`. Reopen recovers every acked row/vector, both DBs pass `integrity_check`, and `PRAGMA wal_checkpoint(TRUNCATE)` succeeds with `busy=0`. |
| A13 | `TestA13FileURIForOS`, `TestA13FileURIRejectsUnsafeOrUnsupportedPaths`, `TestA13FileDSNEncodesPragmasInOrder`, `TestA13OpenSpecialCharacterPath`, `TestA13OpenRelativeSpecialCharacterPath` | PASS (with documented Windows runtime limit) | Unit coverage for Unix absolute/relative, spaces, `#`, `?`, `%`, unicode, Windows drive paths, UNC paths, unsafe/unsupported inputs, ordered encoded PRAGMAs, and runtime open of Linux absolute and relative paths containing spaces/`#`/`?`/`%`/unicode. Windows path behavior is unit-tested only; see limitations. |
| A14 | CGO-free cross-build matrix + native Linux/amd64 test run | PASS | `CGO_ENABLED=0 go build` of `./cmd/agenrail` and `./internal/...` for linux/amd64, linux/arm64, darwin/amd64, darwin/arm64, windows/amd64. All matrices above ran natively on linux/amd64. Non-native binaries are compile-only. |
| A15 | `BenchmarkA15SameDBRetrieval`, `BenchmarkA15SeparateDBRetrieval`, `BenchmarkA15SameDBIngest`, `BenchmarkA15SeparateDBIngest` | RECORDED (non-blocking) | See benchmark summary below. |

## 4. Benchmark summary (non-blocking)

Command: `go test -run '^$' -bench 'BenchmarkA15' -benchmem -benchtime=50x -count=3 ./internal/vectors/gate2` (raw output in [benchmark-output.txt](benchmark-output.txt); warm-up not isolated, so treat numbers as indicative).

Both layouts use the same PocketBase configuration (ncruces driver with the exact PRAGMAs); they differ only in vector-store location: attached to `data.db` (same DB) or in a separate `vectors.db` (separate DB).

| Benchmark | Median ns/op | Approx. B/op | Allocs/op |
|---|---:|---:|---:|
| Same-DB retrieval (`k=5`, 200 items) | ~2.5 ms | ~0.13 MB | ~1,390 |
| Separate-DB retrieval (`k=5`, 200 items) | ~2.9 ms | ~0.13 MB | ~1,405 |
| Same-DB ingest (`Upsert`) | ~1.5 ms | ~0.11 MB | ~1,146 |
| Separate-DB ingest (`Upsert`) | ~1.5 ms | ~0.12 MB | ~1,166 |

The two layouts are in the same order of magnitude for this small prototype; benchmark speed does not decide the architecture. The decision therefore relies on the correctness/reliability matrix, not benchmark speed. Benchmarking is not a release blocker.

## 5. Limitations / caveats

- **Non-native runtime is compile-only.** linux/arm64, darwin/amd64, darwin/arm64, and windows/amd64 binaries compile without CGO but were not executed in this run. In particular, Windows `file:` URI and UNC path handling has unit-test coverage only; native Windows CI/runtime verification remains a follow-up caveat when Windows becomes a release target.
- **CGO-free build matrix is `linux/amd64` only for runtime.** All A01–A12 tests and benchmark runs executed on Linux/amd64.
- **Alpha dependency risk.** `sqlite-vec-go-bindings v0.1.7-alpha.2` is alpha software and only ABI-compatible with ncruces `v0.19.0`; the dependency guard and test suite must be rerun on any upgrade.
- **Same-DB eligibility only.** This task does not switch `internal/app`'s driver or mount `internal/vectors` on production routes. Production wiring requires later Gate 2/3 review and approval.
- **Lexical tenant predicate.** sqlite-vec metadata filtering is enforced inside the KNN query (`AND tenant_id = ?`); the adapter never post-filters in Go. Repository-level tenant-context enforcement is proved in G2-4.

## 6. Decision and evidence index

All required A01–A14 tests pass with the documented non-native runtime limitation. Per the hard decision rule in [gate2-execution-plan.md](../../gate2-execution-plan.md), **same-DB `ncruces/go-sqlite3 v0.19.0` + `sqlite-vec v0.1.7-alpha.2` is approved as eligible for production**, subject to the exact DSN/PRAGMA/config and pins recorded in [ADR-0002](../../architecture-decisions/0002-sqlite-driver-and-vector-store.md). The default `internal/app` driver remains unchanged in this PR.

Raw evidence:

- [environment.txt](environment.txt)
- [commands.txt](commands.txt)
- [matrix-output.txt](matrix-output.txt)
- [benchmark-output.txt](benchmark-output.txt)
- [cross-build.txt](cross-build.txt)
- [unit-tests.txt](unit-tests.txt)
- [race-tests.txt](race-tests.txt)
- [dependency-guard.txt](dependency-guard.txt)
- [module-versions.txt](module-versions.txt)
- [frontend-check.txt](frontend-check.txt) / [frontend-build.txt](frontend-build.txt) / [frontend-dist-diff.txt](frontend-dist-diff.txt)
- [capture.sh](capture.sh)
