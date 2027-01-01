# G2-5 — Gate 2 exit review

_Date: 2026-12-31_
_Stack: PR #3 (G2-1 `95cdcb6`) → PR #4 (G2-2 `0454eb2`) → PR #5 (G2-3 `bffa5e7`) → PR #6 (G2-4 `446483e`) → this exit-review branch. All PRs are draft/pending merge at time of writing._
_Evidence index: [../README.md](../README.md)_

## 1. Verdict

**All eleven Gate 2 exit criteria are met with reproducible evidence** (see the checklist in [../README.md](../README.md)). Every required test ID passed: A01–A15, B01–B10, C01–C15, D01–D14 (164 pass lines in the final whole-module verbose run, 0 failures; whole-module `go test ./...` and `go test -race ./...` green; gofmt/vet/`go mod verify`/dependency guard green; frontend check/build/dist-diff green; five-target CGO-free cross-builds green).

**Gate 3 remains blocked.** Per the exit rule in [gate2-execution-plan.md](../../gate2-execution-plan.md), Gate 3 implementation may begin only after a human reviews this evidence package, the stacked PRs are merged, and Gate 3 is explicitly authorized. This review authorizes no Gate 3 implementation and adds none: no production vault, gateway, connectors, real ADK runtime wiring, or UI was built in Gate 2.

## 2. Final decisions recorded

| Decision | Outcome | Where |
|---|---|---|
| SQLite driver + vectors (ADR-0002) | **Same-DB ncruces `v0.19.0` + sqlite-vec `v0.1.7-alpha.2` approved eligible for production** (exact DSN/PRAGMAs/config recorded); production wiring awaits Gate 3 review. Fallback (default driver + separate `vectors.db`) remains available behind `VectorStore`. | ADR-0002, G2-1 evidence |
| ADK sessions (ADR-0003) | Dedicated `adk_sessions.db` via `internal/sessions` factory on ADK `session/database` (glebarez/GORM); fail-closed open; sanitizing wrapper; recovery reconciliation; retention policy; `VACUUM INTO` backup. `agent_runs`/`tool_steps` stay authoritative in production. | ADR-0003, G2-2 evidence |
| Approvals (ADR-0004) | Durable approval contract proved end-to-end (POC 3): canonical/v1 digest, tenant-scoped idempotency, atomic claim, pre-dispatch revalidation, `uncertain` + reconciliation, no-tx-during-provider, crash windows incl. real SIGKILL. Explicit operation-result resume contract (ADK confirmation APIs unused). | ADR-0004, G2-3 evidence |
| Tenant identity (G2-4) | Server-derived `TenantContext` everywhere; hash-only token fixture with revoked/expired/scope semantics; repository-level isolation proven adversarially (execution, sessions, vectors, fixture store); forged-tenant injection rejected/ignored in every surface tested. | G2-4 evidence |

## 3. Final whole-module evidence

Reproduce with `docs/gate2-evidence/exit-review/capture.sh` (all commands exit `0`; see [commands.txt](commands.txt)):

- [matrix-output.txt](matrix-output.txt) — `go test -count=1 -v ./...`: 164 pass lines, 0 fail (skips are crash-helper processes exercised as subprocesses).
- [unit-tests.txt](unit-tests.txt), [race-tests.txt](race-tests.txt), [vet.txt](vet.txt), [formatting.txt](formatting.txt) (empty = clean), [module-verify.txt](module-verify.txt), [dependency-guard.txt](dependency-guard.txt), [module-versions.txt](module-versions.txt).
- [cross-build.txt](cross-build.txt) — linux/amd64, linux/arm64, darwin/amd64, darwin/arm64, windows/amd64, CGO-free, `cmd/agenrail` + `./internal/...`.
- [frontend-check.txt](frontend-check.txt), [frontend-build.txt](frontend-build.txt), [frontend-dist-diff.txt](frontend-dist-diff.txt) (empty diff).
- [environment.txt](environment.txt) — Go 1.27.5, Linux/amd64.

## 4. What Gate 2 deliberately did not do

- No change to the production PocketBase driver in `internal/app` (Gate 1 default retained; same-DB switch is a Gate 3 wiring decision).
- No production secret vault, envelope encryption, real credentials, provider connectors, gateway REST surface, policy/budget engines, operator UI, file storage, or RAG ingestion. All providers/connectors/models in tests are deterministic fakes with sentinel secrets.
- No exactly-once external side-effect claim: proved guarantees are exactly-once internal transitions, at-most-once dispatch under provider key dedupe, and explicit `uncertain` reconciliation.
- PocketBase fork (`/home/aparna/Desktop/Agenrail`) untouched; no history rewrites at any step (stacked PRs, one commit per task).

## 5. Limitations carried into Gate 3 (explicit)

1. **Non-native runtime is compile-only.** linux/arm64, darwin/amd64, darwin/arm64, windows/amd64 compile without CGO but were not executed. Windows `file:` URI/UNC handling is unit-tested only; native Windows CI/runtime verification is a Gate 3/release follow-up.
2. **Driver-name collision at wiring time.** PocketBase's default modernc driver and glebarez both register the `sqlite` database/sql driver name; linking both in one binary panics at init. Gate 3 must build PocketBase with `no_default_driver` + ncruces (the ADR-0002 same-DB path) before linking glebarez-backed packages (`internal/sessions`, `internal/execution`, `internal/security`). The production binary today links only modernc via `internal/app`.
3. **Prototype schemas and fakes.** Execution/session linkage tables are `_proto` AutoMigrate schemas on single serialized connections; policy/secret/budget/token providers and connectors are fixtures. Gate 3 promotes versioned migrations, durable token/ledger stores, and real vault/connectors behind the same seams.
4. **Realtime authorization fixture.** D09 proves the trusted-tenant delivery pattern at the broker seam; PocketBase-native collection-rule realtime authorization is Gate 3 work (SSE mechanics proven in G2-1 A10).
5. **Alpha sqlite-vec pin.** `v0.1.7-alpha.2` only works with ncruces `v0.19.0`; the dependency guard enforces the pair and upgrades require a matrix rerun.
6. **Retention sweep scopes** are app/user-enumerated (ADK `List` limitation); production sweep needs a tenant/user registry (Gate 3).

## 6. Gate 3 authorization request

Gate 3 (secret vault, gateway/policy, connector registry, approvals/resume production wiring, spend ledger, real providers, operator UI) should start only when:

1. The stacked Gate 2 PRs (#3–#6 + this exit review) are reviewed and merged in stack order.
2. A human explicitly authorizes Gate 3 (changing this section's status).
3. The first Gate 3 task resolves limitation (2) above and re-runs the dependency guard + cross-builds.

Until then the Gate 1 binary remains the only production surface (`/health`, version endpoint, embedded placeholder UI), and Gate 2 packages remain prototype seams not wired into `internal/app`.
