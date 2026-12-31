# Agenrail

> **The control plane for client AI agents.**

Agenrail is a self-hosted, open-source operations and security control plane for solo AI agencies. It is designed to keep every client's credentials, knowledge, agent identity, tool permissions, approvals, and execution history inside a clearly scoped workspace.

**One binary. One operator. Every client kept on its own rail.**

> **Project status:** Pre-release specification and implementation scaffold. Do not treat the capabilities in this README as shipped until they are implemented, tested, and included in a tagged release.

<p align="center">
  <img src="brand/agenrail-logo.svg" alt="Agenrail logo" width="310" />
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

## Architecture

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

### Main technologies

- **Go:** application runtime and domain services.
- **PocketBase:** imported as a Go library for application lifecycle, auth, collections, migrations, routes, realtime, and scheduling.
- **Google ADK Go v2:** primary native in-process agent runtime. Runtime-specific code stays behind an `AgentRuntime` interface.
- **Svelte + TypeScript + Vite:** owner-facing production UI, compiled and embedded with `//go:embed`.
- **SQLite:** local persistence; PocketBase's default pure-Go driver is the reliability baseline.
- **sqlite-vec:** optional vector adapter, isolated behind `VectorStore` and enabled only after compatibility tests.

ADK Web is a local development/debug interface only. It is not the production admin console.

## Core product surfaces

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

## Documentation

- [Product overview](docs/overview.md)
- [Getting started and current project status](docs/getting-started.md)
- [Architecture](docs/architecture.md)
- [Security model](docs/security-model.md)
- [Agent integrations](docs/agent-integrations.md)
- [Configuration](docs/configuration.md)
- [Operations: backup, restore, and offboarding](docs/operations.md)
- [Roadmap](docs/roadmap.md)
- [SEO and launch copy](seo/SEO_PACK.md)
- [Product requirements document](PRD.md)
- [Coding agent execution prompt](CODING_AGENT_PROMPT.md)

## Development status and build instructions

The initial release is not yet available. The implementation agent must first complete the compatibility spikes in `CODING_AGENT_PROMPT.md`, then record the exact tested versions and commands in `docs/DECISIONS.md` and this README.

The intended command shape is:

```bash
# Intended CLI contract; enable once the implementation lands.
agenrail serve
agenrail version
agenrail dev-agent  # local ADK Web/debug mode only
```

The exact Go toolchain version must come from the pinned ADK Go module and successful CI builds. Node.js is required only to build the frontend; it is not a runtime dependency after the SPA is embedded.

## License

Agenrail is intended to be released under the Apache License 2.0. See [LICENSE](LICENSE). Third-party dependencies retain their respective licenses; review their notices before redistribution.

## Name and trademark note

“Agenrail” is a provisional project name selected for this specification. A preliminary exact-name web search did not establish trademark, company-name, repository-name, or domain availability. Complete legal, domain, package-registry, and social-handle checks before public launch.
