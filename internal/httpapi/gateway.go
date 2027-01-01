package httpapi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Aparnap2/agenrail/internal/agent"
	"github.com/Aparnap2/agenrail/internal/clients"
	"github.com/Aparnap2/agenrail/internal/execution"
	"github.com/Aparnap2/agenrail/internal/gateway"
	"github.com/Aparnap2/agenrail/internal/knowledge"
	"github.com/Aparnap2/agenrail/internal/sessions"
	"github.com/Aparnap2/agenrail/internal/vault"
	"github.com/Aparnap2/agenrail/internal/version"
	"google.golang.org/adk/v2/model"
)

// GatewayDeps wires the Gate 3 HTTP surface.
type GatewayDeps struct {
	OwnerToken    string
	Gateway       *gateway.Service
	Clients       *clients.Store
	Vault         *vault.Store
	Knowledge     *knowledge.Service
	Sessions      *sessions.Store
	AgentRuntime  *agent.Runtime
	ModelProvider func(ctx context.Context) (model.LLM, error)
	MasterKeyInfo string // "env" | "file" | "generated" for setup status
	ExportClient  func(ctx context.Context, clientID string) ([]byte, error)
	PurgeClient   func(ctx context.Context, clientID string) error
}

// BindGateway registers owner + agent + intake routes on a std mux.
// The returned handler is mounted by internal/app in front of the
// PocketBase Gate 1 handler; it is never mounted on PocketBase itself.
func BindGateway(deps GatewayDeps) http.Handler {
	h := &gatewayHandler{deps: deps}
	mux := http.NewServeMux()
	// Owner API
	mux.HandleFunc("GET /api/agenrail/v1/version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, version.Get())
	})
	mux.HandleFunc("GET /api/agenrail/v1/setup/status", h.setupStatus)
	mux.HandleFunc("POST /api/agenrail/v1/clients", h.createClient)
	mux.HandleFunc("GET /api/agenrail/v1/clients", h.listClients)
	mux.HandleFunc("GET /api/agenrail/v1/clients/{id}", h.getClient)
	mux.HandleFunc("POST /api/agenrail/v1/clients/{id}/transition", h.transitionClient)
	mux.HandleFunc("POST /api/agenrail/v1/clients/{id}/tokens", h.issueToken)
	mux.HandleFunc("GET /api/agenrail/v1/clients/{id}/tokens", h.listTokens)
	mux.HandleFunc("POST /api/agenrail/v1/clients/{id}/tokens/{tokenId}/revoke", h.revokeToken)
	mux.HandleFunc("POST /api/agenrail/v1/clients/{id}/intake-links", h.createIntakeLink)
	mux.HandleFunc("GET /api/agenrail/v1/clients/{id}/intake-links", h.listIntakeLinks)
	mux.HandleFunc("POST /api/agenrail/v1/clients/{id}/intake-links/{linkId}/revoke", h.revokeIntake)
	mux.HandleFunc("PUT /api/agenrail/v1/clients/{id}/secrets", h.putSecret)
	mux.HandleFunc("GET /api/agenrail/v1/clients/{id}/secrets", h.listSecrets)
	mux.HandleFunc("POST /api/agenrail/v1/clients/{id}/secrets/test", h.testSecret)
	mux.HandleFunc("DELETE /api/agenrail/v1/clients/{id}/secrets", h.revokeSecret)
	mux.HandleFunc("GET /api/agenrail/v1/approvals", h.listApprovals)
	mux.HandleFunc("POST /api/agenrail/v1/approvals/{id}/approve", h.approve)
	mux.HandleFunc("POST /api/agenrail/v1/approvals/{id}/reject", h.reject)
	mux.HandleFunc("POST /api/agenrail/v1/approvals/{id}/dispatch", h.dispatchApproval)
	mux.HandleFunc("GET /api/agenrail/v1/runs", h.listRuns)
	mux.HandleFunc("GET /api/agenrail/v1/steps/{id}", h.getStep)
	mux.HandleFunc("GET /api/agenrail/v1/steps/{id}/audit", h.stepAudit)
	mux.HandleFunc("GET /api/agenrail/v1/clients/{id}/spend", h.spendSummary)
	mux.HandleFunc("GET /api/agenrail/v1/clients/{id}/export", h.exportClient)
	mux.HandleFunc("DELETE /api/agenrail/v1/clients/{id}", h.purgeClient)
	mux.HandleFunc("POST /api/agenrail/v1/clients/{id}/documents", h.uploadDocument)
	mux.HandleFunc("GET /api/agenrail/v1/clients/{id}/documents", h.listDocuments)
	mux.HandleFunc("DELETE /api/agenrail/v1/clients/{id}/documents/{fileId}", h.deleteDocument)
	mux.HandleFunc("POST /api/agenrail/v1/clients/{id}/knowledge/search", h.knowledgeSearch)
	mux.HandleFunc("GET /api/agenrail/v1/events", h.sseEvents)
	// Agent API (agent-token authenticated)
	mux.HandleFunc("POST /api/agent/v1/tool-executions", h.agentExecute)
	mux.HandleFunc("GET /api/agent/v1/tool-executions/{id}", h.agentGetExecution)
	mux.HandleFunc("POST /api/agent/v1/runs", h.agentRun)
	mux.HandleFunc("POST /api/agent/v1/heartbeats", h.agentHeartbeat)
	mux.HandleFunc("POST /api/agent/v1/runs/{id}/complete", h.agentCompleteRun)
	// Intake (link-scoped public)
	mux.HandleFunc("POST /api/intake/{link}/files", h.intakeFile)
	mux.HandleFunc("POST /api/intake/{link}/secret", h.intakeSecret)
	return mux
}

