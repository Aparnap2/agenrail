package gate2_test

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Aparnap2/agenrail/internal/vectors/gate2"
	"github.com/Aparnap2/agenrail/internal/vectors/sqlitevec"
)

func migrationAppliedCount(t *testing.T, pb *pocketbase.PocketBase, file string) int {
	t.Helper()
	ctx := context.Background()
	var count int
	if err := mustDataConcurrentDB(t, pb).QueryRowContext(ctx,
		`SELECT COUNT(*) FROM _migrations WHERE file = ? AND applied IS NOT NULL`,
		file,
	).Scan(&count); err != nil {
		t.Fatalf("count applied migration %s: %v", file, err)
	}
	return count
}

func agenrailMetaTableExists(t *testing.T, pb *pocketbase.PocketBase) bool {
	t.Helper()
	var count int
	ctx := context.Background()
	if err := mustDataConcurrentDB(t, pb).QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='agenrail_meta'`,
	).Scan(&count); err != nil {
		t.Fatalf("query sqlite_master: %v", err)
	}
	return count != 0
}

func TestA07RestartReopenPreservesVectorAndPocketBaseData(t *testing.T) {
	dir := t.TempDir()
	cfg := gate2.DefaultConfig(dir)
	pb, err := gate2.NewApp(cfg)
	if err != nil {
		t.Fatalf("gate2.NewApp() error = %v", err)
	}
	t.Cleanup(func() {
		if err := pb.ClearBootstrap(); err != nil {
			t.Errorf("ClearBootstrap() error = %v", err)
		}
	})

	ctx := context.Background()
	db := mustDataConcurrentDB(t, pb)
	store, err := sqlitevec.NewWithDB(db, 2)
	if err != nil {
		t.Fatalf("sqlitevec.NewWithDB() error = %v", err)
	}
	if err := store.Upsert(ctx, "tenant-a", "a-1", []float32{1, 0}); err != nil {
		t.Fatalf("Upsert(): %v", err)
	}
	if _, err := pb.DB().NewQuery(`INSERT INTO agenrail_meta ([[key]], [[value]]) VALUES ({:key}, {:value})`).
		Bind(map[string]any{"key": "a07", "value": "present"}).Execute(); err != nil {
		t.Fatalf("insert agenrail_meta: %v", err)
	}

	if err := pb.ClearBootstrap(); err != nil {
		t.Fatalf("ClearBootstrap() error = %v", err)
	}

	pb2, err := gate2.NewApp(cfg)
	if err != nil {
		t.Fatalf("reopen gate2.NewApp() error = %v", err)
	}
	t.Cleanup(func() {
		if err := pb2.ClearBootstrap(); err != nil {
			t.Errorf("ClearBootstrap() error = %v", err)
		}
	})

	db2 := mustDataConcurrentDB(t, pb2)
	store2, err := sqlitevec.NewWithDB(db2, 2)
	if err != nil {
		t.Fatalf("sqlitevec.NewWithDB() after reopen: %v", err)
	}
	matches, err := store2.Search(ctx, "tenant-a", []float32{1, 0}, 1)
	if err != nil {
		t.Fatalf("search after reopen: %v", err)
	}
	if len(matches) != 1 || matches[0].ItemID != "a-1" || matches[0].TenantID != "tenant-a" {
		t.Fatalf("matches after reopen = %+v, want a-1 in tenant-a", matches)
	}

	var value string
	if err := pb2.DB().NewQuery(`SELECT [[value]] FROM agenrail_meta WHERE [[key]] = {:key}`).
		Bind(map[string]any{"key": "a07"}).Row(&value); err != nil {
		t.Fatalf("query persisted meta: %v", err)
	}
	if value != "present" {
		t.Fatalf("persisted meta value = %q, want present", value)
	}
	if got := migrationAppliedCount(t, pb2, "1767225600_create_agenrail_meta.go"); got != 1 {
		t.Fatalf("applied count for initial migration after restart = %d, want 1", got)
	}
}

func TestA08BackupRestoreIntoFreshDataDir(t *testing.T) {
	dir := t.TempDir()
	cfg := gate2.DefaultConfig(dir)
	pb, err := gate2.NewApp(cfg)
	if err != nil {
		t.Fatalf("gate2.NewApp() error = %v", err)
	}
	t.Cleanup(func() {
		if err := pb.ClearBootstrap(); err != nil {
			t.Errorf("ClearBootstrap() error = %v", err)
		}
	})

	ctx := context.Background()

	coll := core.NewBaseCollection("a08_notes")
	coll.ListRule = rulePtr("")
	coll.ViewRule = rulePtr("")
	coll.Fields.Add(&core.TextField{Name: "body"})
	if err := pb.Save(coll); err != nil {
		t.Fatalf("save collection: %v", err)
	}
	record := core.NewRecord(coll)
	record.Set("body", "hello")
	if err := pb.Save(record); err != nil {
		t.Fatalf("save record: %v", err)
	}
	recordID := record.Id

	db := mustDataConcurrentDB(t, pb)
	store, err := sqlitevec.NewWithDB(db, 2)
	if err != nil {
		t.Fatalf("sqlitevec.NewWithDB() error = %v", err)
	}
	if err := store.Upsert(ctx, "tenant-a", "a-1", []float32{1, 0}); err != nil {
		t.Fatalf("Upsert(): %v", err)
	}

	if err := pb.CreateBackup(ctx, "a08-backup.zip"); err != nil {
		t.Fatalf("CreateBackup() error = %v", err)
	}
	backupPath := filepath.Join(dir, "backups", "a08-backup.zip")
	if _, err := os.Stat(backupPath); err != nil {
		t.Fatalf("backup zip not found: %v", err)
	}

	if err := pb.ClearBootstrap(); err != nil {
		t.Fatalf("ClearBootstrap() error = %v", err)
	}

	restoredDir := t.TempDir()
	if err := extractBackupZip(t, backupPath, restoredDir); err != nil {
		t.Fatalf("extractBackupZip() error = %v", err)
	}
	for _, name := range []string{"data.db", "auxiliary.db"} {
		if _, err := os.Stat(filepath.Join(restoredDir, name)); err != nil {
			t.Fatalf("restored %s missing: %v", name, err)
		}
	}

	pb2, err := gate2.NewApp(gate2.DefaultConfig(restoredDir))
	if err != nil {
		t.Fatalf("gate2.NewApp() on restored dir error = %v", err)
	}
	t.Cleanup(func() {
		if err := pb2.ClearBootstrap(); err != nil {
			t.Errorf("ClearBootstrap() error = %v", err)
		}
	})

	collection, err := pb2.FindCollectionByNameOrId("a08_notes")
	if err != nil || collection == nil {
		t.Fatalf("collection a08_notes missing in restored backup (err=%v, collection=%v)", err, collection)
	}
	restoredRecord, err := pb2.FindRecordById("a08_notes", recordID)
	if err != nil {
		t.Fatalf("restored record %s missing: %v", recordID, err)
	}
	if got := restoredRecord.GetString("body"); got != "hello" {
		t.Fatalf("restored record body = %q, want hello", got)
	}
	db2 := mustDataConcurrentDB(t, pb2)
	store2, err := sqlitevec.NewWithDB(db2, 2)
	if err != nil {
		t.Fatalf("sqlitevec.NewWithDB() on restored db error = %v", err)
	}
	matches, err := store2.Search(ctx, "tenant-a", []float32{1, 0}, 1)
	if err != nil {
		t.Fatalf("search restored vector: %v", err)
	}
	if len(matches) != 1 || matches[0].ItemID != "a-1" {
		t.Fatalf("restored vector matches = %+v, want a-1", matches)
	}
	contextCheck := context.Background()
	var integrity string
	if err := db2.QueryRowContext(contextCheck, `PRAGMA integrity_check`).Scan(&integrity); err != nil {
		t.Fatalf("restored data.db integrity_check: %v", err)
	}
	if integrity != "ok" {
		t.Fatalf("restored data.db integrity_check = %q, want ok", integrity)
	}
	if err := mustAuxConcurrentDB(t, pb2).QueryRowContext(contextCheck, `PRAGMA integrity_check`).Scan(&integrity); err != nil {
		t.Fatalf("restored auxiliary.db integrity_check: %v", err)
	}
	if integrity != "ok" {
		t.Fatalf("restored auxiliary.db integrity_check = %q, want ok", integrity)
	}
}

func extractBackupZip(t *testing.T, zipPath, dest string) error {
	t.Helper()
	file, err := os.Open(zipPath)
	if err != nil {
		return err
	}
	defer file.Close()
	reader, err := zip.NewReader(file, int64(fileSize(t, file)))
	if err != nil {
		return err
	}
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		target := filepath.Join(dest, filepath.FromSlash(entry.Name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := entry.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = rc.Close()
			return err
		}
		if _, err := io.Copy(out, rc); err != nil {
			_ = out.Close()
			_ = rc.Close()
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
		if err := rc.Close(); err != nil {
			return err
		}
	}
	return nil
}

func fileSize(t *testing.T, file *os.File) int64 {
	t.Helper()
	info, err := file.Stat()
	if err != nil {
		t.Fatalf("stat zip: %v", err)
	}
	return info.Size()
}

func TestA09MigrationRollbackReapplyWithVectorData(t *testing.T) {
	pb := newExperimentApp(t)
	ctx := context.Background()

	db := mustDataConcurrentDB(t, pb)
	store, err := sqlitevec.NewWithDB(db, 2)
	if err != nil {
		t.Fatalf("sqlitevec.NewWithDB() error = %v", err)
	}
	if err := store.Upsert(ctx, "tenant-a", "a-1", []float32{1, 0}); err != nil {
		t.Fatalf("Upsert(): %v", err)
	}

	runner := core.NewMigrationsRunner(pb, core.AppMigrations)
	reverted, err := runner.Down(1)
	if err != nil {
		t.Fatalf("Down(1) error = %v", err)
	}
	if len(reverted) != 1 || reverted[0] != "1767225600_create_agenrail_meta.go" {
		t.Fatalf("reverted = %v, want [1767225600_create_agenrail_meta.go]", reverted)
	}
	if agenrailMetaTableExists(t, pb) {
		t.Fatal("agenrail_meta still exists after migration rollback")
	}
	matches, err := store.Search(ctx, "tenant-a", []float32{1, 0}, 1)
	if err != nil {
		t.Fatalf("search after rollback: %v", err)
	}
	if len(matches) != 1 || matches[0].ItemID != "a-1" {
		t.Fatalf("vector data lost after rollback: %+v", matches)
	}

	applied, err := runner.Up()
	if err != nil {
		t.Fatalf("Up() error = %v", err)
	}
	if len(applied) != 1 || applied[0] != "1767225600_create_agenrail_meta.go" {
		t.Fatalf("applied = %v, want the initial migration", applied)
	}
	if !agenrailMetaTableExists(t, pb) {
		t.Fatal("agenrail_meta missing after reapply")
	}
	matches, err = store.Search(ctx, "tenant-a", []float32{1, 0}, 1)
	if err != nil {
		t.Fatalf("search after reapply: %v", err)
	}
	if len(matches) != 1 || matches[0].ItemID != "a-1" {
		t.Fatalf("vector data missing after reapply: %+v", matches)
	}
	var integrity string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil {
		t.Fatalf("integrity_check after reapply: %v", err)
	}
	if integrity != "ok" {
		t.Fatalf("integrity_check after reapply = %q, want ok", integrity)
	}
}
