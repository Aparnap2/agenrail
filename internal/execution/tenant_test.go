package execution_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/execution"
)

// D01: token verification failures — malformed, unknown, expired, revoked,
// and wrong-scope tokens are all rejected with distinct errors, and a
// revoked token cannot drive execution through the HTTP seam.
func TestD01TokenLifecycleFailures(t *testing.T) {
	ctx := context.Background()
	ts := execution.NewTokenService()

	plain, tokenID, err := ts.Issue("tenant-a", "owner-a", []string{"tool:execute"}, time.Hour)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	if _, err := ts.Verify(ctx, plain); err != nil {
		t.Fatalf("Verify(valid) error = %v", err)
	}
	if _, err := ts.VerifyScope(ctx, plain, "tool:execute"); err != nil {
		t.Fatalf("VerifyScope(granted) error = %v", err)
	}
	if _, err := ts.VerifyScope(ctx, plain, "admin:delete"); !errors.Is(err, execution.ErrTokenScope) {
		t.Fatalf("VerifyScope(wrong) error = %v, want ErrTokenScope", err)
	}

	malformed := []string{"", "x", "agt_short", "bearer " + plain, plain[:len(plain)-2]}
	for _, bad := range malformed {
		if _, err := ts.Verify(ctx, bad); !errors.Is(err, execution.ErrInvalidToken) {
			t.Fatalf("Verify(%q) error = %v, want ErrInvalidToken", bad, err)
		}
	}
	unknown := "agt_" + strings.Repeat("0", 64)
	if _, err := ts.Verify(ctx, unknown); !errors.Is(err, execution.ErrInvalidToken) {
		t.Fatalf("Verify(unknown) error = %v, want ErrInvalidToken", err)
	}

	short, _, err := ts.Issue("tenant-a", "owner-a", nil, 20*time.Millisecond)
	if err != nil {
		t.Fatalf("Issue(short) error = %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	if _, err := ts.Verify(ctx, short); !errors.Is(err, execution.ErrTokenExpired) {
		t.Fatalf("Verify(expired) error = %v, want ErrTokenExpired", err)
	}

	if !ts.Revoke(tokenID) {
		t.Fatal("Revoke(valid tokenID) = false, want true")
	}
	if _, err := ts.Verify(ctx, plain); !errors.Is(err, execution.ErrTokenRevoked) {
		t.Fatalf("Verify(revoked) error = %v, want ErrTokenRevoked", err)
	}
	if _, err := ts.VerifyTokenID(ctx, tokenID); !errors.Is(err, execution.ErrTokenRevoked) {
		t.Fatalf("VerifyTokenID(revoked) error = %v, want ErrTokenRevoked", err)
	}
	if _, err := ts.VerifyTokenID(ctx, "tok-missing"); !errors.Is(err, execution.ErrInvalidToken) {
		t.Fatalf("VerifyTokenID(missing) error = %v, want ErrInvalidToken", err)
	}

	// Revoked token through the HTTP seam: 401 and zero provider calls.
	f := newFakes()
	f.deps.Tokens = ts
	svc, _ := openService(t, f)
	server := httptest.NewServer(svc.PrototypeHandler())
	defer server.Close()
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/proto/execute",
		strings.NewReader(`{"tool":"low_echo","args":{"text":"x"},"idempotency_key":"idem-d01-revoked"}`))
	req.Header.Set("Authorization", "Bearer "+plain)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST error = %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked token HTTP status = %d, want 401", resp.StatusCode)
	}
	if f.low.Calls() != 0 {
		t.Fatalf("provider calls = %d, want 0 (no partial execution)", f.low.Calls())
	}
}