type gatewayHandler struct {
	deps GatewayDeps
}

func bearer(r *http.Request) string {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(header) > 7 && strings.EqualFold(header[:7], "Bearer ") {
		return strings.TrimSpace(header[7:])
	}
	if v := strings.TrimSpace(r.Header.Get("X-Agenrail-Owner-Token")); v != "" {
		return v
	}
	return header
}

func (h *gatewayHandler) requireOwner(w http.ResponseWriter, r *http.Request) bool {
	token := bearer(r)
	wantHash := sha256.Sum256([]byte(h.deps.OwnerToken))
	gotHash := sha256.Sum256([]byte(token))
	if h.deps.OwnerToken == "" || subtle.ConstantTimeCompare(wantHash[:], gotHash[:]) != 1 {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return false
	}
	return true
}

func writeErr(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": code})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func decodeBody(r *http.Request, target any) error {
	body, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, 64<<10))
	if err != nil {
		return err
	}
	if len(body) == 0 {
		return nil
	}
	return json.Unmarshal(body, target)
}

func (h *gatewayHandler) setupStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ready":            true,
		"master_key_from":  h.deps.MasterKeyInfo,
		"master_key_file":  ".master.key",
		"owner_token_file": ".owner-token",
	})
}

// --- owner: clients -------------------------------------------------------

func (h *gatewayHandler) createClient(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	var req struct {
		Slug           string `json:"slug"`
		Name           string `json:"name"`
		Blueprint      string `json:"blueprint"`
		SpendCapMicros int64  `json:"spend_cap_micros"`
		Currency       string `json:"currency"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json")
		return
	}
	client, err := h.deps.Clients.CreateClient(r.Context(), req.Slug, req.Name, req.Blueprint, req.SpendCapMicros, req.Currency)
	if err != nil {
		if errors.Is(err, clients.ErrSlugTaken) {
			writeErr(w, http.StatusConflict, "slug_taken")
			return
		}
		if errors.Is(err, clients.ErrUnknownBlueprint) {
			writeErr(w, http.StatusBadRequest, "unknown_blueprint")
			return
		}
		writeErr(w, http.StatusBadRequest, "invalid_request")
		return
	}
	writeJSON(w, http.StatusCreated, client)
}

func (h *gatewayHandler) listClients(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	list, err := h.deps.Clients.ListClients(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "list_failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"clients": list})
}

func (h *gatewayHandler) getClient(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	client, err := h.deps.Clients.GetClient(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "client_not_found")
		return
	}
	writeJSON(w, http.StatusOK, client)
}

func (h *gatewayHandler) transitionClient(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	var req struct {
		To string `json:"to"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json")
		return
	}
	client, err := h.deps.Clients.Transition(r.Context(), r.PathValue("id"), req.To)
	if err != nil {
		if errors.Is(err, clients.ErrInvalidTransition) {
			writeErr(w, http.StatusConflict, "invalid_transition")
			return
		}
		writeErr(w, http.StatusNotFound, "client_not_found")
		return
	}
	writeJSON(w, http.StatusOK, client)
}

