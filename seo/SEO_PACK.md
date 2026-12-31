# Agenrail SEO and launch pack

> The project name is provisional. Complete trademark, domain, repository, package-registry, and social-handle checks before public launch. Do not replace `YOUR_DOMAIN` placeholders until the canonical domain is owned and configured.

## Brand foundation

**Product:** Agenrail  
**Category:** Self-hosted AI agent control plane  
**Primary tagline:** The control plane for client AI agents.  
**Supporting line:** Isolate client secrets and knowledge. Govern tools. Approve risky actions. Triage every deployment.  
**Short pitch:** A single-binary, self-hosted control plane for solo AI agencies managing client-specific agent access, secrets, knowledge, approvals, and operations.  
**Audience:** Solo AI agency owners and small AI implementation agencies managing approximately 1–30 client deployments.

## Positioning statement

For solo AI agencies operating agents for multiple clients, Agenrail is a self-hosted agent operations and security control plane that keeps each client's credentials, knowledge, permissions, approvals, and execution history isolated. Unlike agent builders or generic workflow platforms, Agenrail governs the operational boundary around agents while allowing teams to keep using the runtimes and tools they already prefer.

## SEO metadata

**Homepage title (recommended):** Agenrail — Open-Source AI Agent Control Plane for Agencies

**Homepage meta description (recommended):** Self-hosted control plane for solo AI agencies. Isolate client secrets and knowledge, govern agent tools, require human approval, and monitor every run.

**H1:** The control plane for client AI agents.

**Canonical URL:** `https://YOUR_DOMAIN/`

**Open Graph title:** Agenrail — Control every client AI agent

**Open Graph description:** One self-hosted control plane for client-isolated secrets, knowledge, tool permissions, approvals, and agent operations.

**Open Graph image:** `/brand/social-card.png` (existing 1200×630 raster; `brand/social-card.svg` is the source).

**Twitter/X card:** `summary_large_image`

## Keyword map

### Primary keywords

- open-source AI agent control plane
- self-hosted AI agent management
- AI agent governance platform
- multi-tenant AI agent platform
- AI agent tool gateway

### Secondary keywords

- client-isolated AI agent secrets
- AI agent credential management
- human approval for AI agents
- agent tool access control
- AI agency operations platform
- self-hosted agent observability
- multi-client agent management
- client-scoped RAG

### Keyword use guidance

Use primary phrases naturally in the homepage title, H1, first paragraph, README opening, and product overview. Use secondary terms in feature pages and documentation where they accurately describe implemented behavior. Avoid repetitive keyword stuffing and avoid claiming certifications or compliance status that the project has not earned.

## Homepage copy

### Hero

**The control plane for client AI agents.**

Keep every client deployment on its own rail. Manage credentials, knowledge, tool permissions, human approvals, and agent health from one self-hosted workspace.

**Primary CTA:** View on GitHub  
**Secondary CTA:** Read the documentation

### Problem

Agents can execute work. Operating them safely across clients is a different problem. Credentials become scattered, tool permissions drift, approvals happen in chat, and failures are buried in execution logs. Agenrail gives the agency owner one place to control the boundary around every client agent.

### Feature blocks

1. **Client isolation** — Keep client credentials, documents, vectors, tokens, policies, and run history scoped to the right workspace.
2. **Credential vault** — Store provider secrets with envelope encryption and inject them only during approved connector execution.
3. **Tool governance** — Restrict tools, validate arguments, reserve budgets, and block unknown actions.
4. **Human approval** — Pause sensitive side effects for a durable owner decision.
5. **Operational triage** — See failed runs, pending approvals, missed heartbeats, expiring keys, and spend warnings together.
6. **Self-hosted by design** — Deploy the control plane on infrastructure you operate, with a compiled frontend and local persistence.

### Who it is for

Built for solo AI agency owners and small implementation teams operating multiple client deployments—not for teams looking for another visual workflow builder.

### FAQ copy

**Does Agenrail build agents?**  
No. Agenrail governs the resources and tools around agents. Use ADK, n8n, LangGraph, CrewAI, or your own runtime.

**Does it work with external agents?**  
The planned versioned REST gateway is designed for framework-neutral integrations. Native Google ADK Go support is the primary in-process runtime.

**Can an agent bypass approvals?**  
Any action that must be governed must go through the Agenrail Gateway. Agents that hold raw provider credentials or unrestricted direct API access can bypass those controls.

**Is it cloud hosted?**  
The product is designed for self-hosted deployment. A vendor-operated hosted service is outside the initial scope.

**Is it production ready?**  
Not until a tagged release, security testing, backup/restore verification, and operational documentation are published. The current repository is at the Gate 1 application-bootstrap baseline (`v0.1.0-gate1`); Gate 2 architecture proofs and Gate 3 product work are not implemented.

## GitHub listing

**Short description:** Open-source, self-hosted control plane for client AI agents: isolated secrets and knowledge, governed tools, approvals, and operations.

**Suggested repository name:** `agenrail`

**Suggested topics:** `ai-agents`, `agentic-ai`, `agent-control-plane`, `agent-governance`, `self-hosted`, `golang`, `pocketbase`, `google-adk`, `multi-tenant`, `secrets-management`, `human-in-the-loop`, `rag`, `observability`

## Recommended docs/page structure

- `/` — Product positioning and feature overview.
- `/docs/getting-started` — Install and first-run experience.
- `/docs/architecture` — Runtime, gateway, persistence, and extension model.
- `/docs/security` — Tenant isolation, secrets, connector policy, threat model.
- `/docs/integrations` — ADK Go and external REST agents.
- `/docs/connectors` — Connector authoring and policy configuration.
- `/docs/operations` — Backups, restore, rotation, offboarding, incidents.
- `/changelog` — Versioned release notes.

Only publish pages for behavior that exists in the corresponding release. Mark roadmap items clearly.

## Launch content ideas

1. Why AI agencies need a control plane, not another agent builder.
2. How to isolate client credentials across multi-agent deployments.
3. Human approval patterns for side-effecting agent tools.
4. Building a shared tool gateway for native and external agents.
5. Self-hosting a client-first agent operations stack.

## Social bio

**Short:** Open-source, self-hosted control plane for client AI agents. Secrets, tool governance, approvals, knowledge, and operations in one place.

**Long:** Agenrail helps solo AI agencies operate client agents safely. Keep secrets and knowledge isolated, govern tool execution, approve risky actions, and triage deployments from one self-hosted control plane.

## Structured data

Use `seo/structured-data.json` as a template. Replace placeholders and validate it before publishing. Do not add ratings, pricing, customer counts, or release claims unless they are real and verifiable.

## Search snippets and technical SEO

- Use one canonical URL per page.
- Add unique titles and descriptions to each documentation page.
- Generate a real sitemap from published routes at deploy time.
- Keep documentation crawlable as HTML; do not rely on client-only rendering for primary content.
- Add descriptive alt text to logos and diagrams.
- Use `llms.txt` as a supplementary documentation index, not as a replacement for sitemap or structured metadata.
- Add release links and versioned docs only after release artifacts exist.
