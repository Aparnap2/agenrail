package gate2_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/Aparnap2/agenrail/internal/vectors/gate2"
	"github.com/Aparnap2/agenrail/internal/vectors/sqlitevec"
)

func benchVector(id int) []float32 {
	values := make([]float32, 8)
	for bit := 0; bit < 8; bit++ {
		if id&(1<<uint(bit)) != 0 {
			values[bit] = 1
		}
	}
	return values
}

func newBenchStore(b *testing.B, sameDB bool) (*sqlitevec.Store, func()) {
	b.Helper()
	var store *sqlitevec.Store
	var cleanup func()
	if sameDB {
		dir := b.TempDir()
		pb, err := gate2.NewApp(gate2.DefaultConfig(dir))
		if err != nil {
			b.Fatalf("new same-db experiment app: %v", err)
		}
		db, err := gate2.SQLDB(pb.ConcurrentDB())
		if err != nil {
			b.Fatalf("gate2.SQLDB(): %v", err)
		}
		store, err = sqlitevec.NewWithDB(db, 8)
		if err != nil {
			b.Fatalf("sqlitevec.NewWithDB() same-db: %v", err)
		}
		cleanup = func() {
			_ = store.Close()
			_ = pb.ClearBootstrap()
		}
	} else {
		dir := b.TempDir()
		application, err := gate2.NewApp(gate2.DefaultConfig(dir))
		if err != nil {
			b.Fatalf("new separate-db experiment app: %v", err)
		}
		store, err = sqlitevec.Open(filepath.Join(dir, "vectors.db"), 8)
		if err != nil {
			b.Fatalf("sqlitevec.Open() separate-db: %v", err)
		}
		cleanup = func() {
			_ = store.Close()
			_ = application.ClearBootstrap()
		}
	}
	return store, cleanup
}

func preloadBenchStore(b *testing.B, store *sqlitevec.Store, count int) {
	b.Helper()
	ctx := context.Background()
	for i := 1; i <= count; i++ {
		if err := store.Upsert(ctx, "tenant-a", fmt.Sprintf("item-%d", i), benchVector(i)); err != nil {
			b.Fatalf("preload Upsert item-%d: %v", i, err)
		}
	}
}

func BenchmarkA15SameDBRetrieval(b *testing.B) {
	store, cleanup := newBenchStore(b, true)
	defer cleanup()
	preloadBenchStore(b, store, 200)
	query := benchVector(1)
	ctx := context.Background()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		matches, err := store.Search(ctx, "tenant-a", query, 5)
		if err != nil {
			b.Fatalf("Search(): %v", err)
		}
		if len(matches) == 0 || matches[0].ItemID != "item-1" {
			b.Fatalf("unexpected first match %+v", matches)
		}
	}
}

func BenchmarkA15SeparateDBRetrieval(b *testing.B) {
	store, cleanup := newBenchStore(b, false)
	defer cleanup()
	preloadBenchStore(b, store, 200)
	query := benchVector(1)
	ctx := context.Background()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		matches, err := store.Search(ctx, "tenant-a", query, 5)
		if err != nil {
			b.Fatalf("Search(): %v", err)
		}
		if len(matches) == 0 || matches[0].ItemID != "item-1" {
			b.Fatalf("unexpected first match %+v", matches)
		}
	}
}

func BenchmarkA15SameDBIngest(b *testing.B) {
	store, cleanup := newBenchStore(b, true)
	defer cleanup()
	ctx := context.Background()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if err := store.Upsert(ctx, "tenant-a", fmt.Sprintf("item-%d", i), benchVector(i+1)); err != nil {
			b.Fatalf("Upsert item-%d: %v", i, err)
		}
	}
}

func BenchmarkA15SeparateDBIngest(b *testing.B) {
	store, cleanup := newBenchStore(b, false)
	defer cleanup()
	ctx := context.Background()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if err := store.Upsert(ctx, "tenant-a", fmt.Sprintf("item-%d", i), benchVector(i+1)); err != nil {
			b.Fatalf("Upsert item-%d: %v", i, err)
		}
	}
}
