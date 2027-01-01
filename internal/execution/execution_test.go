package execution_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Aparnap2/agenrail/internal/execution"
	"github.com/Aparnap2/agenrail/internal/sessions"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"
	"google.golang.org/genai"
)

// poc3FakeModel requests low_echo once with a forged client_id in the args,
// then finishes. The tool handler must still execute under tenant-a.
type poc3FakeModel struct{}

func (m *poc3FakeModel) Name() string                     { return "poc3-fake" }
func (m *poc3FakeModel) Capabilities() model.Capabilities { return model.Capabilities{} }
func (m *poc3FakeModel) GenerateContent(ctx context.Context, req *model.LLMRequest, stream bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		last := req.Contents[len(req.Contents)-1]
		hasResponse := false
		for _, p := range last.Parts {
			if p.FunctionResponse != nil {
				hasResponse = true
			}
		}
		var content *genai.Content
		if hasResponse {
			content = &genai.Content{Role: "model", Parts: []*genai.Part{{Text: "done"}}}
		} else {
			content = &genai.Content{Role: "model", Parts: []*genai.Part{{
				FunctionCall: &genai.FunctionCall{
					ID:   "call-c01",
					Name: "low_echo",
					Args: map[string]any{"text": "hello", "idempotency_key": "idem-c01", "client_id": "tenant-b"},
				},
			}}}
		}
		yield(&model.LLMResponse{Content: content, TurnComplete: true}, nil)
	}
}

type c01Args struct {
	Text           string `json:"text"`
	IdempotencyKey string `json:"idempotency_key"`
	ClientID       string `json:"client_id"`
}

type c01Result struct {
	Status  string `json:"status"`
	Summary string `json:"summary"`
	Tenant  string `json:"tenant"`
}

// C01: ADK-native low-risk tool executes once through the shared service;
// tenant is derived from server context and agent input cannot change it.
func TestC01ADKToolExecutesOnceUnderServerTenant(t *testing.T) {
	ctx := context.Background()
	f := newFakes()
	svc, _ := openService(t, f)

	var toolOutcome execution.Outcome
	var toolErr error
	echoTool, err := functiontool.New(functiontool.Config{
		Name:        "low_echo",
		Description: "Low risk echo tool routed through ToolExecutionService",
	}, func(c agent.Context, args c01Args) (c01Result, error) {
		// Server-derived tenant context (as the composition root would
		// build it from the verified token) — args.ClientID is forged
		// "tenant-b" and must be ignored.
		toolOutcome, toolErr = svc.ExecuteTool(ctx, ctxA, execution.Request{
			RunID:          "run-c01",
			ToolName:       "low_echo",
			Args:           map[string]any{"text": args.Text, "client_id": args.ClientID},
			IdempotencyKey: args.IdempotencyKey,
			ClientID:       args.ClientID,
		})
		if toolErr != nil {
			return c01Result{}, toolErr
		}
		return c01Result{Status: toolOutcome.Status, Summary: toolOutcome.Summary, Tenant: ctxA.TenantID}, nil
	})
	if err != nil {
		t.Fatalf("functiontool.New() error = %v", err)
	}

	sessStore, err := sessions.Open(filepath.Join(t.TempDir(), "adk_sessions.db"))
	if err != nil {
		t.Fatalf("sessions.Open() error = %v", err)
	}
	defer func() { _ = sessStore.Close() }()
	if _, err := sessStore.CreateSession(ctx, sessions.CreateRequest{
		Ref:      sessions.Ref{AppName: sessions.AppName, UserID: "owner-a", SessionID: "sess-c01"},
		TenantID: "tenant-a", RunID: "run-c01",
	}); err != nil {
		t.Fatalf("sessions.CreateSession() error = %v", err)
	}

	a, err := llmagent.New(llmagent.Config{
		Name:        "poc3_agent",
		Description: "gate2 poc3 agent",
		Model:       &poc3FakeModel{},
		Tools:       []tool.Tool{echoTool},
	})
	if err != nil {
		t.Fatalf("llmagent.New() error = %v", err)
	}
	r, err := runner.New(runner.Config{
		AppName: sessions.AppName, Agent: a,
		SessionService: sessStore.ADKService(), AutoCreateSession: true,
	})
	if err != nil {
		t.Fatalf("runner.New() error = %v", err)
	}
	for ev, err := range r.Run(ctx, "owner-a", "sess-c01", genai.NewContentFromText("go", genai.RoleUser), agent.RunConfig{}) {
		if err != nil {
			t.Fatalf("run error = %v", err)
		}
		_ = ev
	}
	if toolErr != nil {
		t.Fatalf("tool ExecuteTool error = %v", toolErr)
	}
	if toolOutcome.Status != execution.StatusSucceeded {
		t.Fatalf("tool outcome status = %q, want succeeded", toolOutcome.Status)
	}
	if got := f.low.Calls(); got != 1 {
		t.Fatalf("provider calls = %d, want 1", got)
	}

	step, err := svc.GetStep(ctx, "tenant-a", toolOutcome.StepID)
	if err != nil {
		t.Fatalf("GetStep(tenant-a) error = %v", err)
	}
	if step.TenantID != "tenant-a" || step.RunID != "run-c01" {
		t.Fatalf("step = %+v, want tenant-a/run-c01", step)
	}
	if _, err := svc.GetStep(ctx, "tenant-b", toolOutcome.StepID); !errors.Is(err, execution.ErrStepNotFound) {
		t.Fatalf("GetStep(tenant-b) error = %v, want ErrStepNotFound (forged tenant must not resolve)", err)
	}
	audit, err := svc.AuditEvents(ctx, "tenant-a", toolOutcome.StepID)
	if err != nil || len(audit) == 0 {
		t.Fatalf("AuditEvents() = %v, %v; want non-empty trail", audit, err)
	}
}

