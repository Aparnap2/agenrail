// Package agent is Agenrail's ADK runtime adapter (Gate 3 Slice 5): one
// llmagent whose tools all call the shared gateway ExecutionService
// in-process (no loopback HTTP), with persistent ADK sessions from
// internal/sessions and run/session linkage in the prototype ledger.
package agent

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"iter"

	"github.com/Aparnap2/agenrail/internal/execution"
	"github.com/Aparnap2/agenrail/internal/gateway"
	"github.com/Aparnap2/agenrail/internal/sessions"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
	"google.golang.org/genai"
)

// Runtime binds the gateway to persistent ADK sessions.
type Runtime struct {
	Gateway  *gateway.Service
	Sessions *sessions.Store
}

// Result summarizes one agent run (sanitized: no prompts or raw payloads).
type Result struct {
	RunID           string
	SessionID       string
	Status          string // completed | waiting_approval | failed
	FinalText       string
	ToolCalls       int
	PendingStepID   string
	PendingApproval string
}

// BuiltAgent wraps the gated llmagent plus its last tool outcome.
type BuiltAgent struct {
	Agent       agent.Agent
	LastOutcome func() *execution.Outcome
}

// BuildAgent constructs the gated llmagent for one verified tenant context.
// Every registry tool becomes a function tool routed through the gateway.
func (r *Runtime) BuildAgent(ctx context.Context, tc execution.TenantContext, plainToken, runID string, m model.LLM) (BuiltAgent, error) {
	if r.Gateway == nil || r.Sessions == nil {
		return BuiltAgent{}, fmt.Errorf("agent: gateway and sessions are required")
	}
	var lastOutcome *execution.Outcome
	var tools []tool.Tool
	for _, gatewayTool := range r.Gateway.Registry.Tools() {
		toolName := gatewayTool.Def.Name
		fn, err := functiontool.New(functiontool.Config{
			Name:        toolName,
			Description: fmt.Sprintf("Governed Agenrail tool %s", toolName),
		}, func(aCtx agent.Context, args map[string]any) (map[string]any, error) {
			if args == nil {
				args = map[string]any{}
			}
			idemKey, _ := args["idempotency_key"].(string)
			delete(args, "idempotency_key")
			delete(args, "client_id")
			delete(args, "tenant_id")
			if idemKey == "" {
				sum := sha256.Sum256([]byte(runID + "\x00" + toolName + "\x00" + fmt.Sprintf("%v", args)))
				idemKey = "adk-" + hex.EncodeToString(sum[:16])
			}
			outcome, err := r.Gateway.ExecuteTool(ctx, plainToken, execution.Request{
				RunID:          runID,
				ToolName:       toolName,
				Args:           args,
				IdempotencyKey: idemKey,
			})
			if err != nil {
				return map[string]any{"status": "error", "error": err.Error()}, nil
			}
			copyOutcome := outcome
			lastOutcome = &copyOutcome
			return map[string]any{
				"status":      outcome.Status,
				"summary":     outcome.Summary,
				"step_id":     outcome.StepID,
				"approval_id": outcome.ApprovalID,
				"error":       outcome.Error,
			}, nil
		})
		if err != nil {
			return BuiltAgent{}, fmt.Errorf("agent: build tool %s: %w", toolName, err)
		}
		tools = append(tools, fn)
	}
	built, err := llmagent.New(llmagent.Config{
		Name:        "agenrail-agent",
		Description: "Agenrail governed agent",
		Model:       m,
		Tools:       tools,
	})
	if err != nil {
		return BuiltAgent{}, fmt.Errorf("agent: build llmagent: %w", err)
	}
	return BuiltAgent{Agent: built, LastOutcome: func() *execution.Outcome { return lastOutcome }}, nil
}

