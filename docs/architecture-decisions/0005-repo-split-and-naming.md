# ADR-0005 — Repository split, module path, and config naming

**Status:** Accepted and executed (2026-12-31)
**Phase 0 review:** approved.

## Context

The PocketBase fork and the Agenrail product were previously mixed: `/home/aparna/Desktop/Agenrail` was the PocketBase source tree and GitHub `Aparnap2/Agenrail` was a fork of `pocketbase/pocketbase`. The launch kit used generic `AGENCY_*` names. Agenrail product code must not live in the PocketBase fork.

## Decision

### Repository split (executed 2026-12-31)

- Renamed the GitHub PocketBase fork to **`Aparnap2/pocketbase`**.
- Local PocketBase fork remains at `/home/aparna/Desktop/Agenrail`:
  - `origin = https://github.com/Aparnap2/pocketbase.git`
  - `upstream = https://github.com/pocketbase/pocketbase.git`
- Created the separate, non-fork product repository **`Aparnap2/agenrail`**.
- Product workspace is `/home/aparna/Desktop/agenrail`, initialized from the branded launch kit and Phase 0 docs.
- PocketBase fork must not contain product code or launch-kit files.

### Names and identifiers

- Go module: `github.com/Aparnap2/agenrail`
- CLI binary: `agenrail`
- Commands: `agenrail serve`, `agenrail version`, `agenrail doctor`, `agenrail dev-agent` (the latter two are added in later slices; Gate 1 implements `serve` and `version`).
- Canonical environment variables:

```text
AGENRAIL_DATA_DIR
AGENRAIL_LISTEN_ADDR
AGENRAIL_MASTER_KEY
AGENRAIL_BACKUP_DIR
AGENRAIL_PUBLIC_URL
AGENRAIL_LOG_LEVEL
```

- Use `AGENRAIL_*` in docs, examples, CLI, Docker, and deployment files.
- Legacy `AGENCY_*` aliases are accepted only if explicitly documented; none are implemented in Gate 1.
- Product-owned prose and schema identifiers use **Agenrail**, not the generic "Agency" project name. Generic domain phrases such as "solo AI agency" remain valid.

## Consequences

- Documentation and examples must use `AGENRAIL_*` consistently.
- Product repository contains only Agenrail files; PocketBase core changes are never made there.
- The configuration contract is reconciled before additional variables are implemented.

## Evidence

- `../../TODO.md` §0
- `../configuration.md`
- `../architecture-validation.md` §1