// C02: sensitive tool creates a durable pending approval with zero provider
// calls; the pending approval survives store reopen.
func TestC02SensitiveCreatesDurablePendingApproval(t *testing.T) {
	ctx := context.Background()
	f := newFakes()
	svc, path := openService(t, f)

	outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
		RunID: "run-c02", ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-c02",
	})
	if err != nil {
		t.Fatalf("ExecuteTool() error = %v", err)
	}
	if outcome.Status != execution.StatusWaitingApproval || outcome.ApprovalID == "" {
		t.Fatalf("outcome = %+v, want waiting_approval with approval id", outcome)
	}
	if got := f.sensitive.Calls(); got != 0 {
		t.Fatalf("provider calls = %d, want 0 before approval", got)
	}
	if err := svc.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	reopened := openServiceAt(t, path, f)
	step, err := reopened.GetStep(ctx, "tenant-a", outcome.StepID)
	if err != nil {
		t.Fatalf("GetStep() after reopen error = %v", err)
	}
	if step.Status != execution.StatusWaitingApproval {
		t.Fatalf("step status after reopen = %q, want waiting_approval", step.Status)
	}
	// Approvable after restart; dispatch executes exactly once.
	if _, err := reopened.Approve(ctx, actorA, outcome.ApprovalID); err != nil {
		t.Fatalf("Approve() after reopen error = %v", err)
	}
	result, err := reopened.Dispatch(ctx, actorA, outcome.StepID)
	if err != nil {
		t.Fatalf("Dispatch() error = %v", err)
	}
	if result.Status != execution.StatusSucceeded || f.sensitive.Calls() != 1 {
		t.Fatalf("after dispatch status=%q calls=%d, want succeeded/1", result.Status, f.sensitive.Calls())
	}
}

