# Contributing to Agenrail

Agenrail is a security-sensitive, client-isolation product. Contributions must preserve the product boundary and security invariants in `PRD.md` and `docs/security-model.md`.

## Before opening a change

1. Read `PRD.md` and `CODING_AGENT_PROMPT.md`.
2. Read the relevant architecture and security documentation.
3. Check the current issue/roadmap so work does not conflict with an active design decision.
4. Keep changes narrowly scoped and include tests.

## Engineering rules

- Keep domain logic out of PocketBase route handlers.
- Use the shared `ToolExecutionService` for both ADK tools and external REST requests.
- Derive tenant identity from trusted server-side context.
- Fail closed for unknown or invalid tools and policies.
- Never log credentials, bearer tokens, authorization headers, or unredacted sensitive payloads.
- Do not add arbitrary HTTP proxying, shell execution, or unrestricted code execution.
- Add migrations for persisted schema changes and test upgrade/restore behavior.
- Pin dependencies; do not run blanket dependency upgrades.
- Document compatibility decisions and operational limitations.

## Tests expected

Run the relevant Go tests and frontend checks. Security-sensitive changes should add or update tests for tenant isolation, secret handling, approval integrity, replay/idempotency, connector allowlists, and audit sanitization.

## Pull requests

A pull request should include:

- Problem and intended behavior.
- Design/implementation summary.
- Security and tenant-isolation impact.
- Migration or configuration impact.
- Commands run and actual results.
- Known limitations and follow-up work.

Do not state that a test, benchmark, or security check passed unless it was run and the result is available.
