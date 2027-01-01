# Operations guide

> **Current status:** Gates 1–5 implemented (pending final merge review for Gate 5). `agenrail serve` provides the operator console + owner/agent APIs; `agenrail doctor`, `agenrail backup`, and `agenrail restore` cover startup checks and disaster recovery. Canonical builds use `-tags no_default_driver` (ADR-0006).

## Deployment model

Agenrail is intended to run as one self-hosted Go executable or one Docker container. The production Svelte assets are embedded in the binary. The application data directory contains SQLite databases, local client files, backups (if configured there), and the generated master key when an external key is not supplied.

For production, keep backups and the KEK outside the live data directory and restrict filesystem access.

## Startup checks

The application serves `/health` for liveness and `/api/agenrail/v1/version` for build metadata. In later gates the application should verify:

- Data directory availability and permissions.
- Database open and migration status.
- Master-key availability and key version.
- File-store availability.
- Vector adapter readiness (or a clearly degraded optional status).
- Backup destination configuration.

Startup logs must not reveal secrets or key material.

## Backup and restore (implemented)

Stop-the-world is not required: `agenrail backup --dest <dir-or-zip.zip>` snapshots every SQLite store with `VACUUM INTO` plus the `files/` tree and writes a sha256 `manifest.json`. `.master.key` and `.owner-token` are **always excluded** — back them up separately through your own secure process.

`agenrail restore --from <backup-dir> --to <new-data-dir>` verifies every checksum before copying, refuses non-empty targets and poisoned backups containing key files, and (when `AGENRAIL_MASTER_KEY` is set) verifies the restored vault canary. After restore, copy `.master.key` into the target before first boot; boot fails closed with a clear error if the key is missing or wrong.

## Upgrade

Data directories are forward-compatible across gates: SQLite files are driver-independent (Gate 1 modernc files open under the Gate 3 ncruces wiring), and every store re-runs its idempotent migration on boot. Back up before upgrading and run `agenrail doctor` after.

## Backup policy

A backup must include the database(s) (including `adk_sessions.db` once present), required file data, schema/migration version, and a manifest describing the backup. The KEK must be backed up separately through a secure process. A backup that omits the KEK may contain encrypted secrets that cannot be recovered.

The implementation should support:

1. Consistent database backup (using the database's supported backup mechanism, not a blind copy of an actively written WAL database).
2. File snapshot or coordinated file copy.
3. Backup manifest and checksums.
4. Restore into a clean data directory.
5. Restore verification with the correct KEK.
6. Retention and cleanup policy.

## Restore drill

At least one restore test must be performed before production use and after material storage or migration changes. Confirm that the application starts, owner authentication works, documents are available, and encrypted secrets can be decrypted with the separately stored KEK.

## Client offboarding (implemented)

Owner API: `GET /api/agenrail/v1/clients/{id}/export` downloads the sanitized export (metadata only — no plaintext secrets or token values). `DELETE /api/agenrail/v1/clients/{id}?confirm=purge` revokes tokens/links, deletes vault secrets, knowledge vectors, execution/spend rows, files, and the client row in dependency order, and appends a line to `purge-audit.log` in the data directory. Historical backups are not rewritten by a live purge.

## Client offboarding

1. Verify owner authorization and require explicit confirmation.
2. Export client documents, configuration, and eligible non-secret logs.
3. Do not include plaintext credentials or active bearer tokens in exports.
4. Revoke agent tokens and intake links.
5. Remove active secrets and wrapped DEKs.
6. Delete live files, vector records, and client records according to dependency order.
7. Record an audit event.
8. Apply the backup retention schedule to historical copies.

A live purge does not erase historical backup copies. State this limitation in the UI.

## Health and triage

The Morning Triage surface should prioritize pending approvals, failed or loop-stopped runs, missed heartbeats, expiring credentials, and clients approaching spend thresholds. Alert generation must be idempotent and must avoid repeated alert storms.

## Incident response

If a token or secret may be compromised:

- Revoke the affected agent token or secret slot.
- Rotate the provider credential at the upstream provider.
- Review audit events and affected runs.
- Check for off-path access that bypassed Agenrail.
- Restore or reissue only the minimum required client access.
- Document the incident and any policy changes.
