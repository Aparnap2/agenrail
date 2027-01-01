# G2-4 — Tenant identity, authorization, and remaining POC 1/2 proof evidence

_Date: 2026-12-31_
_Baseline: G2-3 branch `feat/gate2c-poc3-execution-approvals` (`bffa5e7`, PR #5 open)_
_Branch: `feat/gate2d-tenant-security-proof` (stacked on G2-3)_
_Scope: adversarial fixtures only — token lifecycle (hash-only storage), tenant-scoped repositories, realtime broker, owner bootstrap/hook shapes, ADK Web address guard. No production vault/UI/routes._

## 1. Environment and configuration

- Environment capture: [environment.txt](environment.txt)
- Go `1.27.5`; pins unchanged (`scripts/check-dependencies.sh gate2` green, [module-versions.txt](module-versions.txt)).
- The single token→tenant seam from G2-3 is hardened with `execution.TokenService`: issuance stores only SHA-256 hashes; verification distinguishes invalid/malformed, expired, revoked, and wrong-scope. Originating token ID is frozen on each step and revalidated at dispatch (revocation/expiry between approval and dispatch blocks execution).
- Repository-level enforcement points: `internal/execution` (steps/approvals/audit tenant-scoped), `internal/sessions` tenant-scoped ownership helpers, `internal/vectors/sqlitevec` (tenant predicate inside SQL), and the `internal/security` fixture store (records/file metadata, every query `WHERE tenant_id = ?`).
- **Driver-name caveat (Gate 3 wiring):** PocketBase's default modernc driver and glebarez both register the `sqlite` database/sql driver name and cannot coexist in one binary. The production binary today links only modernc (via `cmd/agenrail` → `internal/app`); Gate 3 must build PocketBase with `no_default_driver` + the approved ncruces driver (ADR-0002 same-DB path) before linking glebarez-backed packages. D11's production-absence test therefore lives in `internal/app` rather than with the glebarez fixtures.

## 2. Reproduction

```sh
docs/gate2-evidence/tenant-security/capture.sh
```

Records every command and exit status in [commands.txt](commands.txt); all exited `0`.

- Adversarial matrix (verbose): [matrix-output.txt](matrix-output.txt) — 129 pass lines incl. subtests across `internal/security`, `internal/execution`, `internal/sessions`, `internal/vectors/sqlitevec`, `internal/vectors/gate2`, `internal/app`; 0 failing.
- Formatting/vet/module/guard/versions: [formatting.txt](formatting.txt), [vet.txt](vet.txt), [module-verify.txt](module-verify.txt), [dependency-guard.txt](dependency-guard.txt), [module-versions.txt](module-versions.txt).
- Unit + race (whole module): [unit-tests.txt](unit-tests.txt), [race-tests.txt](race-tests.txt).
- Frontend: [frontend-check.txt](frontend-check.txt), [frontend-build.txt](frontend-build.txt), [frontend-dist-diff.txt](frontend-dist-diff.txt) (empty diff).
- Cross-builds: [cross-build.txt](cross-build.txt) (compile-only for non-Linux).

## 3. Results

| ID | Test(s) | Result | Notes |
|---|---|---|---|
| D01 | `TestD01TokenLifecycleFailures` | PASS | Malformed/unknown/`agt_`-prefix violations → `ErrInvalidToken`; expired → `ErrTokenExpired`; revoked → `ErrTokenRevoked`; wrong scope → `ErrTokenScope`. Revoked token via HTTP ⇒ 401 with 0 provider calls (no partial execution). |
| D02 | `TestD02TenantInjectionViaHTTP` (execution), `TestD02ClaimedTenantRejectedByHook` (security), `TestC01…` (ADK args, G2-3) | PASS | `client_id`/`tenant_id` in query, `X-Client-Id`/`X-Tenant-Id` headers, and body cannot override the token tenant; repository hook rejects forged tenant claims (`ErrTenantMismatch`) and fills blank claims from the trusted context. |
| D03 | `TestD03CrossTenantExecutionResources`, `TestD03CrossTenantRecordsAndFiles`, `TestD04…` | PASS | Client B cannot read/update/delete Client A's records or file metadata (exact IDs known); execution steps/approvals/audit cross-tenant ⇒ `ErrStepNotFound`/`ErrTenantMismatch`; same idempotency key under two tenants stays independent; owning tenant unaffected. |
| D04 | `TestD04SessionOwnershipTenantScoped` | PASS | Session→one tenant/run mapping enforced: cross-tenant `GetSessionForTenant`/`GetLinkByRunForTenant` fail closed as not-found; mismatched run ⇒ `run_missing`; orphans flagged unscoped but invisible tenant-scoped; empty tenant always errors. |
| D05 | `TestD05TenantFilteringAdversarial` (+ G2-1/G2-3 tenant tests) | PASS | Crafted tenants (`' OR '1'='1`, `%`, `TENANT-A`, whitespace variants, DROP-TABLE string) match literally only (parameterized SQL); identical item/embedding under both tenants never leaks with oversized `k`; cross-tenant delete by known item ID leaves the victim row intact; table survives injection attempts. |
| D06 | `TestD03CrossTenantRecordsAndFiles` (anon cases) + tenant-helper empty-context cases | PASS | Direct repository calls with missing/null tenant fail (`ErrMissingTenant`) for records, files, and session helpers — enforcement is in repositories/queries, not only HTTP/UI. |
| D07 | `TestD07RepositoryLevelTamperingInvalidates` (extends C06) | PASS | DB-level tampering after approval — step `tenant_id`, approval-record `digest`, run `tenant_id` — invalidates approval/execution (`ErrTenantMismatch`/`ErrDigestMismatch`/revalidation block) with 0 provider calls. Covered-field provider mutations remain from C06. |
| D08 | `TestD08TokenRevocationBlocksDispatch` (extends C07) | PASS | Revoking the originating token between approval and dispatch blocks dispatch (`ErrRevalidationFailed`, 0 calls); policy/budget/secret/tool/expiry legs remain from C07. |
| D09 | `TestD09RealtimeBrokerTenantAuthorization` | PASS | Fixture broker binds subscriptions to the trusted tenant (forged `requestedTenant` ignored); events deliver only to same-tenant subscribers; owner publish requires `Owner` and reaches only the target tenant; anonymous subscribe fails closed. Limitation: PocketBase-native realtime collection-rule authorization is Gate 3 (SSE mechanics themselves proved in G2-1 A10). |
| D10 | `TestD10OwnerBootstrapRaceSafe`, `TestD10CollectionHookEnforcesTenantClaim`, `TestD10ConcurrentSuperuserBootstrapExactlyOnce` | PASS | Fixture owner bootstrap: 8 concurrent attempts ⇒ exactly 1 success, 1 persisted owner. Real PocketBase shape: `OnRecordCreateRequest` hook rejects forged tenant claims (400, nothing persisted) and accepts matching claims; 8 concurrent first-superuser creates with one email ⇒ exactly 1 persisted. |
| D11 | `TestD11ADKWebLoopbackOnlyAndAbsentFromProduction`, `TestProductionExcludesGate2Surfaces` | PASS | `ValidateADKWebAddr` accepts loopback (`127.0.0.1`, `[::1]`, `localhost`, port 0) and rejects `0.0.0.0`, `:port`, LAN IPs, hostnames without explicit opt-in; default mirrors ADK's own launcher (`127.0.0.1`). Production handler: `POST /proto/execute` non-OK (not mounted), no ADK web surface, `/health` intact. |
| D12 | `TestD12PrototypeSchemaMigrateAndRepair` (+ G2-1 A07/A09 PocketBase rollback) | PASS | Fresh-dir migrate creates all prototype tables; dropping `pending_approvals_proto` and reopening re-migrates it while a succeeded step remains readable; new sensitive flow works after repair. PocketBase app-migration rollback/reapply with vector data remains G2-1 A09; ADR-0002 chose same-DB, so the default-driver fallback branch of D12 is not taken (automatic-migration shape documented for Gate 3 versioned migrations). |
| D13 | `TestD13SecretSweepExecutionStore` (+ C13, B07) | PASS | Plain token and secret sentinel absent from execution DB bytes, audit details, and error surfaces; only token hash/ID persist. Combined with C13 (result/error redaction) and B07 (session sanitization) sweeps. |
| D14 | capture gates (`dependency-guard.txt`, `cross-build.txt`, unit/race outputs) | PASS | `scripts/check-dependencies.sh gate2` green with exact pins (ncruces `v0.19.0` enforced, ADK/glebarez/GORM exact); CGO-free cross-builds of `cmd` + `internal/...` pass for all five targets (compile-only off-Linux); whole-module tests green under `-race`. |

## 4. Remaining POC 1/2 status

- **POC 1 (PocketBase embed):** owner bootstrap shape + collection hook proven (D10); realtime authorization fixture proven with PocketBase-native rules deferred to Gate 3 (D09); migration rollback/reapply proven (G2-1 A09, D12).
- **POC 2 (ADK runtime):** local-only ADK Web addressing proven and production absence asserted (D11); G2-2 covers session recovery/error surfaces.

## 5. Limitations / caveats

- Token fixture is in-memory (hash-only storage proved; durable issuance/revocation persistence is Gate 3).
- `internal/security` store/broker are fixture-grade seams proving the repository-level pattern; production file storage, PocketBase realtime rules, and RAG retrieval shaping are Gate 3+.
- Driver-name collision (modernc vs glebarez `sqlite`) must be resolved at Gate 3 wiring via `no_default_driver` + ncruces (see §1).
- Non-native runtimes compile-only.

## 6. Decision

All D01–D14 criteria pass under `go test ./...` and `-race`. The G2-4 adversarial suite runs automatically in the standard test command (no separate integration tag), satisfying the acceptance rule.

Raw evidence: [environment.txt](environment.txt) · [commands.txt](commands.txt) · [matrix-output.txt](matrix-output.txt) · [unit-tests.txt](unit-tests.txt) · [race-tests.txt](race-tests.txt) · [dependency-guard.txt](dependency-guard.txt) · [module-versions.txt](module-versions.txt) · [cross-build.txt](cross-build.txt) · [capture.sh](capture.sh)