func (h *gatewayHandler) issueToken(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	var req struct {
		Label      string   `json:"label"`
		Scopes     []string `json:"scopes"`
		TTLSeconds int64    `json:"ttl_seconds"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json")
		return
	}
	ttl := time.Duration(req.TTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	plain, view, err := h.deps.Clients.IssueToken(r.Context(), r.PathValue("id"), req.Label, req.Scopes, ttl)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "issue_failed")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"token": plain, "view": view})
}

func (h *gatewayHandler) listTokens(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	list, err := h.deps.Clients.ListTokens(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "list_failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": list})
}

func (h *gatewayHandler) revokeToken(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	if err := h.deps.Clients.RevokeToken(r.Context(), r.PathValue("tokenId")); err != nil {
		writeErr(w, http.StatusNotFound, "token_not_found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true})
}

func (h *gatewayHandler) createIntakeLink(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	var req struct {
		Scopes     []string `json:"scopes"`
		TTLSeconds int64    `json:"ttl_seconds"`
		MaxUses    int      `json:"max_uses"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json")
		return
	}
	ttl := time.Duration(req.TTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	plain, view, err := h.deps.Clients.CreateIntakeLink(r.Context(), r.PathValue("id"), req.Scopes, ttl, req.MaxUses)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "create_failed")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"link": plain, "view": view})
}

func (h *gatewayHandler) listIntakeLinks(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	list, err := h.deps.Clients.ListIntakeLinks(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "list_failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"intake_links": list})
}

func (h *gatewayHandler) revokeIntake(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	if err := h.deps.Clients.RevokeIntake(r.Context(), r.PathValue("linkId")); err != nil {
		writeErr(w, http.StatusNotFound, "link_not_found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true})
}

// --- owner: secrets -------------------------------------------------------

func (h *gatewayHandler) putSecret(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	var req struct {
		Slot      string `json:"slot"`
		Purpose   string `json:"purpose"`
		Value     string `json:"value"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := decodeBody(r, &req); err != nil || req.Value == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request")
		return
	}
	var expiresAt *time.Time
	if req.ExpiresAt != "" {
		parsed, err := time.Parse(time.RFC3339, req.ExpiresAt)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "invalid_expiry")
			return
		}
		expiresAt = &parsed
	}
	ref := vault.Ref{ClientID: r.PathValue("id"), Slot: req.Slot, Purpose: req.Purpose}
	view, err := h.deps.Vault.Put(r.Context(), ref, []byte(req.Value), expiresAt)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "store_failed")
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (h *gatewayHandler) listSecrets(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	list, err := h.deps.Vault.List(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "list_failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"secrets": list})
}

func (h *gatewayHandler) testSecret(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	var req struct {
		Slot    string `json:"slot"`
		Purpose string `json:"purpose"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json")
		return
	}
	ok := h.deps.Vault.TestSecret(r.Context(), vault.Ref{ClientID: r.PathValue("id"), Slot: req.Slot, Purpose: req.Purpose})
	writeJSON(w, http.StatusOK, map[string]any{"ok": ok})
}

func (h *gatewayHandler) revokeSecret(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	slot := r.URL.Query().Get("slot")
	purpose := r.URL.Query().Get("purpose")
	if slot == "" || purpose == "" {
		writeErr(w, http.StatusBadRequest, "slot_and_purpose_required")
		return
	}
	if err := h.deps.Vault.Revoke(r.Context(), vault.Ref{ClientID: r.PathValue("id"), Slot: slot, Purpose: purpose}, 0); err != nil {
		writeErr(w, http.StatusNotFound, "secret_not_found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true})
}

// --- owner: approvals / runs / spend -------------------------------------

func (h *gatewayHandler) listApprovals(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	clientID := r.URL.Query().Get("client_id")
	status := r.URL.Query().Get("status")
	if clientID == "" {
		list, err := h.deps.Clients.ListClients(r.Context())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "list_failed")
			return
		}
		var all []execution.ApprovalView
		for _, client := range list {
			views, err := h.deps.Gateway.Exec.ListApprovals(r.Context(), client.ID, status, 50)
			if err == nil {
				all = append(all, views...)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"approvals": all})
		return
	}
	views, err := h.deps.Gateway.Exec.ListApprovals(r.Context(), clientID, status, 50)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "list_failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"approvals": views})
}

func (h *gatewayHandler) approve(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	h.decideApproval(w, r, true)
}

func (h *gatewayHandler) reject(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	h.decideApproval(w, r, false)
}

func (h *gatewayHandler) decideApproval(w http.ResponseWriter, r *http.Request, approve bool) {
	approvalID := r.PathValue("id")
	view, err := h.deps.Gateway.Exec.GetApproval(r.Context(), approvalID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "approval_not_found")
		return
	}
	actor := execution.ActorContext{TenantID: view.TenantID, UserID: "owner"}
	var outcome execution.Outcome
	if approve {
		outcome, err = h.deps.Gateway.Approve(r.Context(), actor, approvalID)
	} else {
		outcome, err = h.deps.Gateway.Reject(r.Context(), actor, approvalID)
	}
	if err != nil {
		if errors.Is(err, execution.ErrApprovalExpired) {
			writeJSON(w, http.StatusOK, outcome)
			return
		}
		writeErr(w, http.StatusConflict, "decision_failed")
		return
	}
	writeJSON(w, http.StatusOK, outcome)
}

func (h *gatewayHandler) dispatchApproval(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	view, err := h.deps.Gateway.Exec.GetApproval(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "approval_not_found")
		return
	}
	actor := execution.ActorContext{TenantID: view.TenantID, UserID: "owner"}
	outcome, err := h.deps.Gateway.Dispatch(r.Context(), actor, view.StepID)
	if err != nil {
		if errors.Is(err, execution.ErrNotDispatchable) {
			writeErr(w, http.StatusConflict, "not_dispatchable")
			return
		}
		writeErr(w, http.StatusBadRequest, "dispatch_failed")
		return
	}
	writeJSON(w, http.StatusOK, outcome)
}

func (h *gatewayHandler) listRuns(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	clientID := r.URL.Query().Get("client_id")
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		if parsed, err := strconv.Atoi(v); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	if clientID != "" {
		steps, err := h.deps.Gateway.Exec.ListSteps(r.Context(), clientID, r.URL.Query().Get("status"), limit)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "list_failed")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"steps": steps})
		return
	}
	list, err := h.deps.Clients.ListClients(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "list_failed")
		return
	}
	var all []execution.Step
	for _, client := range list {
		steps, err := h.deps.Gateway.Exec.ListSteps(r.Context(), client.ID, "", limit)
		if err == nil {
			all = append(all, steps...)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"steps": all})
}

