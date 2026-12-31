package sqlitevec_test

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/Aparnap2/agenrail/internal/vectors"
	"github.com/Aparnap2/agenrail/internal/vectors/sqlitevec"
)

func TestStoreUpsertSearchDeleteAndTenantIsolation(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "vectors.db")
	store, err := sqlitevec.Open(path, 3)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer func() {
		if err := store.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	}()

	if err := store.Upsert(ctx, "tenant-a", "a-1", []float32{1, 0, 0}); err != nil {
		t.Fatalf("Upsert tenant-a/a-1: %v", err)
	}
	if err := store.Upsert(ctx, "tenant-b", "b-1", []float32{1, 0, 0}); err != nil {
		t.Fatalf("Upsert tenant-b/b-1: %v", err)
	}
	if err := store.Upsert(ctx, "tenant-a", "a-2", []float32{0, 1, 0}); err != nil {
		t.Fatalf("Upsert tenant-a/a-2: %v", err)
	}

	// Replacing an existing item must not create a duplicate row.
	if err := store.Upsert(ctx, "tenant-a", "a-2", []float32{0, 0, 1}); err != nil {
		t.Fatalf("Upsert replacement: %v", err)
	}

	matches, err := store.Search(ctx, "tenant-a", []float32{1, 0, 0}, 10)
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("Search() returned %d matches, want 2: %+v", len(matches), matches)
	}
	if matches[0].ItemID != "a-1" || matches[0].TenantID != "tenant-a" {
		t.Fatalf("first match = %+v, want tenant-a/a-1", matches[0])
	}
	if math.Abs(matches[0].Distance) > 1e-6 {
		t.Fatalf("first distance = %v, want 0", matches[0].Distance)
	}
	if matches[1].ItemID != "a-2" || matches[1].TenantID != "tenant-a" {
		t.Fatalf("second match = %+v, want tenant-a/a-2", matches[1])
	}
	// a-2 was replaced with [0,0,1], so distance from [1,0,0] is sqrt(2).
	if math.Abs(matches[1].Distance-math.Sqrt2) > 1e-5 {
		t.Fatalf("second distance = %v, want %v", matches[1].Distance, math.Sqrt2)
	}

	tenantB, err := store.Search(ctx, "tenant-b", []float32{1, 0, 0}, 10)
	if err != nil {
		t.Fatalf("Search tenant-b error = %v", err)
	}
	if len(tenantB) != 1 || tenantB[0].ItemID != "b-1" || tenantB[0].TenantID != "tenant-b" {
		t.Fatalf("tenant-b matches = %+v, want only b-1", tenantB)
	}

	if err := store.Delete(ctx, "tenant-a", "a-1"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if err := store.Delete(ctx, "tenant-a", "does-not-exist"); err != nil {
		t.Fatalf("Delete() absent error = %v", err)
	}
	afterDelete, err := store.Search(ctx, "tenant-a", []float32{1, 0, 0}, 10)
	if err != nil {
		t.Fatalf("Search after delete error = %v", err)
	}
	if len(afterDelete) != 1 || afterDelete[0].ItemID != "a-2" {
		t.Fatalf("after delete matches = %+v, want only a-2", afterDelete)
	}
}

func TestStoreValidation(t *testing.T) {
	ctx := context.Background()
	store, err := sqlitevec.Open(filepath.Join(t.TempDir(), "vectors.db"), 3)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer store.Close()

	if err := store.Upsert(ctx, "", "item", []float32{1, 0, 0}); err == nil {
		t.Error("Upsert empty tenant error = nil, want error")
	}
	if err := store.Upsert(ctx, "tenant", "", []float32{1, 0, 0}); err == nil {
		t.Error("Upsert empty item error = nil, want error")
	}
	if err := store.Upsert(ctx, "tenant", "item", []float32{1, 0}); err == nil {
		t.Error("Upsert wrong dimension error = nil, want error")
	}
	if err := store.Upsert(ctx, "tenant", "item", []float32{1, float32(math.NaN()), 0}); err == nil {
		t.Error("Upsert NaN error = nil, want error")
	}
	if _, err := store.Search(ctx, "", []float32{1, 0, 0}, 1); err == nil {
		t.Error("Search empty tenant error = nil, want error")
	}
	if _, err := store.Search(ctx, "tenant", []float32{1, 0, 0}, 0); err == nil {
		t.Error("Search k=0 error = nil, want error")
	}
}

func TestA13OpenSpecialCharacterPath(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "a b #1?q% 数据")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	path := filepath.Join(dir, "vectors #?.db")

	store, err := sqlitevec.Open(path, 2)
	if err != nil {
		t.Fatalf("Open(%q) error = %v", path, err)
	}
	defer store.Close()

	if err := store.Upsert(ctx, "tenant", "item", []float32{1, 0}); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	matches, err := store.Search(ctx, "tenant", []float32{1, 0}, 1)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(matches) != 1 || matches[0].ItemID != "item" {
		t.Fatalf("matches = %+v, want item", matches)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database file was not created at the literal path %q: %v", path, err)
	}
	// Ensure the pragma query was not interpreted as part of the filename.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, entry := range entries {
		if entry.Name() != filepath.Base(path) &&
			entry.Name() != filepath.Base(path)+"-wal" &&
			entry.Name() != filepath.Base(path)+"-shm" {
			t.Errorf("unexpected file %q in database directory", entry.Name())
		}
	}
}

var _ vectors.VectorStore = (*sqlitevec.Store)(nil)

func TestA13OpenRelativeSpecialCharacterPath(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Chdir(dir)

	rel := filepath.Join("rel dir #1", "100% ?", "vectors.db")
	if err := os.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	store, err := sqlitevec.Open(rel, 2)
	if err != nil {
		t.Fatalf("Open(%q) error = %v", rel, err)
	}
	defer store.Close()

	if err := store.Upsert(ctx, "tenant", "item", []float32{1, 0}); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	matches, err := store.Search(ctx, "tenant", []float32{1, 0}, 1)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(matches) != 1 || matches[0].ItemID != "item" {
		t.Fatalf("matches = %+v, want item", matches)
	}
	if _, err := os.Stat(rel); err != nil {
		t.Fatalf("database file not created at relative path %q: %v", rel, err)
	}
}
