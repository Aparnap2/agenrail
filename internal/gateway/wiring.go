package gateway

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/Aparnap2/agenrail/internal/clients"
	"github.com/Aparnap2/agenrail/internal/execution"
	"github.com/Aparnap2/agenrail/internal/vault"
)

// NewService builds the production gateway: spend ledger, policy engine,
// secret/budget adapters, and the shared execution service on ledger.db.
func NewService(dataDir string, vaultStore *vault.Store, clientsStore *clients.Store, registry *Registry) (*Service, error) {
	if vaultStore == nil || clientsStore == nil || registry == nil {
		return nil, fmt.Errorf("gateway: vault, clients and registry are required")
	}
	ledger, err := OpenSpendLedger(dataDir, func(ctx context.Context, clientID string) (int64, string, error) {
		client, err := clientsStore.GetClient(ctx, clientID)
		if err != nil {
			return 0, "", err
		}
		return client.SpendCapMicros, client.Currency, nil
	})
	if err != nil {
		return nil, err
	}
	policy := NewPolicyEngine(registry, clientsStore, ledger)
	execSvc, err := execution.Open(filepath.Join(dataDir, "ledger.db"), execution.Deps{
		Registry:   registry,
		Policy:     policy,
		Secrets:    NewSecretAdapter(vaultStore),
		Budgets:    NewBudgetAdapter(ledger, registry),
		Connectors: registry.Connectors(),
		Tokens:     clientsStore,
	})
	if err != nil {
		_ = ledger.Close()
		return nil, err
	}
	return &Service{
		Exec:     execSvc,
		Registry: registry,
		Policy:   policy,
		Ledger:   ledger,
		Clients:  clientsStore,
		Vault:    vaultStore,
	}, nil
}

// Close releases execution + ledger stores (vault/clients are app-owned).
func (s *Service) Close() error {
	if s == nil {
		return nil
	}
	var firstErr error
	if s.Exec != nil {
		firstErr = s.Exec.Close()
	}
	if s.Ledger != nil {
		if err := s.Ledger.Close(); err == nil {
			firstErr = err
		}
	}
	return firstErr
}