func (h *gatewayHandler) getStep(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	clientID := r.URL.Query().Get("client_id")
	if clientID == "" {
		writeErr(w, http.StatusBadRequest, "client_id_required")
		return
	}
	step, err := h.deps.Gateway.GetStep(r.Context(), clientID, r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "step_not_found")
		return
	}
	writeJSON(w, http.StatusOK, step)
}

func (h *gatewayHandler) stepAudit(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	clientID := r.URL.Query().Get("client_id")
	if clientID == "" {
		writeErr(w, http.StatusBadRequest, "client_id_required")
		return
	}
	events, err := h.deps.Gateway.Exec.AuditEvents(r.Context(), clientID, r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "step_not_found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"audit": events})
}

func (h *gatewayHandler) exportClient(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	if h.deps.ExportClient == nil {
		writeErr(w, http.StatusInternalServerError, "export_unavailable")
		return
	}
	data, err := h.deps.ExportClient(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "client_not_found")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", "attachment; filename=agenrail-client-export.json")
	writeJSON(w, http.StatusOK, json.RawMessage(data))
}

func (h *gatewayHandler) purgeClient(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	if r.URL.Query().Get("confirm") != "purge" {
		writeErr(w, http.StatusBadRequest, "confirm_purge_required")
		return
	}
	if h.deps.PurgeClient == nil {
		writeErr(w, http.StatusInternalServerError, "purge_unavailable")
		return
	}
	if err := h.deps.PurgeClient(r.Context(), r.PathValue("id")); err != nil {
		writeErr(w, http.StatusBadRequest, "purge_failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"purged": true})
}

func (h *gatewayHandler) spendSummary(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	summary, err := h.deps.Gateway.Ledger.Summary(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "summary_failed")
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

// --- owner: documents / knowledge ----------------------------------------

func (h *gatewayHandler) uploadDocument(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	clientID := r.PathValue("id")
	if err := r.ParseMultipartForm(11 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_multipart")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "file_required")
		return
	}
	defer func() { _ = file.Close() }()
	content, err := io.ReadAll(io.LimitReader(file, clients.MaxFileBytes+1))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "read_failed")
		return
	}
	stored, err := h.deps.Clients.WriteFile(r.Context(), clientID, header.Filename, "document", content)
	if err != nil {
		status := http.StatusBadRequest
		code := "store_failed"
		if errors.Is(err, clients.ErrFileTooLarge) {
			status, code = http.StatusRequestEntityTooLarge, "file_too_large"
		} else if errors.Is(err, clients.ErrUnsupportedFile) {
			code = "unsupported_file"
		}
		writeErr(w, status, code)
		return
	}
	result, err := h.deps.Knowledge.Ingest(r.Context(), clientID, stored.ID)
	if err != nil {
		writeJSON(w, http.StatusCreated, map[string]any{"file": stored, "indexing": "failed", "error": "ingest_failed"})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"file": stored, "indexing": result.Status, "chunks": result.Chunks})
}

func (h *gatewayHandler) listDocuments(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	list, err := h.deps.Clients.ListFiles(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "list_failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"documents": list})
}

func (h *gatewayHandler) deleteDocument(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	clientID := r.PathValue("id")
	fileID := r.PathValue("fileId")
	_ = h.deps.Knowledge.DeleteDocument(r.Context(), clientID, fileID)
	if err := h.deps.Clients.DeleteFile(r.Context(), clientID, fileID); err != nil {
		writeErr(w, http.StatusNotFound, "document_not_found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (h *gatewayHandler) knowledgeSearch(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	var req struct {
		Query string `json:"query"`
		K     int    `json:"k"`
	}
	if err := decodeBody(r, &req); err != nil || req.Query == "" {
		writeErr(w, http.StatusBadRequest, "query_required")
		return
	}
	hits, err := h.deps.Knowledge.Search(r.Context(), r.PathValue("id"), req.Query, req.K)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "search_failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"hits": hits})
}

// sseEvents streams recent audit events to the authenticated owner by
// polling the execution ledger (fixture-grade realtime for Gate 4 UI;
// PocketBase-native realtime remains deferred).
func (h *gatewayHandler) sseEvents(w http.ResponseWriter, r *http.Request) {
	if !h.requireOwner(w, r) {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming_unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	seen := map[int64]bool{}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			list, err := h.deps.Clients.ListClients(ctx)
			if err != nil {
				continue
			}
			for _, client := range list {
				steps, err := h.deps.Gateway.Exec.ListSteps(ctx, client.ID, "", 20)
				if err != nil {
					continue
				}
				for _, step := range steps {
					events, err := h.deps.Gateway.Exec.AuditEvents(ctx, client.ID, step.ID)
					if err != nil {
						continue
					}
					for _, ev := range events {
						if seen[ev.ID] {
							continue
						}
						seen[ev.ID] = true
						payload, _ := json.Marshal(map[string]any{
							"id": ev.ID, "tenant_id": ev.TenantID, "run_id": ev.RunID,
							"step_id": ev.StepID, "event_type": ev.EventType, "detail": ev.Detail,
						})
						_, _ = fmt.Fprintf(w, "event: audit\ndata: %s\n\n", payload)
					}
				}
			}
			flusher.Flush()
		}
	}
}

// --- agent API --------------------------------------------------------------

func (h *gatewayHandler) agentExecute(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ToolName       string         `json:"tool"`
		Args           map[string]any `json:"args"`
		IdempotencyKey string         `json:"idempotency_key"`
		RunID          string         `json:"run_id"`
		ClientID       string         `json:"client_id"` // ignored
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_json")
		return
	}
	outcome, err := h.deps.Gateway.ExecuteTool(r.Context(), bearer(r), execution.Request{
		RunID: req.RunID, ToolName: req.ToolName, Args: req.Args, IdempotencyKey: req.IdempotencyKey, ClientID: req.ClientID,
	})
	if err != nil {
		status := http.StatusBadRequest
		code := "execution_failed"
		switch {
		case errors.Is(err, execution.ErrInvalidToken), errors.Is(err, execution.ErrTokenExpired), errors.Is(err, execution.ErrTokenRevoked), errors.Is(err, clients.ErrClientInactive):
			status, code = http.StatusUnauthorized, "invalid_token"
		case errors.Is(err, execution.ErrTokenScope), errors.Is(err, execution.ErrTenantMismatch):
			status, code = http.StatusForbidden, "forbidden"
		case errors.Is(err, execution.ErrIdempotencyConflict):
			status, code = http.StatusConflict, "idempotency_conflict"
		case errors.Is(err, gateway.ErrLoopBreaker):
			status, code = http.StatusConflict, "loop_breaker"
		}
		writeErr(w, status, code)
		return
	}
	status := http.StatusOK
	if outcome.Status == execution.StatusWaitingApproval {
		status = http.StatusAccepted
	}
	writeJSON(w, status, outcome)
}

func (h *gatewayHandler) agentGetExecution(w http.ResponseWriter, r *http.Request) {
	tctx, err := h.deps.Clients.Verify(r.Context(), bearer(r))
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "invalid_token")
		return
	}
	step, err := h.deps.Gateway.GetStep(r.Context(), tctx.TenantID, r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "step_not_found")
		return
	}
	// Tenant from token only: GetStep is tenant-scoped.
	writeJSON(w, http.StatusOK, step)
}

