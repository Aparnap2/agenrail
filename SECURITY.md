# Security policy

## Reporting a vulnerability

Do not open a public issue for an exploitable vulnerability involving client data, credentials, authentication, tenant isolation, or tool execution.

Until a private security contact is published, use the repository host's private vulnerability reporting feature if available. Include reproduction steps, affected versions/commits, impact, and any proposed mitigation. Do not include real client secrets or personal data in a report.

## Supported versions

The project is pre-release. Once stable releases begin, the project should publish a clear support policy and security-fix backport policy here.

## Security-sensitive areas

- Tenant identity and repository scoping.
- Secret encryption, key handling, and credential injection.
- Connector allowlists, SSRF prevention, and argument validation.
- Human approval integrity and idempotency.
- File upload/download authorization.
- Vector-store tenant filtering.
- Backup, restore, and offboarding behavior.
