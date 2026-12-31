# Agent integrations

> **Current status:** Planned target contract; not implemented in Gate 1. Gate 2 proves ADK session recovery and the POC 3 unified execution/approval path with a prototype only; production gateway/REST endpoints remain blocked until Gate 2 passes and Gate 3 begins. See [gate2-execution-plan.md](gate2-execution-plan.md).

Agenrail has two first-class integration paths: native Google ADK Go agents and external agents using the versioned REST gateway. Both paths share one authorization and execution service.

## Native Google ADK Go runtime

ADK Go v2 is the primary native runtime. The Agenrail adapter should:

- Create a run using server-derived client identity.
- Register Agenrail-backed ADK function tools.
- Call `ToolExecutionService` in-process from every governed tool.
- Translate sanitized ADK lifecycle/tool events into Agenrail run and step records.
- Persist ADK sessions using a production-capable session service.
- Keep provider secrets out of prompts, session state, event history, and arguments.

ADK Web is a local development tool. It is not the production operator dashboard. The development command binds to localhost by default.

## External agents

External agents authenticate using a scoped Agenrail token and call the REST gateway. The API should remain framework-neutral so n8n, LangGraph, CrewAI, Python, JavaScript, and custom Go services can participate without Agenrail implementing their internal runtime APIs.

## Target REST contract

The initial contract is expected to look like:

```http
POST /api/agent/v1/tool-executions
Authorization: Bearer <scoped-agent-token>
Content-Type: application/json
```

```json
{
  "run_id": "run_123",
  "idempotency_key": "operation_456",
  "tool": "whatsapp.send_message",
  "arguments": {
    "recipient": "+910000000000",
    "message": "Your appointment is confirmed."
  }
}
```

The `client_id` is intentionally absent. Tenant identity is resolved from the bearer token.

An automatically executed request returns the execution result. A request requiring approval returns a pending execution identifier and a status the caller can poll. Approval is a durable Agenrail operation, not an assumption that an arbitrary external agent can be suspended in memory.

## Connector contract

Each connector should declare:

- Stable tool name and version.
- JSON Schema for arguments.
- Required secret slots.
- Allowed provider origins and endpoint/method combinations.
- Risk classification and default policy.
- Timeout, retry, and idempotency behavior.
- Response sanitization rules.
- Cost estimate and usage reconciliation strategy, when available.

## Important integration rule

Agents must not receive raw client provider credentials when those resources are expected to be governed. All such actions must pass through the Agenrail Gateway.
