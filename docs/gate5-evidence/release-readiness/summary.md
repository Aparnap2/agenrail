# Gate 5 — Production readiness and release evidence

_Date: 2026-12-31_
_Branch: `feat/gate5-release-readiness` (from merged Gate 4 `main` `9a3e925`)_
_Reproduce: `docs/gate5-evidence/release-readiness/capture.sh` (all exit `0`; [commands.txt](commands.txt))_

## Scope delivered (Slice 10 / roadmap Gate 5)

| Area | Result |
|---|---|
| Backup | `internal/backup`: `VACUUM INTO` snapshots of every SQLite store (PocketBase data/aux, sessions, ledger, vault, clients, spend, knowledge, vectors) + `files/` tree + sha256 `manifest.json`. `.master.key`/`.owner-token` excluded by construction (asserted in tests). Zip archives supported (`agenrail backup --dest x.zip`). |
| Restore | Checksum-verify before copying; refuse non-empty targets and poisoned backups containing key files; optional master-key canary verification against the restored vault (correct key restores + decrypts; wrong key refused; no key → boot fails closed, never silently generates). Covered end-to-end in `TestBackupRestoreWithKeyVerification` + corrupt/non-empty cases. |
| Export & purge | Sanitized JSON export (metadata only — no plaintext secrets/tokens; asserted). Purge revokes tokens/links first, then deletes vault → knowledge vectors → execution ledger → spend → client store (files included) in dependency order, with a surviving `purge-audit.log` line. Owner endpoints: `GET …/clients/{id}/export`, `DELETE …/clients/{id}?confirm=purge`. Covered in `TestGate5MaintenanceExportPurge`. Historical backups are not rewritten (documented retention limit). |
| Health jobs | `RunMaintenanceOnce` (also on a 1-minute ticker in `serve`): expire stale approvals, reconcile stuck `executing` steps older than 1h via provider status (unknown → `uncertain`, never blind redispatch), 30-day session retention sweep, heartbeat-overdue warnings. Covered in `TestGate5MaintenanceExportPurge`. |
| CLI | `agenrail doctor` (data dir, key files/perms, DB presence, listen addr), `agenrail backup`, `agenrail restore`, loopback-only `agenrail dev-agent`, `serve`, `version`. |
| Docker | Multi-stage distroless nonroot image with writable `/data` volume ownership fixed; verified live: `version` runs, `doctor` reports fresh state, `serve` answers `/health` + SPA and creates all stores. Bind-mount data dirs must be writable by uid 65534 (documented in Dockerfile behavior; anonymous volumes work out of the box). |
| Release pipeline | `scripts/release.sh` (5-target CGO-free tagged builds + `SHA256SUMS.txt`, verified locally producing all artifacts + working linux binary) and `.github/workflows/release.yml` (tag-triggered build + artifact upload + version smoke). |
| Upgrade | SQLite files are driver-independent; restart/reopen + migration idempotence covered across gates (Gate 1 restart tests, Gate 3 E2E restart, Gate 5 maintenance on reopened stores). `agenrail doctor` is the post-upgrade check. |
| Docs | Operations guide (backup/restore/upgrade/purge), roadmap/TODO/CHANGELOG/DECISIONS statuses updated. |

## Verification

- [matrix-output.txt](matrix-output.txt): 184 pass lines, 0 failures (`go test -tags no_default_driver -count=1 -v ./...`).
- [unit-tests.txt](unit-tests.txt) / [race-tests.txt](race-tests.txt): whole-module green (tagged).
- [cross-build.txt](cross-build.txt): 5 targets CGO-free tagged builds pass (compile-only off-Linux).
- Frontend check/test/build + dist diff green ([frontend-test.txt](frontend-test.txt)).
- Release script executed locally: all 5 binaries + checksums produced; linux binary `version`/`doctor` verified.
- Docker image built and smoke-tested (`/health` ok, SPA 200, all stores created on a fresh volume).

## Known limits (explicit)

1. **Windows runtime remains compile-only** (no native execution in CI/local); path handling is unit-tested.
2. **Real provider connectors + real embedding provider** remain code-registration/interface work (Gate 3 gaps carried): the release registry wires mocks + knowledge.search; operators add HTTP tools by code registration.
3. **Blueprint JSON import/export (P1)** deferred (snapshots stored/exposed).
4. **Untagged builds** of glebarez-linking packages panic at init (ADR-0006) — canonical tagged builds everywhere (CI, Docker, release script, captures).
5. **Backup while serving** uses per-store VACUUM snapshots taken sequentially (stores are snapshotted one-by-one, not in one cross-store transaction); for strict cross-store consistency stop the server or accept per-store point-in-time semantics. Restore-then-boot is the verified path either way.
6. **govulncheck / license scan** not added to CI (would require new tooling downloads); GitGuardian secret scanning remains in CI. Recorded as a follow-up, not a blocker for this gate's stated criteria.

## §16-style end-to-end coverage map

Clean start (Gate 1 tests) → bootstrap + key warning (Gate 4 setup) → blueprint client (Gate 3 E2E) → intake secret+document (Gate 3 E2E) → ciphertext-only (vault scan tests) → scoped token (clients/gateway tests) → knowledge search (Gate 3 E2E) → cross-client denial (Gate 2 D-tests + Gate 3) → pending approval zero-call (Gate 3 E2E) → approve → exactly one execution (E2E spend=25 once) → reject second (E2E 409 on dispatch) → loop breaker at 3 (gateway test) → spend reserve/reconcile (gateway tests) → restart recovery (E2E second boot) → backup restore with key (backup tests) → export/purge with revocation + audit (Gate 5 test) → CGO-free release builds (release script + CI). Automated equivalent of the 17-step scenario passes in CI.
