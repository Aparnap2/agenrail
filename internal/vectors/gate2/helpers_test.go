package gate2_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/Aparnap2/agenrail/internal/vectors/gate2"
	"github.com/Aparnap2/agenrail/internal/vectors/sqlitevec"
	"github.com/pocketbase/pocketbase"
)

func newExperimentApp(t *testing.T) *pocketbase.PocketBase {
	t.Helper()
	return newExperimentAppWithConfig(t, gate2.DefaultConfig(t.TempDir()))
}

func newExperimentAppWithConfig(t *testing.T, cfg gate2.Config) *pocketbase.PocketBase {
	t.Helper()
	pb, err := gate2.NewApp(cfg)
	if err != nil {
		t.Fatalf("gate2.NewApp() error = %v", err)
	}
	t.Cleanup(func() {
		if err := pb.ClearBootstrap(); err != nil {
			t.Errorf("ClearBootstrap() error = %v", err)
		}
	})
	return pb
}

func mustDataConcurrentDB(t *testing.T, pb *pocketbase.PocketBase) *sql.DB {
	t.Helper()
	db, err := gate2.DataConcurrentDB(pb)
	if err != nil {
		t.Fatalf("gate2.DataConcurrentDB() error = %v", err)
	}
	return db
}

func mustAuxConcurrentDB(t *testing.T, pb *pocketbase.PocketBase) *sql.DB {
	t.Helper()
	db, err := gate2.AuxConcurrentDB(pb)
	if err != nil {
		t.Fatalf("gate2.AuxConcurrentDB() error = %v", err)
	}
	return db
}

func mustDataNonconcurrentDB(t *testing.T, pb *pocketbase.PocketBase) *sql.DB {
	t.Helper()
	db, err := gate2.DataNonconcurrentDB(pb)
	if err != nil {
		t.Fatalf("gate2.DataNonconcurrentDB() error = %v", err)
	}
	return db
}

func mustAuxNonconcurrentDB(t *testing.T, pb *pocketbase.PocketBase) *sql.DB {
	t.Helper()
	db, err := gate2.AuxNonconcurrentDB(pb)
	if err != nil {
		t.Fatalf("gate2.AuxNonconcurrentDB() error = %v", err)
	}
	return db
}

func setupVectorStore(t *testing.T, pb *pocketbase.PocketBase, dimension int) *sqlitevec.Store {
	t.Helper()
	db := mustDataConcurrentDB(t, pb)
	store, err := sqlitevec.NewWithDB(db, dimension)
	if err != nil {
		t.Fatalf("sqlitevec.NewWithDB() error = %v", err)
	}
	return store
}

func requirePragmas(t *testing.T, db interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}) {
	t.Helper()
	ctx := context.Background()
	var foreignKeys int
	if err := db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		t.Fatalf("PRAGMA foreign_keys error = %v", err)
	}
	if foreignKeys != 1 {
		t.Fatalf("foreign_keys = %d, want 1", foreignKeys)
	}
	var journalMode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatalf("PRAGMA journal_mode error = %v", err)
	}
	if journalMode != "wal" {
		t.Fatalf("journal_mode = %q, want wal", journalMode)
	}
	var busyTimeout int
	if err := db.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		t.Fatalf("PRAGMA busy_timeout error = %v", err)
	}
	if busyTimeout != 10000 {
		t.Fatalf("busy_timeout = %d, want 10000", busyTimeout)
	}
	var synchronous int
	if err := db.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&synchronous); err != nil {
		t.Fatalf("PRAGMA synchronous error = %v", err)
	}
	if synchronous != 1 {
		t.Fatalf("synchronous = %d, want 1 (NORMAL)", synchronous)
	}
	var tempStore int
	if err := db.QueryRowContext(ctx, "PRAGMA temp_store").Scan(&tempStore); err != nil {
		t.Fatalf("PRAGMA temp_store error = %v", err)
	}
	if tempStore != 2 {
		t.Fatalf("temp_store = %d, want 2 (MEMORY)", tempStore)
	}
	var cacheSize int
	if err := db.QueryRowContext(ctx, "PRAGMA cache_size").Scan(&cacheSize); err != nil {
		t.Fatalf("PRAGMA cache_size error = %v", err)
	}
	if cacheSize != -32000 {
		t.Fatalf("cache_size = %d, want -32000", cacheSize)
	}
	var journalSizeLimit int
	if err := db.QueryRowContext(ctx, "PRAGMA journal_size_limit").Scan(&journalSizeLimit); err != nil {
		t.Fatalf("PRAGMA journal_size_limit error = %v", err)
	}
	if journalSizeLimit != 200000000 {
		t.Fatalf("journal_size_limit = %d, want 200000000", journalSizeLimit)
	}
}

func rulePtr(rule string) *string {
	return &rule
}