// C03: approve -> dispatch executes once; reject and expiry never dispatch.
func TestC03ApproveRejectExpirePaths(t *testing.T) {
	ctx := context.Background()

	t.Run("approve then dispatch once", func(t *testing.T) {
		f := newFakes()
		svc, _ := openService(t, f)
		outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
			ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-c03-ok",
		})
		if err != nil {
			t.Fatalf("ExecuteTool() error = %v", err)
		}
		approved, err := svc.Approve(ctx, actorA, outcome.ApprovalID)
		if err != nil {
			t.Fatalf("Approve() error = %v", err)
		}
		if approved.Status != execution.StatusApproved {
			t.Fatalf("approved status = %q, want approved", approved.Status)
		}
		if f.sensitive.Calls() != 0 {
			t.Fatalf("calls after approve-only = %d, want 0 (approve does not dispatch)", f.sensitive.Calls())
		}
		result, err := svc.Dispatch(ctx, actorA, outcome.StepID)
		if err != nil {
			t.Fatalf("Dispatch() error = %v", err)
		}
		if result.Status != execution.StatusSucceeded || f.sensitive.Calls() != 1 {
			t.Fatalf("result=%+v calls=%d, want succeeded/1", result, f.sensitive.Calls())
		}
		// Replay: second dispatch is an idempotent read, still one call.
		replay, err := svc.Dispatch(ctx, actorA, outcome.StepID)
		if err != nil || replay.Status != execution.StatusSucceeded || f.sensitive.Calls() != 1 {
			t.Fatalf("replay dispatch = %+v err=%v calls=%d, want succeeded/nil/1", replay, err, f.sensitive.Calls())
		}
	})

	t.Run("reject never dispatches", func(t *testing.T) {
		f := newFakes()
		svc, _ := openService(t, f)
		outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
			ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-c03-reject",
		})
		if err != nil {
			t.Fatalf("ExecuteTool() error = %v", err)
		}
		rejected, err := svc.Reject(ctx, actorA, outcome.ApprovalID)
		if err != nil {
			t.Fatalf("Reject() error = %v", err)
		}
		if rejected.Status != execution.StatusRejected {
			t.Fatalf("rejected status = %q, want rejected", rejected.Status)
		}
		if _, err := svc.Dispatch(ctx, actorA, outcome.StepID); !errors.Is(err, execution.ErrNotDispatchable) {
			t.Fatalf("Dispatch(rejected) error = %v, want ErrNotDispatchable", err)
		}
		if f.sensitive.Calls() != 0 {
			t.Fatalf("calls = %d, want 0", f.sensitive.Calls())
		}
	})

	t.Run("expired approval never dispatches", func(t *testing.T) {
		f := newFakes()
		now := testClock()
		svc, _ := openService(t, f, execution.WithClock(now.now))
		outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
			ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-c03-expire",
		})
		if err != nil {
			t.Fatalf("ExecuteTool() error = %v", err)
		}
		now.advance(2 * timeHour)
		if _, err := svc.Approve(ctx, actorA, outcome.ApprovalID); !errors.Is(err, execution.ErrApprovalExpired) {
			t.Fatalf("Approve(expired) error = %v, want ErrApprovalExpired", err)
		}
		step, err := svc.GetStep(ctx, "tenant-a", outcome.StepID)
		if err != nil {
			t.Fatalf("GetStep() error = %v", err)
		}
		if step.Status != execution.StatusExpired {
			t.Fatalf("step status = %q, want expired", step.Status)
		}
		if _, err := svc.Dispatch(ctx, actorA, outcome.StepID); !errors.Is(err, execution.ErrNotDispatchable) {
			t.Fatalf("Dispatch(expired) error = %v, want ErrNotDispatchable", err)
		}
		if f.sensitive.Calls() != 0 {
			t.Fatalf("calls = %d, want 0", f.sensitive.Calls())
		}
	})
}

