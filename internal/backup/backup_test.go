package backup_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Aparnap2/agenrail/internal/backup"
	"github.com/Aparnap2/agenrail/internal/vault"
)

// Slice 10: consistent snapshot excludes key files; restore verifies
// checksums + master key; corrupt backup refused.
func TestBackupRestoreWithKeyVerification(t *testing.T) {
	ctx := context.Background()
	srcDir := t.TempDir()

	// Seed a real vault + a stray DB + files tree + key files that must be excluded.
	vaultStore, err := vault.Open(srcDir, "")
	if err != nil {
		t.Fatalf("vault.Open() error = %v", err)
	}
	keyBytes, err := os.ReadFile(filepath.Join(srcDir, vault.MasterKeyFileName))
	if err != nil {
		t.Fatalf("read master key: %v", err)
	}
	if _, err := vaultStore.Put(ctx, vault.Ref{ClientID: "client-a", Slot: "api_key", Purpose: "tool-execution"}, []byte("backup-secret"), nil); err != nil {
		t.Fatalf("vault.Put() error = %v", err)
	}
	if err := vaultStore.Close(); err != nil {
		t.Fatalf("vault Close() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, ".owner-token"), []byte("own_deadbeef\n"), 0o600); err != nil {
		t.Fatalf("write owner token: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(srcDir, "files", "client-a"), 0o755); err != nil {
		t.Fatalf("mkdir files: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "files", "client-a", "doc.txt"), []byte("document body"), 0o644); err != nil {
		t.Fatalf("write doc: %v", err)
	}

	manager := backup.New(srcDir)
	destDir := filepath.Join(t.TempDir(), "backup-out")
	manifest, err := manager.Backup(destDir)
	if err != nil {
		t.Fatalf("Backup() error = %v", err)
	}
	if !manifest.KeyRequired || len(manifest.Files) == 0 {
		t.Fatalf("manifest = %+v, want files + key_required", manifest)
	}
	if _, err := os.Stat(filepath.Join(destDir, vault.MasterKeyFileName)); !os.IsNotExist(err) {
		t.Fatalf("master key leaked into backup (stat err=%v), want excluded", err)
	}
	if _, err := os.Stat(filepath.Join(destDir, ".owner-token")); !os.IsNotExist(err) {
		t.Fatalf("owner token leaked into backup (stat err=%v), want excluded", err)
	}

	// Restore with the correct env key: canary verifies, secret readable.
	targetDir := filepath.Join(t.TempDir(), "restored")
	if err := manager.Restore(destDir, targetDir, strings.TrimSpace(string(keyBytes))); err != nil {
		t.Fatalf("Restore(correct key) error = %v", err)
	}
	restoredVault, err := vault.Open(targetDir, strings.TrimSpace(string(keyBytes)))
	if err != nil {
		t.Fatalf("vault.Open(restored) error = %v", err)
	}
	plain, _, err := restoredVault.Get(ctx, vault.Ref{ClientID: "client-a", Slot: "api_key", Purpose: "tool-execution"})
	if err != nil || string(plain) != "backup-secret" {
		t.Fatalf("restored secret = %q err=%v", plain, err)
	}
	_ = restoredVault.Close()
	if data, err := os.ReadFile(filepath.Join(targetDir, "files", "client-a", "doc.txt")); err != nil || string(data) != "document body" {
		t.Fatalf("restored file = %q err=%v", data, err)
	}

	// Restore with wrong key: canary verification fails.
	wrongTarget := filepath.Join(t.TempDir(), "restored-wrong")
	wrongKey := strings.Repeat("cd", 32)
	if err := manager.Restore(destDir, wrongTarget, wrongKey); err == nil {
		t.Fatal("Restore(wrong key) error = nil, want canary failure")
	}

	// Restore without key: files land but no key verification (operator
	// must supply .master.key separately before first boot).
	noKeyTarget := filepath.Join(t.TempDir(), "restored-nokey")
	if err := manager.Restore(destDir, noKeyTarget, ""); err != nil {
		t.Fatalf("Restore(no key) error = %v", err)
	}
	if _, err := vault.Open(noKeyTarget, ""); err == nil {
		t.Fatal("vault.Open(restored without key) error = nil, want missing-key failure (not silent generation)")
	}
}

func TestBackupCorruptAndZip(t *testing.T) {
	srcDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(srcDir, "clients.db"), []byte("not sqlite garbage"), 0o644); err != nil {
		t.Fatalf("seed file: %v", err)
	}
	// Non-SQLite file should fail VACUUM loudly rather than silently skip the store.
	manager := backup.New(srcDir)
	destDir := filepath.Join(t.TempDir(), "backup-corrupt-src")
	if _, err := manager.Backup(destDir); err == nil {
		t.Fatal("Backup(corrupt sqlite) error = nil, want failure")
	}

	// Zip path with a valid (empty-ish) source: no DBs present -> manifest only + files.
	emptySrc := t.TempDir()
	if err := os.MkdirAll(filepath.Join(emptySrc, "files"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(emptySrc, "files", "a.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	zipPath := filepath.Join(t.TempDir(), "backup.zip")
	manifest, err := backup.New(emptySrc).BackupZip(zipPath)
	if err != nil {
		t.Fatalf("BackupZip() error = %v", err)
	}
	if manifest == nil {
		t.Fatal("BackupZip manifest = nil")
	}
	info, err := os.Stat(zipPath)
	if err != nil || info.Size() == 0 {
		t.Fatalf("zip stat = %v err=%v, want non-empty archive", info, err)
	}

	// Restore into non-empty target refused.
	target := filepath.Join(t.TempDir(), "occupied")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatalf("mkdir target: %v", err)
	}
	if err := os.WriteFile(filepath.Join(target, "existing.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write existing: %v", err)
	}
	backupDir := filepath.Join(t.TempDir(), "backup2")
	if _, err := backup.New(emptySrc).Backup(backupDir); err != nil {
		t.Fatalf("Backup() error = %v", err)
	}
	if err := backup.New(emptySrc).Restore(backupDir, target, ""); err == nil {
		t.Fatal("Restore(non-empty target) error = nil, want refusal")
	}
	// Corrupt a backed-up file: checksum verification must refuse.
	if err := os.WriteFile(filepath.Join(backupDir, "files", "a.txt"), []byte("tampered"), 0o644); err != nil {
		t.Fatalf("tamper: %v", err)
	}
	cleanTarget := filepath.Join(t.TempDir(), "clean-target")
	if err := backup.New(emptySrc).Restore(backupDir, cleanTarget, ""); err == nil {
		t.Fatal("Restore(corrupt backup) error = nil, want checksum refusal")
	}
}
