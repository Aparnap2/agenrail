# Agenrail

> **The control plane for client AI agents.**

Agenrail is a self-hosted, open-source operations and security control plane for solo AI agencies. It is designed to keep every client's credentials, knowledge, agent identity, tool permissions, approvals, and execution history inside a clearly scoped workspace.

**One binary. One operator. Every client kept on its own rail.**

> **Project status: Gate 1 application bootstrap is complete and merged as `v0.1.0-gate1`. Gate 2 architecture-critical integration has a plan only and has not started; Gate 3 security-sensitive product implementation remains blocked by Gate 2.**
>
> This build contains the embedded PocketBase runtime, config parsing, health/version endpoints, one initial migration, and an embedded Svelte placeholder. It does **not** contain a secret vault, connectors, gateway, approvals, spend ledger, ADK runtime, or real agent execution. Do not store real client credentials or deploy this build as a production control plane yet.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="brand/agenrail-logo-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="brand/agenrail-logo.svg">
    <img src="brand/agenrail-logo.svg" alt="Agenrail logo" width="310" />
  </picture>
</p>

## Why Agenrail

Running agents for multiple clients creates operational risk. Credentials end up in environment files and chat threads; knowledge bases become difficult to separate; tool permissions are copied by hand; approvals happen informally; and failures are spread across agent logs and automation platforms.

Agenrail is intended to put that operational layer in one self-hosted application.

- **Client isolation:** separate client credentials, files, vectors, tokens, policies, and run history.
- **Secret vault:** envelope-encrypted provider credentials with scoped, short-lived injection.
- **Governed tools:** one execution gateway for native and external agents, with allowlists and argument validation.
- **Human approval:** durable approval requests for sensitive actions.
- **Knowledge boundaries:** client-filtered document retrieval and vector search.
- **Morning triage:** pending approvals, failed runs, missed heartbeats, expiring keys, and spend warnings in one place.
- **Portable deployment:** a Go executable with the production Svelte UI embedded; Docker is an additional distribution option.

## Who it is for

Solo AI agency owners and small implementation shops managing roughly 1–30 active client deployments. Typical agents may be built with Google ADK Go, n8n, LangGraph, CrewAI, or custom services.

Agenrail manages the boundary around agents. It is **not** a visual workflow builder and does not replace the agent framework that runs a client's workflow.

## Product boundaries

| Agenrail owns | External systems own |
|---|---|
| Client identity and isolation | Workflow authoring and orchestration |
| Scoped agent tokens | Model hosting and inference |
| Secret storage and injection | Third-party provider APIs |
| Tool policies and approvals | Client's source-of-truth business systems |
| Spend reservations and execution ledger | Provider billing statements |
| Operational triage and audit trail | Agent-specific reasoning and prompts |

Any action that must be governed must pass through the Agenrail Gateway. If an agent receives raw provider credentials or unrestricted direct access to a client API, it can bypass Agenrail's controls.

## Current implementation (Gate 1)

The Gate 1 bootstrap is a working Go application with a deliberately small surface:

- **Binary:** `agenrail serve` and `agenrail version`; `doctor` and `dev-agent` are not implemented yet.
- **Runtime:** PocketBase `v0.40.6` imported as a Go library, bootstrapped with the default pure-Go SQLite driver. Data is written under `AGENRAIL_DATA_DIR` (`data.db`, `auxiliary.db`).
- **Migration:** one versioned PocketBase app migration, `1767225600_create_agenrail_meta.go`, creates `agenrail_meta`. It is applied once per clean data directory and is not re-applied on restart; a rollback/reapply test is included.
- **HTTP surface:**
  - `GET /health` returns `{"status":"ok","service":"agenrail"}`.
  - `GET /api/agenrail/v1/version` returns product, Go, and PocketBase versions without secrets.
  - `/` and client-side paths serve the embedded Svelte placeholder; missing assets return 404.
- **Disabled surfaces:** PocketBase's superuser UI (`/_/`), installer flow, default `/api/*` REST routes, and default PocketBase CLI commands are **not** mounted on the product server path.
- **Headers and lifecycle:** baseline security headers on responses; graceful shutdown on `SIGINT`/`SIGTERM`; startup configuration validation that fails clearly without printing secrets.
- **Frontend:** minimal Svelte + TypeScript + Vite placeholder in `web/`. The production output in `web/dist/` is committed and embedded with `//go:embed`, so a clean checkout builds with Go alone and Node is not required at runtime.
- **CI:** `.github/workflows/ci.yml` runs frontend checks/build, Go formatting, vet, unit tests, race tests, the dependency guard, and CGO-free cross-builds pinned to Go `1.27.5`.

Everything else in the product vision below is planned for Gate 2/Gate 3 and is not claimed as shipped.

### Not implemented yet

- Gate 2: ncruces/sqlite-vec connection-pool matrix and final SQLite driver decision, ADK session recovery contract, POC 3 unified tool execution with durable approvals/idempotency/`uncertain` reconciliation, owner bootstrap shape, realtime and rollback proofs.
- Gate 3: secret vault/envelope encryption, client and tenant model, tokens/intake, connectors, gateway/policy engine, approval engine, spend ledger, ADK runtime adapter, RAG/vector store, production UI, backups/export/purge, release packaging.
- CLI commands `agenrail doctor` and local-only `agenrail dev-agent`.

