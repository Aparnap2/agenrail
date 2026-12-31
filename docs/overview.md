# Product overview

## What Agenrail is

Agenrail is a client-first operations and security control plane for solo AI agencies. It governs the resources and actions around agents rather than replacing the frameworks used to build or orchestrate those agents.

## The operator's problem

A solo agency often has to manage client credentials, documents, agent access, tool permissions, approvals, execution failures, and usage costs across disconnected services. The risk increases as the number of client deployments grows.

Agenrail brings those concerns into one self-hosted workspace.

## Product pillars

1. **Client workspace:** client lifecycle, service blueprint, configuration snapshot, intake, and operational context.
2. **Secret vault:** per-client encrypted credentials and short-lived runtime injection.
3. **Tool governance:** connector registry, allowlists, argument schemas, risk policies, and one shared execution gateway.
4. **Human approval:** durable approve/reject decisions for sensitive side effects.
5. **Client knowledge:** document ingestion and tenant-scoped retrieval.
6. **Operations:** run history, tool-step traces, budgets, heartbeats, alerts, and offboarding.

## Intended user

A technically capable solo agency owner or small AI implementation agency with approximately 1–30 active client deployments.

## What Agenrail does not do in v1

- Build visual workflows or agent graphs.
- Replace n8n, LangGraph, CrewAI, ADK, or custom agent runtimes.
- Provide a full CRM or project-management suite.
- Invoice clients or calculate GST.
- Provide enterprise multi-seat RBAC.
- Execute arbitrary shell commands or unrestricted HTTP requests.

## Important security boundary

Agenrail can only govern actions routed through its gateway. Agents must not hold raw client credentials or have an alternate unrestricted path to the same client APIs if those actions need policy enforcement.