// Execute runs one prompt for a verified tenant: creates the persistent
// session + run link, runs the gated agent, and settles link status.
// Approval-required tools return waiting_approval with pending IDs; the
// owner resumes via gateway Approve+Dispatch, after which a replay of the
// same idempotency key returns the stored result (ADR-0004 resume contract).
func (r *Runtime) Execute(ctx context.Context, tc execution.TenantContext, plainToken string, m model.LLM, prompt string) (Result, error) {
	runID := "run-" + randomHex(12)
	sessionID := "sess-" + runID
	ref := sessions.Ref{AppName: sessions.AppName, UserID: tc.UserID, SessionID: sessionID}
	if _, err := r.Sessions.CreateSession(ctx, sessions.CreateRequest{
		Ref: ref, TenantID: tc.TenantID, RunID: runID, Status: sessions.StatusActive,
	}); err != nil {
		return Result{}, fmt.Errorf("agent: create session: %w", err)
	}

	built, err := r.BuildAgent(ctx, tc, plainToken, runID, m)
	if err != nil {
		return Result{}, err
	}
	ag := built.Agent
	rnr, err := runner.New(runner.Config{
		AppName:           sessions.AppName,
		Agent:             ag,
		SessionService:    r.Sessions.ADKService(),
		AutoCreateSession: true,
	})
	if err != nil {
		return Result{}, fmt.Errorf("agent: runner: %w", err)
	}

	result := Result{RunID: runID, SessionID: sessionID, Status: "completed"}
	toolCalls := 0
	for ev, err := range rnr.Run(ctx, tc.UserID, sessionID, genai.NewContentFromText(prompt, genai.RoleUser), agent.RunConfig{}) {
		if err != nil {
			_ = r.Sessions.SetRunStatus(ctx, runID, sessions.StatusFailed)
			return Result{}, fmt.Errorf("agent: run iteration: %w", err)
		}
		if ev.Content != nil {
			for _, part := range ev.Content.Parts {
				if part.FunctionCall != nil {
					toolCalls++
				}
				if part.Text != "" && ev.Author != tc.UserID {
					result.FinalText = part.Text
				}
			}
		}
	}
	result.ToolCalls = toolCalls
	if built.LastOutcome != nil && built.LastOutcome() != nil {
		last := *built.LastOutcome()
		if last.Status == execution.StatusWaitingApproval {
			result.Status = "waiting_approval"
			result.PendingStepID = last.StepID
			result.PendingApproval = last.ApprovalID
		}
	}
	linkStatus := sessions.StatusCompleted
	if result.Status == "waiting_approval" {
		linkStatus = sessions.StatusPendingApproval
	}
	_ = r.Sessions.SetRunStatus(ctx, runID, linkStatus)
	return result, nil
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// --- ScriptedModel: deterministic dev/test model ---------------------------

// ScriptedCall is one scripted function call.
type ScriptedCall struct {
	Name string
	Args map[string]any
}

// ScriptedModel yields scripted function calls in order, then final text.
// It is the deterministic model for tests and offline dev-agent runs.
type ScriptedModel struct {
	Calls []ScriptedCall
	index int
}

// Name implements model.Model.
func (m *ScriptedModel) Name() string { return "scripted-model" }

// Capabilities implements model.Model.
func (m *ScriptedModel) Capabilities() model.Capabilities { return model.Capabilities{} }

// GenerateContent implements model.Model.
func (m *ScriptedModel) GenerateContent(_ context.Context, req *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		last := req.Contents[len(req.Contents)-1]
		for _, p := range last.Parts {
			if p.FunctionResponse != nil {
				yield(&model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{Text: "done"}}}, TurnComplete: true}, nil)
				return
			}
		}
		if m.index < len(m.Calls) {
			call := m.Calls[m.index]
			m.index++
			yield(&model.LLMResponse{
				Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{
					FunctionCall: &genai.FunctionCall{ID: fmt.Sprintf("call-%d", m.index), Name: call.Name, Args: call.Args},
				}}},
				TurnComplete: true,
			}, nil)
			return
		}
		yield(&model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{Text: "done"}}}, TurnComplete: true}, nil)
	}
}

var _ model.LLM = (*ScriptedModel)(nil)