See [TODO.md](TODO.md), [docs/implementation-plan.md](docs/implementation-plan.md), and the [Gate 2 execution plan](docs/gate2-execution-plan.md) for the gate criteria and isolated proof tasks that must pass before the next slices start.

## Quick start (Gate 1)

### Prerequisites

- **Go `1.27.5`** (baseline/CI/release; `go.mod` declares `go 1.27.3` and `toolchain go1.27.5`).
- No C compiler is required; the default SQLite driver is pure Go.
- **Node.js 22+ and pnpm 12.11.2** are needed only to re-check or rebuild the embedded frontend.

### Build and run

The committed `web/dist/` means a clean checkout needs no Node step:

```bash
git clone https://github.com/Aparnap2/agenrail.git
cd agenrail

go build -tags no_default_driver -o bin/agenrail ./cmd/agenrail
./bin/agenrail version

# Start on loopback with an explicit data directory.
AGENRAIL_DATA_DIR=./agenrail_data AGENRAIL_LISTEN_ADDR=127.0.0.1:8090 ./bin/agenrail serve
```

In another terminal:

```bash
curl http://127.0.0.1:8090/health
# {"status":"ok","service":"agenrail"}

curl http://127.0.0.1:8090/api/agenrail/v1/version
# {"name":"agenrail","version":"dev",...}

# Embedded placeholder UI:
# open http://127.0.0.1:8090/
```

Press `Ctrl+C` to trigger graceful shutdown. Data persists in `AGENRAIL_DATA_DIR` across restarts.

### Rebuilding the embedded UI

Only needed when changing `web/`:

```bash
cd web
pnpm install --frozen-lockfile
pnpm run check
pnpm run build    # writes web/dist, which is committed and embedded by Go
cd ..
```

If you change the frontend, commit the updated `web/dist/` files with the source; CI rebuilds the bundle and fails if committed assets differ.

## Configuration

All product-owned configuration uses the canonical `AGENRAIL_` prefix. Legacy `AGENCY_*` aliases are not read. Gate 1 validates the first three variables at startup; the rest are part of the documented contract for later slices.

| Variable | Status | Default | Purpose |
|---|---|---|---|
| `AGENRAIL_DATA_DIR` | **Active (Gate 1)** | `./agenrail_data` | PocketBase data directory (`data.db`, `auxiliary.db`) |
| `AGENRAIL_LISTEN_ADDR` | **Active (Gate 1)** | `127.0.0.1:8090` | HTTP listen address (`host:port`) |
| `AGENRAIL_LOG_LEVEL` | **Active (Gate 1)** | `info` | Structured log level: `debug`, `info`, `warn`, or `error` |
| `AGENRAIL_MASTER_KEY` | Planned (vault slice) | — | External KEK for secret envelope encryption |
| `AGENRAIL_BACKUP_DIR` | Planned (backup slice) | — | Local backup destination |
| `AGENRAIL_PUBLIC_URL` | Planned (intake slice) | — | Canonical external URL for intake links |

Invalid values (malformed listen address, unknown log level, NUL bytes in data dir) fail startup with exit code `2` and an error naming the variable. Secret values are never logged. See [docs/configuration.md](docs/configuration.md) for the full contract.

## HTTP surface (Gate 1)

| Route | Method | Behavior |
|---|---|---|
| `/health` | `GET` | Liveness JSON (`status`, `service`) |
| `/api/agenrail/v1/version` | `GET` | Build and dependency metadata; no secrets |
| `/` and non-file SPA paths | `GET` | Embedded Svelte placeholder |
| `/assets/*`, `/favicon.svg` | `GET` | Embedded static assets (404 if missing) |
| `/_/`, installer paths, `/api/collections`, `/api/settings`, etc. | — | 404; PocketBase admin/default API is not mounted |

## Target architecture

The diagram shows the intended product architecture after Gates 2 and 3. Gate 1 currently implements only the PocketBase host process, bootstrap lifecycle, health/version routes, and Svelte host.

```text
                    Agenrail owner UI
                 Svelte + TypeScript SPA
                           |
                     PocketBase app
             Auth / Collections / Hooks / SSE
                           |
       +-------------------+-------------------+
       |                   |                   |
  Client & intake      Security services    Operations
       |                   |                   |
   Blueprints          Secret vault          Runs / steps
   Documents           Policy engine         Spend ledger
   Agent tokens        Approval service      Heartbeats
       |                   |                   |
       +-------------------+-------------------+
                           |
                  Shared ToolExecutionService
                     /                 \
              ADK Go runtime       External agents
              (native path)        (versioned REST)
                     \                 /
                      Connector registry
                             |
                     Third-party services
```

### Main technologies and pins

