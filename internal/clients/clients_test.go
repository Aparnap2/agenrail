package clients_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/clients"
)

func openClients(t *testing.T) (*clients.Store, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := clients.Open(dir)
	if err != nil {
		t.Fatalf("clients.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, dir
}

func liveClient(t *testing.T, store *clients.Store, slug string) clients.Client {
	t.Helper()
	ctx := context.Background()
	client, err := store.CreateClient(ctx, slug, "Client "+slug, "support-rag", 1_000_000, "USD")
	if err != nil {
		t.Fatalf("CreateClient(%s) error = %v", slug, err)
	}
	for _, to := range []string{clients.StatusBuilding, clients.StatusLive} {
		client, err = store.Transition(ctx, client.ID, to)
		if err != nil {
			t.Fatalf("Transition(%s) error = %v", slug, err)
		}
	}
	return client
}

// CLI/TOK: lifecycle, slug rules, blueprint snapshot immutability.
func TestClientLifecycleAndBlueprintSnapshot(t *testing.T) {
	ctx := context.Background()
	store, _ := openClients(t)

	client, err := store.CreateClient(ctx, "acme-corp", "Acme", "lead-qualification", 5_000_000, "EUR")
	if err != nil {
		t.Fatalf("CreateClient() error = %v", err)
	}
	if client.Status != clients.StatusIntake || client.BlueprintVersion != "v1" {
		t.Fatalf("client = %+v, want intake/v1 snapshot", client)
	}
	if !strings.Contains(client.BlueprintSnapshotJSON, "lead-qualification") || !strings.Contains(client.BlueprintSnapshotJSON, "crm_api_key") {
		t.Fatalf("snapshot missing blueprint content: %s", client.BlueprintSnapshotJSON)
	}
	if _, err := store.CreateClient(ctx, "acme-corp", "Dup", "support-rag", 0, "USD"); !errors.Is(err, clients.ErrSlugTaken) {
		t.Fatalf("duplicate slug error = %v, want ErrSlugTaken", err)
	}
	if _, err := store.CreateClient(ctx, "Bad Slug!", "X", "support-rag", 0, "USD"); err == nil {
		t.Fatal("invalid slug error = nil, want error")
	}
	if _, err := store.CreateClient(ctx, "other-co", "X", "no-such-blueprint", 0, "USD"); !errors.Is(err, clients.ErrUnknownBlueprint) {
		t.Fatalf("unknown blueprint error = %v, want ErrUnknownBlueprint", err)
	}

	// Illegal transition intake -> live directly.
	if _, err := store.Transition(ctx, client.ID, clients.StatusLive); !errors.Is(err, clients.ErrInvalidTransition) {
		t.Fatalf("Transition(intake->live) error = %v, want ErrInvalidTransition", err)
	}
	// Happy path + pause/resume + offboard terminal.
	for _, to := range []string{clients.StatusBuilding, clients.StatusLive, clients.StatusPaused, clients.StatusLive, clients.StatusOffboarded} {
		client, err = store.Transition(ctx, client.ID, to)
		if err != nil {
			t.Fatalf("Transition(->%s) error = %v", to, err)
		}
	}
	if _, err := store.Transition(ctx, client.ID, clients.StatusLive); !errors.Is(err, clients.ErrInvalidTransition) {
		t.Fatalf("Transition(offboarded->live) error = %v, want ErrInvalidTransition", err)
	}
}

// TOK: issuance (hash-only), verify scopes, expiry, revocation, last-used,
// paused client denial.
func TestClientTokensLifecycle(t *testing.T) {
	ctx := context.Background()
	store, dir := openClients(t)
	client := liveClient(t, store, "token-co")

	plain, view, err := store.IssueToken(ctx, client.ID, "primary", []string{"tools:execute"}, time.Hour)
	if err != nil {
		t.Fatalf("IssueToken() error = %v", err)
	}
	if !strings.HasPrefix(plain, "agt_") || view.Prefix != plain[:12] {
		t.Fatalf("plain=%q view=%+v, want agt_ token with prefix view", plain, view)
	}
	tctx, err := store.Verify(ctx, plain)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if tctx.TenantID != client.ID || tctx.TokenID != view.ID {
		t.Fatalf("tenant ctx = %+v, want client %s token %s", tctx, client.ID, view.ID)
	}
	if _, err := store.VerifyScope(ctx, plain, "tools:execute"); err != nil {
		t.Fatalf("VerifyScope(granted) error = %v", err)
	}
	if _, err := store.VerifyScope(ctx, plain, "admin:delete"); err == nil {
		t.Fatal("VerifyScope(wrong) error = nil, want scope error")
	}
	tokens, err := store.ListTokens(ctx, client.ID)
	if err != nil || len(tokens) != 1 || tokens[0].LastUsedAt == nil {
		t.Fatalf("ListTokens after verify = %+v err=%v, want last-used stamped", tokens, err)
	}

	// Hash-only: plaintext absent from DB file.
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, clients.DBFileName))
	if err != nil {
		t.Fatalf("read db: %v", err)
	}
	if bytes.Contains(data, []byte(plain)) {
		t.Fatal("plaintext token found in clients DB file")
	}
	reopened, err := clients.Open(dir)
	if err != nil {
		t.Fatalf("reopen error = %v", err)
	}
	defer func() { _ = reopened.Close() }()

	// Expiry.
	short, _, err := reopened.IssueToken(ctx, client.ID, "short", nil, 20*time.Millisecond)
	if err != nil {
		t.Fatalf("IssueToken(short) error = %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	if _, err := reopened.Verify(ctx, short); err == nil {
		t.Fatal("Verify(expired) error = nil, want error")
	}

	// Revocation takes effect immediately.
	if err := reopened.RevokeToken(ctx, view.ID); err != nil {
		t.Fatalf("RevokeToken() error = %v", err)
	}
	if _, err := reopened.Verify(ctx, plain); err == nil {
		t.Fatal("Verify(revoked) error = nil, want error")
	}
	if _, err := reopened.VerifyTokenID(ctx, view.ID); err == nil {
		t.Fatal("VerifyTokenID(revoked) error = nil, want error")
	}

	// Paused client tokens stop verifying.
	plain2, _, err := reopened.IssueToken(ctx, client.ID, "second", nil, time.Hour)
	if err != nil {
		t.Fatalf("IssueToken(second) error = %v", err)
	}
	if _, err := reopened.Transition(ctx, client.ID, clients.StatusPaused); err != nil {
		t.Fatalf("Transition(paused) error = %v", err)
	}
	if _, err := reopened.Verify(ctx, plain2); !errors.Is(err, clients.ErrClientInactive) {
		t.Fatalf("Verify(paused client) error = %v, want ErrClientInactive", err)
	}
}

// Intake + files: scoped links, use limits, MIME/size rules, cross-client
// file isolation, traversal-safe names.
func TestIntakeLinksAndFiles(t *testing.T) {
	ctx := context.Background()
	store, _ := openClients(t)
	clientA := liveClient(t, store, "inta-co")
	clientB := liveClient(t, store, "intb-co")

	plain, link, err := store.CreateIntakeLink(ctx, clientA.ID, []string{"secret:submit", "file:upload"}, time.Hour, 2)
	if err != nil {
		t.Fatalf("CreateIntakeLink() error = %v", err)
	}
	if link.ClientID != clientA.ID {
		t.Fatalf("link client = %q, want bound client-a %q", link.ClientID, clientA.ID)
	}
	gotClient, scopes, err := store.VerifyIntake(ctx, plain)
	if err != nil || gotClient != clientA.ID || len(scopes) != 2 {
		t.Fatalf("VerifyIntake() = %q %v err=%v, want bound client/scopes", gotClient, scopes, err)
	}
	for i := 0; i < 2; i++ {
		if _, _, err := store.ConsumeIntake(ctx, plain); err != nil {
			t.Fatalf("ConsumeIntake(%d) error = %v", i, err)
		}
	}
	if _, _, err := store.ConsumeIntake(ctx, plain); !errors.Is(err, clients.ErrIntakeExhausted) {
		t.Fatalf("ConsumeIntake(over limit) error = %v, want ErrIntakeExhausted", err)
	}
	revokedLink, _, err := store.CreateIntakeLink(ctx, clientA.ID, nil, time.Hour, 5)
	if err != nil {
		t.Fatalf("CreateIntakeLink(revoke target) error = %v", err)
	}
	links, _ := store.ListIntakeLinks(ctx, clientA.ID)
	for _, l := range links {
		if l.MaxUses == 5 {
			if err := store.RevokeIntake(ctx, l.ID); err != nil {
				t.Fatalf("RevokeIntake() error = %v", err)
			}
		}
	}
	if _, _, err := store.VerifyIntake(ctx, revokedLink); !errors.Is(err, clients.ErrIntakeRevoked) {
		t.Fatalf("VerifyIntake(revoked) error = %v, want ErrIntakeRevoked", err)
	}

	// Files: owner read/write, cross-client denial, traversal-name sanitize.
	file, err := store.WriteFile(ctx, clientA.ID, "../../etc/passwd-notes.txt", "document", []byte("hello intake"))
	if err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if file.Name != "passwd-notes.txt" {
		t.Fatalf("sanitized name = %q, want passwd-notes.txt (no traversal)", file.Name)
	}
	content, _, err := store.ReadFile(ctx, clientA.ID, file.ID)
	if err != nil || string(content) != "hello intake" {
		t.Fatalf("ReadFile(owner) = %q err=%v", content, err)
	}
	if _, _, err := store.ReadFile(ctx, clientB.ID, file.ID); !errors.Is(err, clients.ErrNotFound) {
		t.Fatalf("ReadFile(cross-client) error = %v, want ErrNotFound", err)
	}
	if err := store.DeleteFile(ctx, clientB.ID, file.ID); !errors.Is(err, clients.ErrNotFound) {
		t.Fatalf("DeleteFile(cross-client) error = %v, want ErrNotFound", err)
	}
	if _, err := store.WriteFile(ctx, clientA.ID, "evil.exe", "document", []byte{0x7f, 'E', 'L', 'F', 0x02}); !errors.Is(err, clients.ErrUnsupportedFile) {
		t.Fatalf("WriteFile(binary) error = %v, want ErrUnsupportedFile", err)
	}
	big := bytes.Repeat([]byte("x"), clients.MaxFileBytes+1)
	if _, err := store.WriteFile(ctx, clientA.ID, "big.txt", "document", big); !errors.Is(err, clients.ErrFileTooLarge) {
		t.Fatalf("WriteFile(oversize) error = %v, want ErrFileTooLarge", err)
	}
	if err := store.DeleteFile(ctx, clientA.ID, file.ID); err != nil {
		t.Fatalf("DeleteFile(owner) error = %v", err)
	}
	if _, _, err := store.ReadFile(ctx, clientA.ID, file.ID); !errors.Is(err, clients.ErrNotFound) {
		t.Fatalf("ReadFile(deleted) error = %v, want ErrNotFound", err)
	}
}
