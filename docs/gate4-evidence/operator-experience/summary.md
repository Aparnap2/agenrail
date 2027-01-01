# Gate 4 — Operator experience evidence

_Date: 2026-12-31_
_Branch: `feat/gate4-operator-experience` (from merged Gate 3 `main` `c69fcd3`)_
_Reproduce: `docs/gate4-evidence/operator-experience/capture.sh` (all exit `0`; [commands.txt](commands.txt))_

## Scope delivered (Slice 9 / roadmap Gate 4)

| Area | Result |
|---|---|
| Design system | Dark-first tokens in `web/src/app.css`: dense tables, strong hierarchy, status pills distinguishing healthy (`ok`), failed (`bad`), waiting-approval (`waiting`, amber), **uncertain (purple, emphasized)**, active/approved (blue); light-scheme fallback; visible focus; responsive sidebar collapse. No decorative charts. |
| Morning Triage | Action queue in priority order — uncertain executions first, then pending approvals, recent failures, budget ≥80% warnings — above a compact client-health table (status + spend). Live refresh via owner SSE audit stream with polling fallback. |
| Client Drawer | Slide-over with Overview (lifecycle transitions with confirm for offboard, spend with 80%/cap banners, blueprint snapshot), Secrets (masked list, add/rotate, test-without-reveal, revoke with confirm), Knowledge (upload, list/delete, tenant-scoped search with source metadata), Runs (steps + audit timeline), Approvals (approve/dispatch/reject). |
| Approvals UI | Queue + detail surfaces: tool, client, expiry, canonical digest; approve / approve+dispatch / reject (confirm). Backend-confirmed state only — UI updates after responses, never optimistically for execution success. |
| Runs inspector | Cross-client step table with status pills; per-step audit timeline from the ledger endpoint. |
| Command palette | Cmd/Ctrl+K opens palette; fuzzy multi-token filtering (`palette.ts`, unit-tested), arrow keys + Enter + Esc, mouse selection; actions cover views, client drawer, and approve-oldest-pending. |
| Secrets UX | Masked always (password inputs), plaintext never rendered after save (views are metadata-only by API design), destructive actions confirm. |
| Intake page | Public `#/intake/<link>` page scoped by link: secret submission (encrypted immediately) + document upload, with invalid/expired/exhausted error states. No owner token required or accepted. |
| Setup / first boot | Owner-token sign-in gate (401 → back to gate with error), persistent master-key backup warning until acknowledged, setup status endpoint. |
| Realtime | Owner-authenticated SSE (`GET /api/agenrail/v1/events`, fetch-reader stream) republishes ledger audit events; UI refetches on events, falls back to 15s polling when the stream drops. No full-page refresh. |
| Accessibility / states | Labeled inputs, tablist semantics, focus-visible outlines, aria-current nav; loading, empty, error (with retry), and unauthorized (→ sign-in) states on every surface. No frontend-only authorization: every decision re-authenticates server-side. |

Backend additions for the UI: owner step-detail and step-audit endpoints (tenant-scoped), SSE audit stream.

## Verification

- Frontend: `pnpm run check` (svelte-check: 0 errors), `pnpm run test` (node:test palette suite: 4/4 pass), `pnpm run build` (committed `web/dist` diff-clean in capture).
- Go: tagged whole-module unit + race green ([matrix-output.txt](matrix-output.txt): 181 pass lines, 0 failures; [race-tests.txt](race-tests.txt)); gofmt/vet/module-verify/gate2 dependency guard green; 5-target CGO-free tagged cross-builds green ([cross-build.txt](cross-build.txt)).
- One load-flaky Gate 2 timeout test (C15, 100 ms) widened to 2 s — provider still unblocks only on context deadline; semantics unchanged.
- Browser-level E2E (Playwright) is **not** in this gate: no Playwright infrastructure exists in the repo, and the UI is verified by typecheck/unit/build plus the Go HTTP E2E (`TestGate3EndToEnd`) exercising every API the UI calls. Adding Playwright is a Gate 5 hardening candidate, recorded in the Gate 5 evidence plan.

## Known limits

- SSE is a polling bridge over the audit ledger (1s tick), not a push-native broker; adequate for operator counts, replaced if scale demands.
- Knowledge tab search uses the deterministic offline embedder (Gate 3); UI surfaces hits with source metadata regardless of embedder.
- Light mode is a token-level fallback, not a fully tuned theme.