// D02: tenant-selection injection via query, headers, and body cannot
// override the token-derived tenant.
func TestD02TenantInjectionViaHTTP(t *testing.T) {
	ctx := context.Background()
	f := newFakes()
	svc, _ := openService(t, f)
	server := httptest.NewServer(svc.PrototypeHandler())
	defer server.Close()

	cases := []struct {
		name  string
		url   string
		body  string
		setup func(req *http.Request)
	}{
		{"query param", "/proto/execute?client_id=tenant-b&tenant_id=tenant-b",
			`{"tool":"low_echo","args":{"text":"q"},"idempotency_key":"idem-d02-q"}`, nil},
		{"headers", "/proto/execute",
			`{"tool":"low_echo","args":{"text":"h"},"idempotency_key":"idem-d02-h"}`,
			func(req *http.Request) {
				req.Header.Set("X-Client-Id", "tenant-b")
				req.Header.Set("X-Tenant-Id", "tenant-b")
				req.Header.Set("X-Tenant-ID", "tenant-b")
			}},
		{"body client_id", "/proto/execute",
			`{"tool":"low_echo","args":{"text":"b"},"idempotency_key":"idem-d02-b","client_id":"tenant-b","tenant_id":"tenant-b"}`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodPost, server.URL+tc.url, strings.NewReader(tc.body))
			if err != nil {
				t.Fatalf("build request: %v", err)
			}
			req.Header.Set("Authorization", "Bearer "+tokenA)
			req.Header.Set("Content-Type", "application/json")
			if tc.setup != nil {
				tc.setup(req)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("POST error = %v", err)
			}
			defer func() { _ = resp.Body.Close() }()
			raw, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d body=%s, want 200 under token tenant", resp.StatusCode, raw)
			}
			var payload map[string]any
			if err := json.Unmarshal(raw, &payload); err != nil {
				t.Fatalf("decode: %v", err)
			}
			stepID, _ := payload["step_id"].(string)
			step, err := svc.GetStep(ctx, "tenant-a", stepID)
			if err != nil {
				t.Fatalf("GetStep(tenant-a) error = %v (injection redirected tenant?)", err)
			}
			if step.TenantID != "tenant-a" {
				t.Fatalf("step tenant = %q, want tenant-a", step.TenantID)
			}
			if _, err := svc.GetStep(ctx, "tenant-b", stepID); !errors.Is(err, execution.ErrStepNotFound) {
				t.Fatalf("step resolved under injected tenant-b: %v", err)
			}
		})
	}
}

// D03 (execution resources): cross-tenant read/approve/dispatch/audit all
// fail closed; the owning tenant is unaffected.
func TestD03CrossTenantExecutionResources(t *testing.T) {
	ctx := context.Background()
	f := newFakes()
	svc, _ := openService(t, f)

	outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
		RunID: "run-d03", ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-d03",
	})
	if err != nil {
		t.Fatalf("ExecuteTool() error = %v", err)
	}

	if _, err := svc.GetStep(ctx, "tenant-b", outcome.StepID); !errors.Is(err, execution.ErrStepNotFound) {
		t.Fatalf("GetStep(tenant-b) error = %v, want ErrStepNotFound", err)
	}
	if _, err := svc.AuditEvents(ctx, "tenant-b", outcome.StepID); !errors.Is(err, execution.ErrStepNotFound) {
		t.Fatalf("AuditEvents(tenant-b) error = %v, want ErrStepNotFound", err)
	}
	if _, err := svc.Approve(ctx, actorB, outcome.ApprovalID); !errors.Is(err, execution.ErrTenantMismatch) {
		t.Fatalf("Approve(tenant-b) error = %v, want ErrTenantMismatch", err)
	}
	if _, err := svc.Reject(ctx, actorB, outcome.ApprovalID); !errors.Is(err, execution.ErrTenantMismatch) {
		t.Fatalf("Reject(tenant-b) error = %v, want ErrTenantMismatch", err)
	}
	if _, err := svc.Dispatch(ctx, actorB, outcome.StepID); err == nil {
		t.Fatal("Dispatch(tenant-b) error = nil, want block")
	}
	if _, err := svc.Reconcile(ctx, actorB, outcome.StepID); err == nil {
		t.Fatal("Reconcile(tenant-b) error = nil, want block")
	}
	if _, err := svc.Dispatch(ctx, execution.ActorContext{}, outcome.StepID); !errors.Is(err, execution.ErrMissingTenant) {
		t.Fatalf("Dispatch(no actor tenant) error = %v, want ErrMissingTenant", err)
	}
	if f.sensitive.Calls() != 0 {
		t.Fatalf("calls = %d, want 0 after cross-tenant attempts", f.sensitive.Calls())
	}

	// A tenant-b step with the same tool is independent.
	other, err := svc.ExecuteTool(ctx, ctxB, execution.Request{
		RunID: "run-d03-b", ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-d03",
	})
	if err != nil {
		t.Fatalf("ExecuteTool(tenant-b, same key) error = %v", err)
	}
	if other.StepID == outcome.StepID {
		t.Fatal("cross-tenant idempotency collision: same step returned for both tenants")
	}
	if _, err := svc.Approve(ctx, actorA, other.ApprovalID); !errors.Is(err, execution.ErrTenantMismatch) {
		t.Fatalf("Approve(other tenant approval) error = %v, want ErrTenantMismatch", err)
	}

	// Owner flow still works for tenant-a.
	if _, err := svc.Approve(ctx, actorA, outcome.ApprovalID); err != nil {
		t.Fatalf("Approve(tenant-a) error = %v", err)
	}
	if _, err := svc.Dispatch(ctx, actorA, outcome.StepID); err != nil {
		t.Fatalf("Dispatch(tenant-a) error = %v", err)
	}
	if f.sensitive.Calls() != 1 {
		t.Fatalf("calls = %d, want 1", f.sensitive.Calls())
	}
}

