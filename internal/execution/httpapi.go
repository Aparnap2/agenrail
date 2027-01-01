package execution

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

// PROTOTYPE external handler. It proves external-request parity with the
// ADK-native path by calling the same ToolExecutionService. It is NOT
// mounted on the production serve routes (internal/app) and must not be
// exposed beyond tests until Gate 3 builds the real gateway.
//
// POST /proto/execute
//
//	Authorization: Bearer <token>   (verified by the configured TokenVerifier)
//	{"tool": "...", "args": {...}, "idempotency_key": "...",
//	 "run_id": "...", "session_id": "...", "client_id": "..." (ignored)}
func (s *Service) PrototypeHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /proto/execute", s.handleProtoExecute)
	return mux
}

type protoExecuteRequest struct {
	Tool           string         `json:"tool"`
	Args           map[string]any `json:"args"`
	IdempotencyKey string         `json:"idempotency_key"`
	RunID          string         `json:"run_id"`
	SessionID      string         `json:"session_id"`
	// ClientID is agent-supplied and ignored (tenant comes from the token).
	ClientID string `json:"client_id"`
}

func (s *Service) handleProtoExecute(w http.ResponseWriter, r *http.Request) {
	token := bearerToken(r.Header.Get("Authorization"))
	tctx, err := s.VerifyToken(r.Context(), token)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid_token"})
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_body"})
		return
	}
	var req protoExecuteRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid_json"})
		return
	}
	if req.Tool == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "missing_tool"})
		return
	}

	outcome, err := s.ExecuteTool(r.Context(), tctx, Request{
		RunID:          req.RunID,
		SessionID:      req.SessionID,
		ToolName:       req.Tool,
		Args:           req.Args,
		IdempotencyKey: req.IdempotencyKey,
		ClientID:       req.ClientID, // ignored by ExecuteTool
	})
	if err != nil {
		status := http.StatusInternalServerError
		code := "execution_failed"
		switch {
		case errors.Is(err, ErrIdempotencyConflict):
			status, code = http.StatusConflict, "idempotency_conflict"
		case errors.Is(err, ErrInvalidArgs), errors.Is(err, ErrSecretMaterial), errors.Is(err, ErrToolNotFound):
			status, code = http.StatusBadRequest, "invalid_request"
		case errors.Is(err, ErrMissingTenant), errors.Is(err, ErrTenantMismatch):
			status, code = http.StatusForbidden, "tenant_context_invalid"
		}
		writeJSON(w, status, map[string]any{"error": code})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"step_id":     outcome.StepID,
		"run_id":      outcome.RunID,
		"status":      outcome.Status,
		"approval_id": outcome.ApprovalID,
		"summary":     outcome.Summary,
		"error":       outcome.Error,
	})
}

func bearerToken(header string) string {
	header = strings.TrimSpace(header)
	if len(header) > 7 && strings.EqualFold(header[:7], "Bearer ") {
		return strings.TrimSpace(header[7:])
	}
	return header
}

func writeJSON(w http.ResponseWriter, status int, payload map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
