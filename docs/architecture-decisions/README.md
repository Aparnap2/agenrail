# Architecture decision records

Phase 0 records for decisions verified on 2026-12-31 and updated after the evidence-level review. Existing product-level decisions remain in `../DECISIONS.md`; these ADRs capture implementation-specific evidence and status.

| ADR | Title | Status |
|---|---|---|
| [0001](0001-dependency-pins.md) | Pin dependencies and Go toolchain | Accepted with conditions |
| [0002](0002-sqlite-driver-and-vector-store.md) | SQLite driver and vector storage | Accepted — same-DB ncruces + sqlite-vec eligible for production (G2-1 evidence) |
| [0003](0003-adk-session-persistence.md) | ADK session persistence | Accepted — recovery/retention proved in G2-2 (pending merge) |
| [0004](0004-approval-contract.md) | Durable approval contract independent of ADK confirmation | Accepted — contract proved in POC 3/G2-3 (pending merge) |
| [0005](0005-repo-split-and-naming.md) | Repository split, module path, and config naming | Accepted and executed |
| [0006](0006-build-tag-driver-wiring.md) | Canonical builds use `-tags no_default_driver` | Accepted (Gate 3) |

Evidence: `../architecture-validation.md` and `../phase0-evidence/`.

**Current baseline:** Gate 1 is complete and tagged `v0.1.0-gate1` (`c975e9f`). Gate 2 has an execution plan only ([`../gate2-execution-plan.md`](../gate2-execution-plan.md)); no ADR status changes until Gate 2 proof tasks produce evidence.
