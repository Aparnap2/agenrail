# Operations guide

> **Current status:** Gate 1 provides `agenrail serve`, `/health` liveness JSON, `/api/agenrail/v1/version`, an embedded placeholder UI, and data under `AGENRAIL_DATA_DIR` (`data.db`, `auxiliary.db`). Backup/restore, key management, and production checks below are planned for later gates; do not deploy with real client credentials yet.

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
