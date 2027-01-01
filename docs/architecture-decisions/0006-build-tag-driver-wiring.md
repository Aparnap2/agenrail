# ADR-0006 — Canonical builds use `-tags no_default_driver`

**Status:** Accepted (2026-12-31, Gate 3)
**Evidence:** Gate 2 D11 driver-collision finding; Gate 3 wiring.

## Context

PocketBase's default pure-Go driver (`modernc.org/sqlite`) and `glebarez/sqlite` (used by `internal/sessions`, `internal/execution`, and Gate 3 product stores) both register the `database/sql` driver name `sqlite`. Linking both into one binary panics at init (`sql: Register called twice for driver sqlite`, reproduced in Gate 2).

ADR-0002 approved the same-DB ncruces path: PocketBase opens `data.db`/`auxiliary.db` via `ncruces/go-sqlite3` (driver name `sqlite3`, sqlite-vec registered) through `vectors.PocketDBConnect`. With PocketBase's `no_default_driver` build tag, its `db_connect.go` (modernc import) is excluded and its `db_connect_nodefaultdriver.go` requires the configured `DBConnect` — which Agenrail sets — so modernc leaves the binary entirely and glebarez (`sqlite`) coexists with ncruces (`sqlite3`).

## Decision

- Canonical Agenrail builds (CI, Docker, release scripts, evidence captures) compile and test with `-tags no_default_driver`.
- `internal/app` always sets `DBConnect: vectors.PocketDBConnect` (ncruces + sqlite-vec, exact PRAGMAs). Untagged local `go build`/`go test` of packages that link glebarez alongside PocketBase's default driver will panic at init; this is documented, and CI is the authority.

## Consequences

- Gate 1 data directories (created by modernc) remain readable: SQLite file format is driver-independent; migrations/idempotence were re-verified under ncruces in Gate 2 (A07/A09) and Gate 3 app tests.
- The production binary no longer links modernc.org/sqlite unless a package reintroduces it; dependency guard still reports it transitively via PocketBase's module graph when the tag is absent — module graph ≠ linked binary.
- Any future package importing a second `sqlite`-named driver must go through this ADR.

## Evidence

- `../gate2-evidence/tenant-security/summary.md` §1 (collision reproduced)
- `../gate2-evidence/sqlite-vector/summary.md` (ncruces same-DB matrix)
- CI `.github/workflows/ci.yml` (tagged Go gates)
