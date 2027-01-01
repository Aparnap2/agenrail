package app_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/app"
	"github.com/Aparnap2/agenrail/internal/clients"
	"github.com/Aparnap2/agenrail/internal/config"
	"github.com/Aparnap2/agenrail/internal/execution"
	"github.com/Aparnap2/agenrail/internal/vault"
	_ "github.com/glebarez/sqlite"
)

func tamperLedger(t *testing.T, dataDir, query string, args ...any) {
	t.Helper()
	for attempt := 0; attempt < 30; attempt++ {
		db, err := sql.Open("sqlite", "file:"+filepath.Join(dataDir, "ledger.db")+"?_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatalf("tamper open: %v", err)
		}
		_, err = db.Exec(query, args...)
		_ = db.Close()
		if err == nil {
			return
		}
	}
	t.Fatalf("tamper query kept failing: %s", query)
}

// Gate 5 jobs + export/purge: maintenance expires approvals and reconciles
// stuck executions to uncertain; export is sanitized; purge revokes and
// deletes across stores with an audit line.
func TestGate5MaintenanceExportPurge(t *testing.T) {
	ctx := context.Background()
	cfg := config.Config{DataDir: t.TempDir(), ListenAddr: "127.0.0.1:0", LogLevel: "debug"}
	application, err := app.New(cfg, discardLogger())
	if err != nil {
		t.Fatalf("app.New() error = %v", err)
	}
	defer func() { _ = application.Close() }()

	client, err := application.Clients().CreateClient(ctx, "gate5-co", "Gate5 Co", "support-rag", 1_000_000, "USD")
	if err != nil {
		t.Fatalf("CreateClient() error = %v", err)
	}
	for _, to := range []string{clients.StatusBuilding, clients.StatusLive} {
		if _, err := application.Clients().Transition(ctx, client.ID, to); err != nil {
			t.Fatalf("Transition() error = %v", err)
		}
	}
	plainToken, _, err := application.Clients().IssueToken(ctx, client.ID, "gate5", []string{"tools:execute", "tool:send"}, time.Hour)
	if err != nil {
		t.Fatalf("IssueToken() error = %v", err)
	}
	if _, err := application.Vault().Put(ctx, vault.Ref{ClientID: client.ID, Slot: "messaging_api_key", Purpose: "tool-execution"}, []byte("PURGE-SENTINEL-SECRET"), nil); err != nil {
		t.Fatalf("vault.Put() error = %v", err)
	}

	// Sensitive request -> pending approval; backdate expiry; maintenance expires it.
	outcome, err := application.Gateway().ExecuteTool(ctx, plainToken, execution.Request{
		ToolName: "messaging.send", Args: map[string]any{"body": "hi", "to": "x@y.test"}, IdempotencyKey: "gate5-expire-1",
	})
	if err != nil {
		t.Fatalf("ExecuteTool(messaging) error = %v", err)
	}
	if outcome.Status != execution.StatusWaitingApproval {
		t.Fatalf("status = %q, want waiting_approval", outcome.Status)
	}
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)
	tamperLedger(t, cfg.DataDir, "UPDATE pending_approvals_proto SET expires_at = ? WHERE id = ?", past, outcome.ApprovalID)
	tamperLedger(t, cfg.DataDir, "UPDATE tool_steps_proto SET expires_at = ? WHERE id = ?", past, outcome.StepID)
	if err := application.RunMaintenanceOnce(ctx); err != nil {
		t.Fatalf("RunMaintenanceOnce() error = %v", err)
	}
	step, err := application.Gateway().Exec.GetStep(ctx, client.ID, outcome.StepID)
	if err != nil || step.Status != execution.StatusExpired {
		t.Fatalf("step after maintenance = %+v err=%v, want expired", step, err)
	}

	// Stuck executing: tamper a succeeded knowledge step back to executing+old.
	searchOutcome, err := application.Gateway().ExecuteTool(ctx, plainToken, execution.Request{
		ToolName: "knowledge.search", Args: map[string]any{"query": "anything"}, IdempotencyKey: "gate5-stuck-1",
	})
	if err != nil {
		t.Fatalf("ExecuteTool(search) error = %v", err)
	}
	old := time.Now().Add(-2 * time.Hour).UTC().Format("2006-01-02 15:04:05")
	tamperLedger(t, cfg.DataDir, "UPDATE tool_steps_proto SET status='executing', updated_at=? WHERE id=?", old, searchOutcome.StepID)
	if err := application.RunMaintenanceOnce(ctx); err != nil {
		t.Fatalf("RunMaintenanceOnce(stuck) error = %v", err)
	}
	step, err = application.Gateway().Exec.GetStep(ctx, client.ID, searchOutcome.StepID)
	if err != nil || step.Status != execution.StatusUncertain {
		t.Fatalf("stuck step after maintenance = %+v err=%v, want uncertain (no blind retry)", step, err)
	}

	// Export: sanitized (no secret plaintext, no plain token).
	exportJSON, err := application.ExportClient(ctx, client.ID)
	if err != nil {
		t.Fatalf("ExportClient() error = %v", err)
	}
	if !strings.Contains(string(exportJSON), "gate5-co") || !strings.Contains(string(exportJSON), "messaging_api_key") {
		t.Fatalf("export missing expected metadata: %s", exportJSON)
	}
	if strings.Contains(string(exportJSON), "PURGE-SENTINEL-SECRET") || strings.Contains(string(exportJSON), plainToken) {
		t.Fatal("export leaks plaintext secret or token")
	}

	// Purge: revokes, deletes everywhere, audit line survives.
	if err := application.PurgeClient(ctx, client.ID); err != nil {
		t.Fatalf("PurgeClient() error = %v", err)
	}
	if _, err := application.Clients().GetClient(ctx, client.ID); err == nil {
		t.Fatal("client still exists after purge")
	}
	if _, err := application.Clients().Verify(ctx, plainToken); err == nil {
		t.Fatal("token still verifies after purge")
	}
	secrets, _ := application.Vault().List(ctx, client.ID)
	if len(secrets) != 0 {
		t.Fatalf("vault secrets after purge = %v, want empty", secrets)
	}
	if steps, _ := application.Gateway().Exec.ListSteps(ctx, client.ID, "", 10); len(steps) != 0 {
		t.Fatalf("execution steps after purge = %v, want empty", steps)
	}
	auditData, err := os.ReadFile(filepath.Join(cfg.DataDir, "purge-audit.log"))
	if err != nil || !strings.Contains(string(auditData), client.ID) {
		t.Fatalf("purge audit log = %q err=%v, want line with client id", auditData, err)
	}
}
