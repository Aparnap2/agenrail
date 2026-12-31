# Instructions for coding agents

1. Read `PRD.md`, `CODING_AGENT_PROMPT.md`, and `docs/DECISIONS.md` before changing architecture.
2. Treat the PRD as the product source of truth and the coding prompt as the implementation contract.
3. Inspect repository state and preserve user changes. Do not claim commands or tests passed unless they were executed.
4. Implement in small, tested slices. Run Phase 0 compatibility spikes before locking ADK, PocketBase, SQLite, or sqlite-vec integration details.
5. Keep all native ADK tools and external agent requests on the same `ToolExecutionService`.
6. Derive tenant identity from trusted server-side authentication. Never authorize from an agent-supplied `client_id`.
7. Fail closed for unknown tools, invalid policy, expired credentials, and unmetered sensitive operations.
8. Never log or persist plaintext credentials, bearer tokens, authorization headers, or raw sensitive tool payloads.
9. Keep ADK Web localhost-only and development-only. Production UI is the embedded Agenrail Svelte application.
10. Add tests for every security-sensitive behavior and update docs when interfaces, configuration, or operational behavior change.