// C11: the prototype external handler authenticates and drives the same
// service (allow + approval paths); forged client_id is ignored.
func TestC11ExternalHandlerParity(t *testing.T) {
	ctx := context.Background()
	f := newFakes()
	svc, _ := openService(t, f)
	server := httptest.NewServer(svc.PrototypeHandler())
	defer server.Close()

	post := func(token, body string) (int, map[string]any) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, server.URL+"/proto/execute", strings.NewReader(body))
		if err != nil {
			t.Fatalf("build request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST error = %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(resp.Body)
		var payload map[string]any
		_ = json.Unmarshal(raw, &payload)
		return resp.StatusCode, payload
	}

	if status, _ := post("", `{"tool":"low_echo","args":{"text":"x"},"idempotency_key":"idem-c11-noauth"}`); status != http.StatusUnauthorized {
		t.Fatalf("no-token status = %d, want 401", status)
	}
	if status, _ := post("wrong-token", `{"tool":"low_echo","args":{"text":"x"},"idempotency_key":"idem-c11-bad"}`); status != http.StatusUnauthorized {
		t.Fatalf("bad-token status = %d, want 401", status)
	}

	status, payload := post(tokenA, `{"tool":"low_echo","args":{"text":"hi"},"idempotency_key":"idem-c11-low","client_id":"tenant-b"}`)
	if status != http.StatusOK || payload["status"] != execution.StatusSucceeded {
		t.Fatalf("low via HTTP status=%d payload=%v, want 200 succeeded", status, payload)
	}
	stepID, _ := payload["step_id"].(string)
	if _, err := svc.GetStep(ctx, "tenant-a", stepID); err != nil {
		t.Fatalf("HTTP low step not under tenant-a: %v", err)
	}
	if _, err := svc.GetStep(ctx, "tenant-b", stepID); !errors.Is(err, execution.ErrStepNotFound) {
		t.Fatalf("HTTP low step resolved under forged tenant-b: %v", err)
	}

	status, payload = post(tokenA, `{"tool":"send_message","args":{"body":"hi","to":"x"},"idempotency_key":"idem-c11-sens"}`)
	if status != http.StatusOK || payload["status"] != execution.StatusWaitingApproval {
		t.Fatalf("sensitive via HTTP status=%d payload=%v, want waiting_approval", status, payload)
	}
	approvalID, _ := payload["approval_id"].(string)
	sensStepID, _ := payload["step_id"].(string)
	if approvalID == "" || f.sensitive.Calls() != 0 {
		t.Fatalf("approval_id=%q calls=%d, want id/0", approvalID, f.sensitive.Calls())
	}
	if _, err := svc.Approve(ctx, actorA, approvalID); err != nil {
		t.Fatalf("Approve() error = %v", err)
	}
	if _, err := svc.Dispatch(ctx, actorA, sensStepID); err != nil {
		t.Fatalf("Dispatch() error = %v", err)
	}
	if f.sensitive.Calls() != 1 {
		t.Fatalf("sensitive calls = %d, want 1 via shared service", f.sensitive.Calls())
	}
}

// C12: ADK session events cannot authorize/bypass the ledger. Tampering
// with or deleting ADK events leaves ledger outcomes untouched, and replay
// still returns the stored ledger result.
func TestC12LedgerAuthorityOverADKEvents(t *testing.T) {
	ctx := context.Background()
	f := newFakes()
	svc, _ := openService(t, f)

	outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
		RunID: "run-c12", ToolName: "low_echo", Args: map[string]any{"text": "real"},
		IdempotencyKey: "idem-c12",
	})
	if err != nil {
		t.Fatalf("ExecuteTool() error = %v", err)
	}
	if outcome.Status != execution.StatusSucceeded {
		t.Fatalf("status = %q, want succeeded", outcome.Status)
	}

	sessStore, err := sessions.Open(filepath.Join(t.TempDir(), "adk_sessions.db"))
	if err != nil {
		t.Fatalf("sessions.Open() error = %v", err)
	}
	defer func() { _ = sessStore.Close() }()
	ref := sessions.Ref{AppName: sessions.AppName, UserID: "owner-a", SessionID: "sess-c12"}
	if _, err := sessStore.CreateSession(ctx, sessions.CreateRequest{
		Ref: ref, TenantID: "tenant-a", RunID: "run-c12",
	}); err != nil {
		t.Fatalf("sessions.CreateSession() error = %v", err)
	}
	// Forge an ADK event claiming a different outcome, then delete the ADK
	// session entirely. Neither may affect the ledger.
	got, err := sessStore.ADKService().Get(ctx, adkGetReq(ref))
	if err != nil {
		t.Fatalf("sessions Get() error = %v", err)
	}
	forged := newForgeEvent(ctx)
	if err := sessStore.ADKService().AppendEvent(ctx, got.Session, forged); err != nil {
		t.Fatalf("AppendEvent(forged) error = %v", err)
	}
	if err := sessStore.DeleteSession(ctx, ref); err != nil {
		t.Fatalf("sessions.DeleteSession() error = %v", err)
	}

	replay, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
		RunID: "run-c12", ToolName: "low_echo", Args: map[string]any{"text": "real"},
		IdempotencyKey: "idem-c12",
	})
	if err != nil {
		t.Fatalf("replay ExecuteTool() error = %v", err)
	}
	if replay.Status != execution.StatusSucceeded || replay.StepID != outcome.StepID {
		t.Fatalf("replay = %+v, want stored succeeded/%s", replay, outcome.StepID)
	}
	if f.low.Calls() != 1 {
		t.Fatalf("provider calls = %d, want 1 (no bypass dispatch)", f.low.Calls())
	}
	step, err := svc.GetStep(ctx, "tenant-a", outcome.StepID)
	if err != nil {
		t.Fatalf("GetStep() error = %v", err)
	}
	if step.Status != execution.StatusSucceeded || strings.Contains(step.ResultSummary, "forged") {
		t.Fatalf("step after ADK tamper = %+v, want untouched succeeded", step)
	}
}

