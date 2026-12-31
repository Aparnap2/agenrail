# ADR-0002 — SQLite driver and vector storage

**Status:** Accepted as experiment only; production driver decision **pending Gate 2 matrix** (2026-12-31)
**Phase 0 review:** approved experimental path; same-DB ncruces is **not** approved for production yet.

## Context

PocketBase's default pure-Go `modernc.org/sqlite v1.60.1` driver is the production reliability baseline. The PRD allows replacing it with ncruces + sqlite-vec only if all required compatibility tests pass; otherwise vectors use a separate local `vectors.db` behind `VectorStore`.

Phase 0 spikes showed:

- `ncruces/go-sqlite3 v0.19.0` + `sqlite-vec bindings v0.1.7-alpha.2` compiles and runs (`vec0`, KNN query, `vec_version()`).
- Using it via PocketBase `Config.DBConnect` for both `data.db` and `auxiliary.db` passed a basic spike: migrations, WAL (`journal_mode=wal`, `foreign_keys=1` on the inspected connection), 60 concurrent HTTP writes/reads, `app.CreateBackup` (`VACUUM INTO`), restart persistence, and CGO-free cross-compilation.
- Other ncruces versions were incompatible with the sqlite-vec WASM ABI in the spike.
- A ncruces DSN **must** use a `file:` URI prefix or pragmas become part of the filename.

A successful basic spike is not sufficient for production. The connection-level registration of vector modules across the actual `database/sql` pool, per-connection pragmas, auth/realtime/restore/crash behavior, and rollback remain unverified.

## Decision

### Reliability baseline

Keep PocketBase's **default pure-Go SQLite driver** as the production baseline until the Gate 2 matrix passes. `VectorStore` remains an independent interface so vector storage can change without changing Agenrail services.

### Gate 2 experiment and release gate

Before same-DB ncruces can be selected, all of the following must pass against the **exact driver configuration intended to ship** and be recorded in the evidence package:

| Test | Required result |
|---|---|
| Open multiple pooled DB connections | Every connection can execute `vec_version()` and find the `vec0` module |
| Create vector table on one connection, query from another | Successful |
| Concurrent vector inserts across pooled connections | No missing-module, locking, or corruption errors |
| Concurrent KNN queries with tenant filters | Correct tenant-filtered results |
| Connection pool churn (max idle/lifetime force new connections) | New connections retain vector functionality |
| Per-connection PRAGMAs (`foreign_keys=1`, WAL, busy timeout) | Applied to every relevant connection, not only one diagnostic query |
| Restart and reopen | Vector table and indexes remain queryable |
| Backup and restore into a fresh data directory | Restored vectors are queryable; PocketBase data is consistent |
| Migration rollback and re-apply against the shipping driver config | Clean rollback/re-apply and restore |
| Realtime/SSE under write load | Works with ncruces for both PocketBase DB handles |
| PocketBase auth flows | Owner/auth behavior works with ncruces |
| Crash (`SIGKILL`) recovery | No corruption; state reconciles as expected |
| URI/path escaping including Windows paths and special characters | Correct `file:` DSN construction |
| CGO-free cross-compilation | Builds for supported targets |

A small benchmark comparing same-DB and separate-DB retrieval latency and ingestion throughput must also be recorded; it is evidence for the complexity trade-off, not a release blocker.

### Production decision rule

- **All required tests pass:** same-DB ncruces becomes eligible for production; update this ADR to record the chosen configuration and remove all provisional language.
- **Any required test fails:** keep PocketBase's default driver (`modernc.org/sqlite`) and use a separate local `vectors.db` (ncruces v0.19.0 + sqlite-vec) behind `VectorStore`, with tenant filtering inside vector queries.

If same-DB is never selected, `ncruces` and `sqlite-vec` stay out of the default PocketBase DB driver path and exist only in the vector-store adapter.

## Consequences

- Same-DB vectors require exact pin `ncruces/go-sqlite3 v0.19.0` and careful `file:` URI construction/escaping.
- The default-driver baseline keeps the product decoupled from sqlite-vec ABI churn.
- Tenant filtering must be inside the query regardless of storage choice.
- Gate 3 connector/gateway work must not assume same-DB vectors.

## Evidence

- `../architecture-validation.md` §3.3, §3.4, §4, §5
- `../phase0-evidence/spikes/vec-spike/`
- `../phase0-evidence/spikes/pb-ncruces/`
- `../phase0-evidence/outputs/pb-ncruces-smoke.txt`
- `../phase0-evidence/outputs/cross-compile.txt`