// D07 (repository-level tampering, extending C06): tampering with the step
// tenant or the approval-record digest invalidates execution.
func TestD07RepositoryLevelTamperingInvalidates(t *testing.T) {
	ctx := context.Background()

	t.Run("step tenant tampered", func(t *testing.T) {
		f := newFakes()
		svc, path := openService(t, f)
		outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
			ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-d07-tenant",
		})
		if err != nil {
			t.Fatalf("ExecuteTool() error = %v", err)
		}
		tamperStepField(t, path, outcome.StepID, "tenant_id", "tenant-b")
		if _, err := svc.Approve(ctx, actorA, outcome.ApprovalID); !errors.Is(err, execution.ErrTenantMismatch) {
			t.Fatalf("Approve() after tenant tamper error = %v, want ErrTenantMismatch", err)
		}
		if f.sensitive.Calls() != 0 {
			t.Fatalf("calls = %d, want 0", f.sensitive.Calls())
		}
	})

	t.Run("approval digest tampered", func(t *testing.T) {
		f := newFakes()
		svc, path := openService(t, f)
		outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
			ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-d07-digest",
		})
		if err != nil {
			t.Fatalf("ExecuteTool() error = %v", err)
		}
		// Tamper the approval record directly.
		db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatalf("tamper open: %v", err)
		}
		if _, err := db.Exec("UPDATE pending_approvals_proto SET digest = ? WHERE id = ?",
			strings.Repeat("0", 64), outcome.ApprovalID); err != nil {
			t.Fatalf("tamper approval digest: %v", err)
		}
		_ = db.Close()

		if _, err := svc.Approve(ctx, actorA, outcome.ApprovalID); !errors.Is(err, execution.ErrDigestMismatch) {
			t.Fatalf("Approve() after approval-digest tamper error = %v, want ErrDigestMismatch", err)
		}
		if f.sensitive.Calls() != 0 {
			t.Fatalf("calls = %d, want 0", f.sensitive.Calls())
		}
		step, err := svc.GetStep(ctx, "tenant-a", outcome.StepID)
		if err != nil {
			t.Fatalf("GetStep() error = %v", err)
		}
		if step.Status == execution.StatusApproved || step.Status == execution.StatusSucceeded {
			t.Fatalf("step status = %q after digest tamper, want invalidated terminal", step.Status)
		}
	})

	t.Run("run tenant tampered", func(t *testing.T) {
		f := newFakes()
		svc, path := openService(t, f)
		outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
			RunID: "run-d07", ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-d07-run",
		})
		if err != nil {
			t.Fatalf("ExecuteTool() error = %v", err)
		}
		if _, err := svc.Approve(ctx, actorA, outcome.ApprovalID); err != nil {
			t.Fatalf("Approve() error = %v", err)
		}
		db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatalf("tamper open: %v", err)
		}
		if _, err := db.Exec("UPDATE agent_runs_proto SET tenant_id = ? WHERE id = ?", "tenant-b", "run-d07"); err != nil {
			t.Fatalf("tamper run tenant: %v", err)
		}
		_ = db.Close()
		if _, err := svc.Dispatch(ctx, actorA, outcome.StepID); err == nil {
			t.Fatal("Dispatch() after run-tenant tamper error = nil, want block")
		}
		if f.sensitive.Calls() != 0 {
			t.Fatalf("calls = %d, want 0", f.sensitive.Calls())
		}
	})
}

