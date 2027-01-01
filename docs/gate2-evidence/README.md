# Gate 2 evidence index

_Status: Gate 2 implementation complete pending stacked-PR merge review (2026-12-31). Every task below committed reproducible tests plus raw captured output. See [exit-review/summary.md](exit-review/summary.md) for the final verdict and Gate 3 decision record._

Baseline: Gate 1 merged and tagged `v0.1.0-gate1` (`c975e9f`); Gate 2 plan merged as `748cf33`; PocketBase fork untouched throughout.

## Task index

| Task | Scope | Branch / PR | Commit | Evidence |
|---|---|---|---|---|
| G2-1 | SQLite/vector-store compatibility matrix (A01–A15), ADR-0002 | `feat/gate2a-sqlite-vector-matrix` → PR #3 | `95cdcb6` | [sqlite-vector/summary.md](sqlite-vector/summary.md) |
| G2-2 | ADK session persistence + recovery (B01–B10), ADR-0003 | `feat/gate2b-adk-session-recovery` → PR #4 (stacked on #3) | `0454eb2` | [adk-sessions/summary.md](adk-sessions/summary.md) |
| G2-3 | POC 3 unified execution + durable approvals (C01–C15), ADR-0004 | `feat/gate2c-poc3-execution-approvals` → PR #5 (stacked on #4) | `bffa5e7` | [poc3/summary.md](poc3/summary.md) |
| G2-4 | Tenant identity hardening + adversarial proof (D01–D14) | `feat/gate2d-tenant-security-proof` → PR #6 (stacked on #5) | `446483e` | [tenant-security/summary.md](tenant-security/summary.md) |
| G2-5 | Exit review (this index + final whole-module capture) | `docs/gate2-exit-review` (stacked on #6) | this branch | [exit-review/summary.md](exit-review/summary.md) |

Each task directory contains: `summary.md` (per-ID results), `capture.sh` (reproduction script), `environment.txt`, `commands.txt` (exact commands + exit codes, all `0`), `matrix-output.txt` (verbose test output), `unit-tests.txt`, `race-tests.txt`, `dependency-guard.txt`, `module-versions.txt`, `module-verify.txt`, `formatting.txt`, `vet.txt`, `cross-build.txt`, and frontend outputs (`frontend-check.txt`, `frontend-build.txt`, `frontend-dist-diff.txt`).

## Reproduction

From the repository root at the relevant branch tip:

```sh
docs/gate2-evidence/sqlite-vector/capture.sh    # G2-1
docs/gate2-evidence/adk-sessions/capture.sh     # G2-2
docs/gate2-evidence/poc3/capture.sh             # G2-3
docs/gate2-evidence/tenant-security/capture.sh  # G2-4
docs/gate2-evidence/exit-review/capture.sh      # G2-5 final whole-module run
```

No network access, real credentials, external providers, or LLM calls are used by any capture. Agent turns use deterministic in-memory fake models; provider calls go to deterministic in-process mock connectors. Cross-builds are compile-only off Linux/amd64 (see limitations in the exit review).

## Final Gate 2 exit checklist

| # | Criterion | Verdict | Evidence |
|---|---|---|---|
| 1 | SQLite/vector-store final decision recorded | ✅ PASS | ADR-0002 accepted: same-DB ncruces `v0.19.0` + sqlite-vec `v0.1.7-alpha.2` approved eligible; exact DSN/PRAGMA/config recorded. A01–A14 pass, A15 benchmark recorded ([sqlite-vector](sqlite-vector/summary.md)). Production wiring still awaits Gate 3 review. |
| 2 | ADK session persistence, mismatch detection, recovery, sanitization, retention, backup proven | ✅ PASS | B01–B10 ([adk-sessions](adk-sessions/summary.md); ADR-0003 accepted). |
| 3 | POC 3 allowed/approval/deny paths proven end-to-end through one execution service | ✅ PASS | C01, C11, C14 (allow/approval/deny via ADK-native and external HTTP paths on the shared service) ([poc3](poc3/summary.md)). |
| 4 | Durable approval state machine + resume survives restart | ✅ PASS | C02, C03, C09 (pending survives reopen and real SIGKILL; approve→dispatch resumes through the explicit operation-result contract). |
| 5 | Duplicate/replay/concurrent attempts rejected or reconciled safely | ✅ PASS | C04 (exactly-one dispatch/decision under races), C10, C14; D07 tamper invalidation. |
| 6 | Crash windows tested incl. `uncertain` reconciliation; no blind retry | ✅ PASS | C09 fault-hook matrix + SIGKILL subprocess; C10/C15 uncertain/reconcile/redispatch-same-key; B05 SIGKILL execution crash. |
| 7 | Tenant identity server-derived; adversarial cross-client/token/vector/realtime tests pass | ✅ PASS | D01–D06, D09, D13 ([tenant-security](tenant-security/summary.md)); C01/C11 tenant injection; D05 crafted-vector filters. |
| 8 | Policy/budget/token/client/secret revalidation demonstrated before dispatch | ✅ PASS | C06, C07, D07, D08 (digest mismatch, policy/budget/secret/token/tool/schema/expiry blocks with zero provider calls). |
| 9 | Remaining POC 1/2 checks resolved or explicitly documented as limitations | ✅ PASS (with documented limits) | D09 PocketBase-native realtime rules → Gate 3 fixture limit; D10 bootstrap/hooks proven; D11 ADK Web loopback + production absence; D12 migration/rollback shape. See exit review §5. |
| 10 | Exact pins, dependency guard, quality gates, CGO-free cross-builds, evidence package complete | ✅ PASS | `scripts/check-dependencies.sh gate2` green in every capture; whole-module unit+race green; 5-target CGO-free builds green; this index + per-task captures. |
| 11 | Limitations explicitly documented; no real provider execution or production secret handling added | ✅ PASS | Exit review §5 + per-task caveats; all providers/connectors are deterministic fakes; sentinel/hash-only fixtures; no production routes changed (D11 asserts `/proto/execute` absent in prod). |

## Environment (final capture)

See [exit-review/environment.txt](exit-review/environment.txt): Go `go1.27.5 linux/amd64` (`go 1.27.3` + `toolchain go1.27.5`), native runtime Linux/amd64; non-native targets compile-only.

## Decision record

Gate 2 exit verdict, limitations, and the Gate 3 authorization status are recorded in [exit-review/summary.md](exit-review/summary.md). In short: **all eleven exit criteria are met with evidence; Gate 3 implementation remains blocked until the stacked PRs are reviewed/merged and Gate 3 is explicitly authorized by a human.**