func (h *gatewayHandler) agentRun(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Prompt string `json:"prompt"`
	}
	if err := decodeBody(r, &req); err != nil || req.Prompt == "" {
		writeErr(w, http.StatusBadRequest, "prompt_required")
		return
	}
	tctx, err := h.deps.Clients.VerifyScope(r.Context(), bearer(r), "tools:execute")
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "invalid_token")
		return
	}
	m, modelErr := h.deps.ModelProvider(r.Context())
	if modelErr != nil || m == nil {
		writeErr(w, http.StatusInternalServerError, "model_unavailable")
		return
	}
	result, err := h.deps.AgentRuntime.Execute(r.Context(), tctx, bearer(r), m, req.Prompt)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "run_failed")
		return
	}
	status := http.StatusOK
	if result.Status == "waiting_approval" {
		status = http.StatusAccepted
	}
	writeJSON(w, status, result)
}

func (h *gatewayHandler) agentHeartbeat(w http.ResponseWriter, r *http.Request) {
	tctx, err := h.deps.Clients.Verify(r.Context(), bearer(r))
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "invalid_token")
		return
	}
	if err := h.deps.Gateway.RecordHeartbeat(r.Context(), tctx.TenantID); err != nil {
		writeErr(w, http.StatusInternalServerError, "heartbeat_failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *gatewayHandler) agentCompleteRun(w http.ResponseWriter, r *http.Request) {
	tctx, err := h.deps.Clients.Verify(r.Context(), bearer(r))
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "invalid_token")
		return
	}
	runID := r.PathValue("id")
	if _, err := h.deps.Sessions.GetLinkByRunForTenant(r.Context(), tctx.TenantID, runID); err != nil {
		writeErr(w, http.StatusNotFound, "run_not_found")
		return
	}
	if err := h.deps.Sessions.SetRunStatus(r.Context(), runID, sessions.StatusCompleted); err != nil {
		writeErr(w, http.StatusInternalServerError, "complete_failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- intake -----------------------------------------------------------------

func (h *gatewayHandler) intakeFile(w http.ResponseWriter, r *http.Request) {
	clientID, _, err := h.deps.Clients.ConsumeIntake(r.Context(), r.PathValue("link"))
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "invalid_intake_link")
		return
	}
	if err := r.ParseMultipartForm(11 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_multipart")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "file_required")
		return
	}
	defer func() { _ = file.Close() }()
	content, err := io.ReadAll(io.LimitReader(file, clients.MaxFileBytes+1))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "read_failed")
		return
	}
	stored, err := h.deps.Clients.WriteFile(r.Context(), clientID, header.Filename, "intake", content)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "store_failed")
		return
	}
	indexing := "skipped"
	if _, err := h.deps.Knowledge.Ingest(r.Context(), clientID, stored.ID); err == nil {
		indexing = "indexed"
	}
	writeJSON(w, http.StatusCreated, map[string]any{"file": stored, "indexing": indexing})
}

func (h *gatewayHandler) intakeSecret(w http.ResponseWriter, r *http.Request) {
	clientID, _, err := h.deps.Clients.ConsumeIntake(r.Context(), r.PathValue("link"))
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "invalid_intake_link")
		return
	}
	var req struct {
		Slot    string `json:"slot"`
		Purpose string `json:"purpose"`
		Value   string `json:"value"`
	}
	if err := decodeBody(r, &req); err != nil || req.Value == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request")
		return
	}
	view, err := h.deps.Vault.Put(r.Context(), vault.Ref{ClientID: clientID, Slot: req.Slot, Purpose: req.Purpose}, []byte(req.Value), nil)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "store_failed")
		return
	}
	writeJSON(w, http.StatusCreated, view)
}
