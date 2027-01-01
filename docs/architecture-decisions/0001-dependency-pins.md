# ADR-0001 — Pin dependencies and Go toolchain

**Status:** Accepted with conditions (2026-12-31) — Gate 2 enablement note: G2-1 enabled ncruces/sqlite-vec and G2-2 enabled ADK/glebarez/GORM under the exact pins below, enforced by `scripts/check-dependencies.sh gate2`; see [ADR-0002](./0002-sqlite-driver-and-vector-store.md) and [ADR-0003](./0003-adk-session-persistence.md).
**Phase 0 review:** conditionally approved after evidence-level review.

## Context

PocketBase is pre-v1 and ADK Go v2 is evolving. Phase 0 verified actual APIs and compatibility using Go 1.27.1, PocketBase v0.40.6, ADK v2.11.0, ncruces/go-sqlite3 v0.19.0, and sqlite-vec bindings v0.1.7-alpha.2.

The sqlite-vec bindings declare an incompatible ncruces version in their own `go.mod` (v0.17.1) while their bundled WASM ABI only works with ncruces v0.19.0. That is both a supply-chain and maintenance risk.

## Decision

- Pin `github.com/pocketbase/pocketbase v0.40.6` (tagged release; never the fork's untracked `master`).
- Pin `google.golang.org/adk/v2 v2.11.0`.
- Require **Go >= 1.27.3** (PocketBase v0.40.6 changelog security floor; ADK v2.11.0 requires >= 1.26.12; PocketBase module declares `go 1.27`).
- Use Go's `toolchain` directive in `go.mod` to make the expected local/CI toolchain explicit; current baseline is `go 1.27.3` + `toolchain go1.27.5`.
- Record **Go 1.27.5** as the exact toolchain for CI and release builds in this phase. The local toolchain was upgraded from 1.27.1 to 1.27.5 before Gate 1.
- Commit `go.mod` and `go.sum` with exact versions and checksums.
- Pin `github.com/ncruces/go-sqlite3 v0.19.0` and `github.com/asg017/sqlite-vec-go-bindings v0.1.7-alpha.2` **only when the ADR-0002 same-DB experiment or separate vector store path is enabled**. Gate 1 bootstrap must not add these dependencies to the default binary. The approved versions remain fixed for Gate 2 experimentation.
- Pin `github.com/glebarez/sqlite v1.11.0` and `gorm.io/gorm v1.31.2` when the ADR-0003 ADK session factory is added in Gate 2.
- Add a CI assertion that checks the resolved `github.com/ncruces/go-sqlite3` version is exactly `v0.19.0` whenever sqlite-vec is present in the module graph.
- Do not use blanket `go get -u`. Upgrades require changelog review, a compatibility test, and backup/restore verification.
- Document the alpha status of `github.com/asg017/sqlite-vec-go-bindings v0.1.7-alpha.2` as an accepted technical risk for the vector path only.

## Consequences

- `go get -u` can silently break sqlite-vec ABI compatibility; CI must fail if ncruces moves off v0.19.0 while sqlite-vec is enabled.
- Gate 1 has a smaller dependency graph (PocketBase only). ADK, GORM, glebarez/sqlite, ncruces, and sqlite-vec versions stay recorded here and are added when their gates start.
- Every dependency upgrade must re-run the relevant compatibility test.
- Release builds must state the exact Go toolchain version (`1.27.5` in this phase).

## Evidence

- `../architecture-validation.md` §2, §3.5, §4
- `../phase0-evidence/` (source, module files, outputs, environment)
- CI dependency guard: `scripts/check-dependencies.sh` (`gate1` baseline; `gate2` preserves the exact approved pins)
