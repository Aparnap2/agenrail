# ADR-0002 — SQLite driver and vector storage

**Status:** Accepted (2026-12-31) — same-DB ncruces + sqlite-vec is approved as eligible for production. Production wiring is not changed in the G2-1 PR; it awaits Gate 3 review and approval.
**Phase 0 review:** experimental path superseded by the G2-1 matrix result.
**G2-1 evidence:** [docs/gate2-evidence/sqlite-vector/summary.md](../gate2-evidence/sqlite-vector/summary.md)

## Context

PocketBase's default pure-Go `modernc.org/sqlite` driver was the production reliability baseline. The PRD allows replacing it with ncruces + sqlite-vec only if all required compatibility tests pass; otherwise vectors use a separate local `vectors.db` behind `VectorStore`.

Phase 0 spikes showed the ncruces/sqlite-vec combination works in a basic spike, but the connection-level registration, per-connection pragmas, pool behavior, realtime, auth, backup/restore, migration rollback, crash recovery, URI handling, and benchmark remained unverified.

The Gate 2 matrix (G2-1) verified all required tests. The result is recorded in [docs/gate2-evidence/sqlite-vector/summary.md](../gate2-evidence/sqlite-vector/summary.md).

## Decision

### Selected path: same database, ncruces driver

With the exact Gate 2 pins, all required A01–A14 tests pass. The hard decision rule therefore selects the same-DB path:

- PocketBase's `data.db` and `auxiliary.db` are opened with the ncruces driver (`github.com/ncruces/go-sqlite3 v0.19.0`).
- The same module registers the sqlite-vec `vec0` extension for every ncruces connection.
- Agenrail keeps a minimal `vectors.VectorStore` boundary and an ncruces/sqlite-vec adapter (`internal/vectors/sqlitevec`) so vector storage can change without touching services.
- Tenant filtering is enforced inside the sqlite-vec KNN query; the adapter never post-filters results in Go.
- Production wiring is not performed in this PR. `internal/app` still uses the default driver, and Gate 3 review/approval is required before any production switch.

### Exact connection configuration

The experiment harness uses:

- `pocketbase.NewWithConfig` with `HideStartBanner: true`, the intended data directory, and `DBConnect: gate2.Connect`.
- `gate2.Connect` builds a `file:` DSN via `vectors.FileDSN(path, vectors.SQLitePragmas()...)`, then opens `dbx.Open("sqlite3", dsn)`.
- Ordered pragmas (identical to PocketBase's default list minus the modernc-only `_defensive=1`):
  1. `busy_timeout(10000)`
  2. `journal_mode(WAL)`
  3. `journal_size_limit(200000000)`
  4. `synchronous(NORMAL)`
  5. `foreign_keys(ON)`
  6. `temp_store(MEMORY)`
  7. `cache_size(-32000)`
- Path bytes are percent-encoded per SQLite URI rules; spaces, `#`, `?`, `%`, and non-ASCII are encoded. Unix relative/absolute paths, Linux absolute paths with special characters, Windows drive paths, and UNC paths are covered by unit tests. Windows and non-Linux runtimes were compile-only in G2-1; native Windows runtime verification remains a documented limitation.
- Pool defaults used for shipping-config tests are PocketBase defaults: `data.db` `120` max open / `15` idle; `auxiliary.db` `20` max open / `3` idle. The pool-churn test explicitly reduces these limits to force recycling.

### Vector adapter contract

- `internal/vectors` defines `VectorStore` (`Upsert`, `Delete`, `Search`, `Close`) and the `file:` DSN builder plus pragma list.
- The adapter stores vectors in a vec0 virtual table (`agenrail_vector_embeddings`) with a metadata table (`agenrail_vector_items`) mapping `(tenant_id, item_id)` to the vec0 rowid.
- `Upsert` validates tenant/item IDs and vector dimension/finiteness, then replaces the existing row inside one transaction (metadata rowid, delete, insert). Replacing an existing item never creates a duplicate vec row.
- `Delete` removes the item and its vec row; deleting an absent item is a no-op.
- `Search` uses a sqlite-vec KNN query with the tenant predicate inside the SQL (`embedding MATCH ? AND k = ? AND tenant_id = ?`) and never returns rows from another tenant.
- `Open`/`NewWithDB` create the vec0 tables on first use; the caller owns `Close` for handles it created via `NewWithDB`.

## Consequences

- Same-DB vectors require the exact pin `github.com/ncruces/go-sqlite3 v0.19.0` and sqlite-vec `v0.1.7-alpha.2`; the dependency guard enforces these whenever present.
- The default driver (`modernc.org/sqlite`) remains the baseline until production wiring is approved in a later task.
- Any future production switch must wire the ncruces driver and this `VectorStore` adapter without changing service contracts.
- The known limitation stands: non-Linux runtimes were not executed in G2-1, and sqlite-vec remains alpha software. Upgrade or new-platform runtime verification must re-run the matrix.

## Evidence

- G2-1 matrix evidence: [../gate2-evidence/sqlite-vector/summary.md](../gate2-evidence/sqlite-vector/summary.md)
- Dependency pins: [ADR-0001](./0001-dependency-pins.md)
- Gate 2 execution plan: [../gate2-execution-plan.md](../gate2-execution-plan.md)