- **Go `1.27.5`** baseline/CI/release (`go 1.27.3` directive, `toolchain go1.27.5`), CGO-free builds.
- **PocketBase `v0.40.6`** imported as a Go library; the default pure-Go SQLite driver is the production baseline.
- **Svelte 5 + TypeScript + Vite 8** for the owner UI (currently a placeholder), embedded with `//go:embed`.
- **Google ADK Go `v2.11.0`** planned for Gate 2 as the primary native runtime behind an `AgentRuntime` interface; not in the Gate 1 module graph.
- **sqlite-vec `v0.1.7-alpha.2` + ncruces/go-sqlite3 `v0.19.0`** restricted to the Gate 2 vector experiment/decision. Same-DB use requires the full connection-pool matrix in ADR-0002; the fallback is the default driver plus a separate `vectors.db` behind `VectorStore`.

ADK Web is a local development/debug interface only. It is not the production admin console.

Exact pins, ABI findings, and reproduction commands are recorded in [docs/architecture-decisions/0001-dependency-pins.md](docs/architecture-decisions/0001-dependency-pins.md) and [docs/phase0-evidence/README.md](docs/phase0-evidence/README.md).

## Core product surfaces (planned)

1. **Morning Triage** — the operator's action queue and compact client health table.
2. **Client Drawer** — Overview, Secrets, Knowledge, Runs, and Approvals.
3. **Command Palette** — global create/search/pause/rotate/open actions.

Client intake is a separate, narrowly scoped public page accessed through a revocable expiring link.

## Security principles

- Client identity is derived from a validated agent token, never from an agent-supplied `client_id`.
- Unknown tools, invalid policies, expired credentials, and unauthorized actions fail closed.
- Native ADK tools and external REST calls use the same `ToolExecutionService` and policy engine.
- Provider credentials are never placed in prompts, ADK session state, tool arguments, or event logs.
- Approval state is durable in Agenrail's database; an in-memory callback is not the source of truth.
- File downloads and vector queries are tenant-scoped on the server.
- Database-only encryption is not presented as protection against full host compromise.
- Offboarding and backup retention are described honestly; deleting live wrapped keys does not erase copies in historical backups.

See [Security model](docs/security-model.md) before deploying the application with real client credentials.

## Repository layout

```text
cmd/agenrail/       CLI entrypoint: serve, version (doctor/dev-agent later)
internal/
  app/              PocketBase bootstrap, HTTP server lifecycle, shutdown
  config/           AGENRAIL_* environment parsing and validation
  httpapi/          Minimal product routes, security headers, SPA host
  migrations/       PocketBase app migrations (agenrail_meta)
  version/          Build and dependency metadata
web/                Svelte + TypeScript + Vite placeholder (dist/ committed)
scripts/            Dependency guard for approved module pins
docs/               Architecture, ADRs, Phase 0 evidence, operations, security
.github/workflows/  CI pinned to Go 1.27.5 and Node 22
```

## Development and quality gates

Run the same gates locally as CI:

```bash
go mod verify
./scripts/check-dependencies.sh gate1
test -z "$(gofmt -l .)"
go vet ./...
go test ./...
go test -race ./...

# CGO-free cross-builds
for target in "linux amd64" "linux arm64" "darwin amd64" "darwin arm64" "windows amd64"; do
  set -- $target
  CGO_ENABLED=0 GOOS="$1" GOARCH="$2" go build -tags no_default_driver -o "/tmp/agenrail-$1-$2" ./cmd/agenrail
done

# Frontend placeholder
cd web
pnpm install --frozen-lockfile
pnpm run check
pnpm run build
git diff --exit-code -- dist
```

Current Gate 1 test coverage includes configuration defaults/validation, health/version responses, security headers, SPA fallback and missing assets, disabled PocketBase admin/installer/default API routes, clean data-dir bootstrap and migration, restart persistence, migration idempotency, rollback/reapply, and graceful shutdown.

## Documentation

- [Getting started](docs/getting-started.md)
- [Architecture](docs/architecture.md)
- [Architecture decisions (ADRs)](docs/architecture-decisions/README.md)
- [Architecture validation and Gate 2 matrix](docs/architecture-validation.md)
- [Implementation plan and gates](docs/implementation-plan.md)
- [Gate 2 execution plan](docs/gate2-execution-plan.md)
- [Phase 0 spike evidence](docs/phase0-evidence/README.md)
- [Security model](docs/security-model.md)
- [Configuration](docs/configuration.md)
- [Operations: backup, restore, and offboarding](docs/operations.md)
- [Agent integrations](docs/agent-integrations.md)
- [Roadmap](docs/roadmap.md)
- [Execution TODO](TODO.md)
- [Product requirements document](PRD.md)
- [Coding agent execution prompt](CODING_AGENT_PROMPT.md)
- [Product overview](docs/overview.md)
- [SEO and launch copy](seo/SEO_PACK.md)

## License

Agenrail is licensed under the Apache License 2.0. See [LICENSE](LICENSE). Third-party dependencies retain their respective licenses; review their notices before redistribution.

## Name and trademark note

“Agenrail” is a provisional project name selected for this specification. A preliminary exact-name web search did not establish trademark, company-name, repository-name, or domain availability. Complete legal, domain, package-registry, and social-handle checks before public launch.
