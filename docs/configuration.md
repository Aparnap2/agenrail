# Configuration reference

> This is the intended configuration contract. Gate 1 implements only the configuration needed by the application bootstrap (`AGENRAIL_DATA_DIR`, `AGENRAIL_LISTEN_ADDR`, `AGENRAIL_LOG_LEVEL`). Other variables are recorded here so later slices implement one consistent contract; they are not claimed to be active until their slice lands.

## Canonical environment variables

All product-owned configuration uses the `AGENRAIL_` prefix (ADR-0005). Legacy `AGENCY_*` aliases are not implemented in Gate 1; if aliases are ever added they must be documented explicitly and must not be the primary names.

| Variable | Purpose | Gate | Guidance |
|---|---|---|---|
| `AGENRAIL_DATA_DIR` | Application data directory | Gate 1 | Defaults to `./agenrail_data`. Must be writable and protected from other local users. |
| `AGENRAIL_LISTEN_ADDR` | HTTP listen address | Gate 1 | Defaults to `127.0.0.1:8090`. Keep loopback unless intentionally serving a configured interface. |
| `AGENRAIL_LOG_LEVEL` | Application log level | Gate 1 | Defaults to `info`. Allowed values are validated at startup. Never enable secret/payload logging. |
| `AGENRAIL_MASTER_KEY` | External KEK for secret envelope encryption | Later (vault slice) | Recommended for production; supply 32 bytes using the format documented by the implementation. Not read by Gate 1. |
| `AGENRAIL_BACKUP_DIR` | Local backup destination | Later (backup slice) | Prefer a location separate from the live data directory. |
| `AGENRAIL_PUBLIC_URL` | Canonical external URL for intake links | Later (intake slice) | Configure behind a trusted TLS reverse proxy. |

The application must validate configuration at startup and document the effective configuration without printing secret values.

## First-boot key behavior

If `AGENRAIL_MASTER_KEY` is absent, the first-boot flow may generate a random 32-byte KEK and persist it in the data directory with restrictive permissions. It must use an atomic create operation, refuse unsafe permissions where practical, and show a one-time backup warning. The generated key is not an external KMS. This behavior is not part of Gate 1.

## Currency

The agency selects a default display/accounting currency during first boot. Client-level currency overrides should be explicit. Do not silently convert provider costs without an exchange-rate source and timestamp.

## Networking

- Use TLS in production, typically terminated by a trusted reverse proxy.
- Do not expose the ADK development server publicly.
- Apply request size, upload size, timeout, and concurrency limits.
- Configure trusted proxy headers explicitly; never trust arbitrary forwarded headers.
