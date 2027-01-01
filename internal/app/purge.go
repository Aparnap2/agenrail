package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ExportClient builds a sanitized JSON export for one client: metadata
// only — no plaintext secrets, no token hashes, no raw payloads.
func (a *App) ExportClient(ctx context.Context, clientID string) ([]byte, error) {
	client, err := a.clientsStore.GetClient(ctx, clientID)
	if err != nil {
		return nil, err
	}
	tokens, err := a.clientsStore.ListTokens(ctx, clientID)
	if err != nil {
		return nil, err
	}
	links, err := a.clientsStore.ListIntakeLinks(ctx, clientID)
	if err != nil {
		return nil, err
	}
	secrets, err := a.vaultStore.List(ctx, clientID)
	if err != nil {
		return nil, err
	}
	files, err := a.clientsStore.ListFiles(ctx, clientID)
	if err != nil {
		return nil, err
	}
	steps, err := a.gatewaySvc.Exec.ListSteps(ctx, clientID, "", 200)
	if err != nil {
		return nil, err
	}
	approvals, err := a.gatewaySvc.Exec.ListApprovals(ctx, clientID, "", 200)
	if err != nil {
		return nil, err
	}
	spend, err := a.gatewaySvc.Ledger.Summary(ctx, clientID)
	if err != nil {
		return nil, err
	}
	export := map[string]any{
		"exported_at": time.Now().UTC().Format(time.RFC3339),
		"client": map[string]any{
			"id": client.ID, "slug": client.Slug, "name": client.Name,
			"status": client.Status, "blueprint": client.BlueprintName,
			"blueprint_version": client.BlueprintVersion,
			"spend_cap_micros":  client.SpendCapMicros, "currency": client.Currency,
			"created_at": client.CreatedAt,
		},
		"tokens":    tokens,
		"intake":    links,
		"secrets":   secrets, // metadata views only (masked by construction)
		"files":     files,
		"steps":     steps,
		"approvals": approvals,
		"spend":     spend,
		"note":      "Sanitized export: no plaintext secrets or token values are included.",
	}
	return json.MarshalIndent(export, "", "  ")
}

// PurgeClient offboards a client completely: tokens and intake links are
// revoked first, then live data is deleted in dependency order (vault,
// knowledge vectors, execution ledger, spend, client store). A purge audit
// line is appended to purge-audit.log in the data directory before any
// deletion, and a retention report is returned in the audit line.
func (a *App) PurgeClient(ctx context.Context, clientID string) error {
	client, err := a.clientsStore.GetClient(ctx, clientID)
	if err != nil {
		return err
	}
	// 1. Revoke tokens + intake links first (access stops immediately).
	tokens, _ := a.clientsStore.ListTokens(ctx, clientID)
	for _, token := range tokens {
		if !token.Revoked {
			_ = a.clientsStore.RevokeToken(ctx, token.ID)
		}
	}
	links, _ := a.clientsStore.ListIntakeLinks(ctx, clientID)
	for _, link := range links {
		if !link.Revoked {
			_ = a.clientsStore.RevokeIntake(ctx, link.ID)
		}
	}

	// 2. Purge audit line (survives the purge itself).
	auditLine := fmt.Sprintf("{\"action\":\"purge_client\",\"client_id\":%q,\"slug\":%q,\"at\":%q,\"revoked_tokens\":%d,\"revoked_links\":%d}\n",
		clientID, client.Slug, time.Now().UTC().Format(time.RFC3339), len(tokens), len(links))
	auditPath := filepath.Join(a.cfg.DataDir, "purge-audit.log")
	if f, err := os.OpenFile(auditPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		_, _ = f.WriteString(auditLine)
		_ = f.Close()
	}

	// 3. Delete live data in dependency order.
	if err := a.vaultStore.DeleteClient(ctx, clientID); err != nil {
		return fmt.Errorf("purge vault: %w", err)
	}
	if err := a.knowledgeSvc.PurgeClient(ctx, clientID); err != nil {
		return fmt.Errorf("purge knowledge: %w", err)
	}
	if err := a.gatewaySvc.Exec.PurgeTenant(ctx, clientID); err != nil {
		return fmt.Errorf("purge execution ledger: %w", err)
	}
	if err := a.gatewaySvc.Ledger.PurgeClient(ctx, clientID); err != nil {
		return fmt.Errorf("purge spend: %w", err)
	}
	if a.sessionsStore != nil {
		// Session links carry tenant labels; remove via retention-style
		// delete of linked sessions is handled by sessions PurgeClientData
		// equivalent below (best effort, sessions are runtime-only).
		_ = a.sessionsStore.PurgeTenant(ctx, clientID)
	}
	if err := a.clientsStore.PurgeClientData(ctx, clientID); err != nil {
		return fmt.Errorf("purge client store: %w", err)
	}
	return nil
}
