# Gate 3 — Secure product core evidence

_Date: 2026-12-31_
_Branch: `feat/gate3-secure-product-core` (from merged Gate 2 `main` `b34e285`)_
_Build note: canonical builds/tests use `-tags no_default_driver` (ADR-0006)._

## 1. Environment and reproduction

- Environment: [environment.txt](environment.txt) (Go 1.27.5, Linux/amd64 native; other targets compile-only).
- Reproduce: `docs/gate3-evidence/secure-core/capture.sh` — all commands exit `0` ([commands.txt](commands.txt)).
- Matrix: [matrix-output.txt](matrix-output.txt) — 181 pass lines, 0 failures (`go test -tags no_default_driver -count=1 -v ./...`).
- Gates: [formatting.txt](formatting.txt), [vet.txt](vet.txt), [module-verify.txt](module-verify.txt), [dependency-guard.txt](dependency-guard.txt), [module-versions.txt](module-versions.txt), [unit-tests.txt](unit-tests.txt), [race-tests.txt](race-tests.txt), frontend outputs, [cross-build.txt](cross-build.txt) (5 targets, tagged, CGO-free).

## 2. Slice results (mapped to PRD criteria groups)

| Slice | Criteria | Evidence (tests) | Result |
|---|---|---|---|
| 2 Vault (SEC-01..09) | `TestVaultRoundTripRotateRevokeExpiry`, `TestVaultWrongKeyAndMissingKeyFailClosed`, `TestVaultTamperAndAADBinding` | PASS — per-secret DEK + wrapped DEK (AES-256-GCM), versioned AAD (client/slot/purpose/version), persisted nonce/key/AAD versions, env/file master key (0600 atomic create, never silently replaced; missing key over existing data fails closed with clear error), masked views only, TestSecret never returns plaintext, plaintext absent from DB file, tamper/cross-client swap/wrong-key all fail. Decrypt only via execution SecretAdapter into connector Call (in-memory). |
| 3 Clients/tokens (CLI-01..05, TOK-01..06) | `TestClientLifecycleAndBlueprintSnapshot`, `TestClientTokensLifecycle` | PASS — lifecycle graph enforced, unique immutable slug, blueprint snapshot frozen at clone, cap+currency stored, hash-only tokens (prefix-only views, plaintext absent from DB), multi-token scopes/expiry/revocation/last-used, identity from token record only, revoked/paused-client tokens refused next request. Blueprint JSON export/import (CLI-06, P1) deferred — snapshot JSON is stored and exposed on the client view. |
| 4 Intake/blueprints/files | `TestIntakeLinksAndFiles`, E2E intake steps | PASS — 3 starter blueprints, hashed expiring revocable use-capped intake links bound to one client, intake secret encrypted immediately (vault), file intake with size/MIME/sanitized-name/opaque-key rules + integrity-checked reads, cross-client denial, intake documents auto-indexed. Public intake *page* UI is Gate 4. |
| 5 ADK runtime | `TestAgentRuntimePermittedAndApprovalFlows` (Slice 5), D11 loopback (Gate 2) | PASS — `internal/agent.Runtime`: llmagent tools routed in-process through gateway (no loopback HTTP), persistent sessions + run links (reconcile ok), approval pause/resume via explicit operation-result contract, sanitized events only, scripted-model restart/replay proof. `dev-agent` command validates loopback-only and delegates to ADK full launcher; production `serve` mounts no ADK Web (asserted in Gate 2 D11 + app tests). |
| 6 Gateway/policy (POL-01..03, SSRF) | `TestGatewayAllowPathSpendAndScopes`, `TestHTTPConnectorSSRFHardening` | PASS — registry with stable name/version/schema/cost/scopes; default-deny unconfigured; schema type validation before execution; token scope enforcement; HTTP connector: fixed URL/method from config only, allowlisted hosts, DNS/IP guard (blocks private/loopback/link-local/metadata unless explicit loopback opt-in), redirect re-validation, size bounds, timeouts, secret only as header to allowlisted host, 5xx/429 ambiguous vs 4xx deterministic. Versioned routes `/api/agent/v1/*` + owner `/api/agenrail/v1/*`; approval waits return `202`. |
| 7 Approvals/spend (POL-04..10, BUD-01..07, RUN loop) | `TestGatewayApprovalFlowWithVaultSecret`, `TestGatewayBudgetCapAndConcurrentReserve`, `TestGatewayLoopBreaker`, `TestGatewayHeartbeat`, E2E approval steps | PASS — durable approvals (Gate 2 engine on production providers), single-use + revalidation (Gate 2 C07/D07/D08), append-only spend ledger with atomic reservations (concurrent test: exactly 3×30 fits cap 100), estimated==quoted settled as actual, unmetered acknowledged reservations for unknown-cost tools, 80% warning + cap-reached in summary, currency from client record (no invented FX), loop breaker at 3 identical failures, heartbeat record/status. |
| 8 RAG (RAG criteria) | `TestKnowledgeIngestAndTenantSearch`, `TestKnowledgePDFExtractionAndDelete`, `TestKnowledgeConnector`, E2E search | PASS — TXT/PDF extraction, deterministic chunking, pluggable `EmbeddingProvider` (offline hash embedder wired; provider interface for real embeddings), `VectorStore` sqlite-vec with tenant predicate inside SQL + metadata re-check, source metadata on hits, delete cascades vectors, crafted/known-ID cross-tenant retrieval denied. |

Production wiring (app): PocketBase on ncruces same-DB (`vectors.PocketDBConnect`, ADR-0002/0006), owner-token file (0600, hashed comparison), combined handler routing `/api/agent/*`, `/api/agenrail/v1/*`, `/api/intake/*` to the gateway mux and everything else to the Gate 1 PocketBase surface. `agenrail doctor` and loopback-only `agenrail dev-agent` commands added.

## 3. End-to-end proof

`TestGate3EndToEnd` (internal/app): clean boot → setup status → blueprint client → live → scoped token → masked owner secret + intake secret → intake document indexed → ciphertext-only vault DB scan → knowledge.search via gateway → messaging.send pending (202, zero spend) → approve+dispatch (25 micros settled exactly once) → idempotent replay (still 25) → reject second (dispatch 409) → close/reopen restart recovery (step succeeded + search hits persist).

## 4. Known gaps carried forward (explicit)

1. **Real provider connectors are code-registered, not operator-configured.** `HTTPConnector` is implemented and SSRF-tested, but the default production registry wires `knowledge.search` plus deterministic mock connectors (`messaging.send`, `crm.upsert_lead`, `sandbox.echo`). Registering a real HTTP tool requires a code change in `internal/app` wiring today; a config-driven connector file is Gate 5 hardening.
2. **Embedding provider is the offline hash embedder.** The interface is production-shaped; no external embedding API is called (by design in tests; operator wiring deferred).
3. **Blueprint export/import JSON (CLI-06, P1)** not implemented; snapshots are stored/exposed.
4. **Untagged builds** of packages linking glebarez + PocketBase default driver panic at init (ADR-0006); canonical tagged builds are documented and used in CI/Docker/captures.
5. **Non-native runtimes compile-only** (as Gates 1–2).
6. **Intake/operator UI** is Gate 4; APIs here are UI-ready (masked views, 202 semantics, SSE audit stream).

## 5. Decision

Gate 3 criteria as scoped above pass with evidence. Remaining gaps are explicit above and do not block Gate 4.