// D08 (token leg): revoking the originating token after approval blocks
// dispatch at revalidation; an expired originating token blocks approve.
func TestD08TokenRevocationBlocksDispatch(t *testing.T) {
	ctx := context.Background()
	ts := execution.NewTokenService()
	plain, tokenID, err := ts.Issue("tenant-a", "owner-a", []string{"tool:execute"}, time.Hour)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	tctx, err := ts.Verify(ctx, plain)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}

	f := newFakes()
	f.deps.Tokens = ts
	svc, _ := openService(t, f)

	outcome, err := svc.ExecuteTool(ctx, tctx, execution.Request{
		ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-d08-revoke",
	})
	if err != nil {
		t.Fatalf("ExecuteTool() error = %v", err)
	}
	step, err := svc.GetStep(ctx, "tenant-a", outcome.StepID)
	if err != nil {
		t.Fatalf("GetStep() error = %v", err)
	}
	if step.TokenID != tokenID {
		t.Fatalf("step token id = %q, want %q (originating token recorded)", step.TokenID, tokenID)
	}
	if _, err := svc.Approve(ctx, actorA, outcome.ApprovalID); err != nil {
		t.Fatalf("Approve() error = %v", err)
	}
	if !ts.Revoke(tokenID) {
		t.Fatal("Revoke() = false, want true")
	}
	if _, err := svc.Dispatch(ctx, actorA, outcome.StepID); !errors.Is(err, execution.ErrRevalidationFailed) {
		t.Fatalf("Dispatch() after token revoke error = %v, want ErrRevalidationFailed", err)
	}
	if f.sensitive.Calls() != 0 {
		t.Fatalf("calls = %d, want 0", f.sensitive.Calls())
	}
}

