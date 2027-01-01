package sqlitevec_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Aparnap2/agenrail/internal/vectors/sqlitevec"
)

// D05: crafted tenant filters, known chunk IDs, and identical embeddings
// across tenants can never retrieve another tenant's rows. The tenant
// predicate lives inside the SQL query (parameterized), never in Go
// post-filtering.
func TestD05TenantFilteringAdversarial(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitevec.Open(filepath.Join(t.TempDir(), "vectors.db"), 4)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer func() { _ = store.Close() }()

	// Identical embedding + identical item ID under two tenants.
	emb := []float32{1, 0, 0, 0}
	if err := store.Upsert(ctx, "tenant-a", "shared-item", emb); err != nil {
		t.Fatalf("Upsert tenant-a: %v", err)
	}
	if err := store.Upsert(ctx, "tenant-b", "shared-item", emb); err != nil {
		t.Fatalf("Upsert tenant-b: %v", err)
	}
	if err := store.Upsert(ctx, "tenant-a", "a-only", []float32{0, 1, 0, 0}); err != nil {
		t.Fatalf("Upsert a-only: %v", err)
	}

	// Crafted tenant values must match literally (parameterized), never
	// widen the query.
	crafted := []string{
		"tenant-a' OR '1'='1",
		"tenant-a' OR tenant_id='tenant-b",
		"tenant-%",
		"%",
		"tenant-a\"; DROP TABLE agenrail_vector_embeddings; --",
		"TENANT-A",
		" tenant-a",
		"tenant-a ",
	}
	for _, evil := range crafted {
		matches, err := store.Search(ctx, evil, emb, 10)
		if err != nil {
			t.Fatalf("Search(%q) error = %v", evil, err)
		}
		if len(matches) != 0 {
			t.Fatalf("Search(crafted %q) returned %d matches %+v, want 0 (literal tenant match only)", evil, len(matches), matches)
		}
	}

	// Exact tenant returns only its own rows, even with identical item IDs
	// and embeddings; requesting more k than the tenant owns cannot pull
	// in the other tenant's rows.
	for tenant, wantIDs := range map[string][]string{
		"tenant-a": {"shared-item", "a-only"},
		"tenant-b": {"shared-item"},
	} {
		matches, err := store.Search(ctx, tenant, emb, 100)
		if err != nil {
			t.Fatalf("Search(%s) error = %v", tenant, err)
		}
		if len(matches) != len(wantIDs) {
			t.Fatalf("Search(%s) = %+v, want %d rows", tenant, matches, len(wantIDs))
		}
		for _, m := range matches {
			if m.TenantID != tenant {
				t.Fatalf("Search(%s) leaked tenant %q row %+v", tenant, m.TenantID, m)
			}
		}
	}

	// Cross-tenant delete with a known chunk ID must not remove the other
	// tenant's row (same item_id exists under both tenants).
	if err := store.Delete(ctx, "tenant-b", "shared-item"); err != nil {
		t.Fatalf("Delete(tenant-b) error = %v", err)
	}
	matchesA, err := store.Search(ctx, "tenant-a", emb, 10)
	if err != nil {
		t.Fatalf("Search(tenant-a) after cross delete error = %v", err)
	}
	foundShared := false
	for _, m := range matchesA {
		if m.ItemID == "shared-item" {
			foundShared = true
		}
	}
	if !foundShared {
		t.Fatalf("tenant-a shared-item vanished after tenant-b delete: %+v", matchesA)
	}
	matchesB, err := store.Search(ctx, "tenant-b", emb, 10)
	if err != nil {
		t.Fatalf("Search(tenant-b) after delete error = %v", err)
	}
	if len(matchesB) != 0 {
		t.Fatalf("tenant-b rows after own delete = %+v, want 0", matchesB)
	}

	// Table survived the crafted DROP attempt.
	if err := store.Upsert(ctx, "tenant-a", "post-craft", emb); err != nil {
		t.Fatalf("Upsert after crafted queries error = %v (table damaged?)", err)
	}
}