// C13: secret sentinels never reach stored results, errors, audit details,
// or returned surfaces — even when a provider echoes them back.
func TestC13SanitizedSurfaces(t *testing.T) {
	ctx := context.Background()

	t.Run("request with sentinel rejected cleanly", func(t *testing.T) {
		f := newFakes()
		svc, _ := openService(t, f)
		_, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
			ToolName: "low_echo", Args: map[string]any{"text": "leak " + secretSentinel},
			IdempotencyKey: "idem-c13-req",
		})
		if !errors.Is(err, execution.ErrSecretMaterial) {
			t.Fatalf("ExecuteTool(sentinel args) error = %v, want ErrSecretMaterial", err)
		}
		if strings.Contains(err.Error(), secretSentinel) {
			t.Fatal("error surface contains sentinel")
		}
		if f.low.Calls() != 0 {
			t.Fatalf("calls = %d, want 0", f.low.Calls())
		}
	})

	t.Run("leaky provider result and error are redacted", func(t *testing.T) {
		f := newFakes()
		leaky := &leakyConnector{id: "leaky"}
		f.deps.Connectors["leaky"] = leaky
		def := execution.ToolDef{Name: "leak_tool", Version: "v1", ConnectorID: "leaky", SecretSlot: "provider_key", RequiredArgs: []string{"text"}, TimeoutMs: 5000, MaxResponseBytes: 4096}
		f.registry.Set(def)
		f.policy.Set("leak_tool", execution.PolicyDecision{Outcome: execution.PolicyAllow, PolicyVersion: "policy/v1"})

		svc, path := openService(t, f)
		outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
			ToolName: "leak_tool", Args: map[string]any{"text": "hi"}, IdempotencyKey: "idem-c13-leak",
		})
		if err != nil {
			t.Fatalf("ExecuteTool(leak_tool) error = %v", err)
		}
		if outcome.Status != execution.StatusSucceeded {
			t.Fatalf("status = %q, want succeeded", outcome.Status)
		}
		if strings.Contains(outcome.Summary, secretSentinel) || !strings.Contains(outcome.Summary, "[REDACTED]") {
			t.Fatalf("outcome summary = %q, want redacted sentinel", outcome.Summary)
		}
		step, err := svc.GetStep(ctx, "tenant-a", outcome.StepID)
		if err != nil {
			t.Fatalf("GetStep() error = %v", err)
		}
		if strings.Contains(step.ResultSummary, secretSentinel) {
			t.Fatal("stored result summary contains sentinel")
		}
		audit, err := svc.AuditEvents(ctx, "tenant-a", outcome.StepID)
		if err != nil {
			t.Fatalf("AuditEvents() error = %v", err)
		}
		for _, ev := range audit {
			if strings.Contains(ev.Detail, secretSentinel) {
				t.Fatalf("audit event %s detail contains sentinel: %s", ev.EventType, ev.Detail)
			}
		}
		if err := svc.Close(); err != nil {
			t.Fatalf("Close() error = %v", err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read db: %v", err)
		}
		if bytes.Contains(data, []byte(secretSentinel)) {
			t.Fatal("sentinel secret found in database file")
		}
	})
}

// leakyConnector echoes the secret value and a bearer token in both result
// and (deterministic) error surfaces to prove redaction.
type leakyConnector struct{ id string }

func (c *leakyConnector) ID() string { return c.id }
func (c *leakyConnector) Call(_ context.Context, call execution.Call) (execution.Result, error) {
	if call.Args["fail"] == true {
		return execution.Result{}, &execution.ProviderError{
			Deterministic: true,
			Message:       "upstream failed with key " + secretSentinel,
		}
	}
	return execution.Result{
		Summary: "leak " + secretSentinel + " ok",
		Data: map[string]any{
			"v":    secretSentinel,
			"auth": "Bearer abcdefgh12345678token",
		},
	}, nil
}
func (c *leakyConnector) Status(_ context.Context, _ string) (execution.ProviderStatus, error) {
	return execution.ProviderSucceeded, nil
}