// D12 (execution prototype tables): fresh-dir migration creates all tables;
// dropping a prototype table and reopening re-migrates it while preserving
// step data (forward AutoMigrate shape; PocketBase rollback is G2-1 A09).
func TestD12PrototypeSchemaMigrateAndRepair(t *testing.T) {
	ctx := context.Background()
	f := newFakes()
	svc, path := openService(t, f)

	outcome, err := svc.ExecuteTool(ctx, ctxA, execution.Request{
		ToolName: "low_echo", Args: map[string]any{"text": "persist-me"}, IdempotencyKey: "idem-d12",
	})
	if err != nil {
		t.Fatalf("ExecuteTool() error = %v", err)
	}
	if outcome.Status != execution.StatusSucceeded {
		t.Fatalf("status = %q, want succeeded", outcome.Status)
	}
	if err := svc.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open raw: %v", err)
	}
	var tables []string
	rows, err := db.Query("SELECT name FROM sqlite_master WHERE type='table' ORDER BY name")
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan table: %v", err)
		}
		tables = append(tables, name)
	}
	_ = rows.Close()
	for _, want := range []string{"agent_runs_proto", "tool_steps_proto", "pending_approvals_proto", "audit_events_proto"} {
		found := false
		for _, name := range tables {
			if name == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("table %s missing after fresh migrate (have %v)", want, tables)
		}
	}
	// Simulate a lost prototype table; reopen must re-migrate it.
	if _, err := db.Exec("DROP TABLE pending_approvals_proto"); err != nil {
		t.Fatalf("drop approval table: %v", err)
	}
	_ = db.Close()

	reopened := openServiceAt(t, path, f)
	step, err := reopened.GetStep(ctx, "tenant-a", outcome.StepID)
	if err != nil {
		t.Fatalf("GetStep() after repair error = %v (data lost?)", err)
	}
	if step.Status != execution.StatusSucceeded {
		t.Fatalf("step status after repair = %q, want succeeded preserved", step.Status)
	}
	// New sensitive flow works against the re-migrated approval table.
	sens, err := reopened.ExecuteTool(ctx, ctxA, execution.Request{
		ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-d12-after-repair",
	})
	if err != nil {
		t.Fatalf("ExecuteTool() after repair error = %v", err)
	}
	if sens.Status != execution.StatusWaitingApproval {
		t.Fatalf("status after repair = %q, want waiting_approval", sens.Status)
	}
}

// D13 (execution leg): plain token values and the secret sentinel appear in
// no DB bytes, audit detail, or error surface.
func TestD13SecretSweepExecutionStore(t *testing.T) {
	ctx := context.Background()
	ts := execution.NewTokenService()
	plain, _, err := ts.Issue("tenant-a", "owner-a", []string{"tool:execute"}, time.Hour)
	if err != nil {
		t.Fatalf("Issue() error = %v", err)
	}
	tctx, err := ts.Verify(ctx, plain)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	f := newFakes()
	f.deps.Tokens = ts
	svc, path := openService(t, f)

	outcome, err := svc.ExecuteTool(ctx, tctx, execution.Request{
		ToolName: "send_message", Args: sensArgs(), IdempotencyKey: "idem-d13",
	})
	if err != nil {
		t.Fatalf("ExecuteTool() error = %v", err)
	}
	// Error-surface sweep on a rejected request carrying sentinels.
	_, reqErr := svc.ExecuteTool(ctx, tctx, execution.Request{
		ToolName: "low_echo", Args: map[string]any{"text": secretSentinel + " " + plain},
		IdempotencyKey: "idem-d13-req",
	})
	if reqErr == nil {
		t.Fatal("ExecuteTool(sentinel args) error = nil, want rejection")
	}
	for _, surface := range []string{reqErr.Error()} {
		if strings.Contains(surface, secretSentinel) || strings.Contains(surface, plain) {
			t.Fatalf("error surface leaks secret: %q", surface)
		}
	}
	audit, err := svc.AuditEvents(ctx, "tenant-a", outcome.StepID)
	if err != nil {
		t.Fatalf("AuditEvents() error = %v", err)
	}
	for _, ev := range audit {
		if strings.Contains(ev.Detail, secretSentinel) || strings.Contains(ev.Detail, plain) {
			t.Fatalf("audit %s leaks secret material", ev.EventType)
		}
	}
	if _, err := svc.Approve(ctx, actorA, outcome.ApprovalID); err != nil {
		t.Fatalf("Approve() error = %v", err)
	}
	if _, err := svc.Dispatch(ctx, actorA, outcome.StepID); err != nil {
		t.Fatalf("Dispatch() error = %v", err)
	}
	if err := svc.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read db: %v", err)
	}
	if bytes.Contains(data, []byte(secretSentinel)) {
		t.Fatal("secret sentinel found in execution DB file")
	}
	if bytes.Contains(data, []byte(plain)) {
		t.Fatal("plain token found in execution DB file (only its hash/ID may persist)")
	}
}
