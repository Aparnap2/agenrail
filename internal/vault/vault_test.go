package vault_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/vault"
	_ "github.com/glebarez/sqlite"
)

var refA = vault.Ref{ClientID: "client-a", Slot: "provider_key", Purpose: "connector:send"}

func openVault(t *testing.T, dir, envKey string) *vault.Store {
	t.Helper()
	store, err := vault.Open(dir, envKey)
	if err != nil {
		t.Fatalf("vault.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func tamperRow(t *testing.T, dir, column string, value []byte) {
	t.Helper()
	for attempt := 0; attempt < 30; attempt++ {
		db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, vault.DBFileName)+"?_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatalf("tamper open: %v", err)
		}
		_, err = db.Exec("UPDATE vault_secrets SET "+column+" = ? WHERE client_id = 'client-a'", value)
		_ = db.Close()
		if err == nil {
			return
		}
	}
	t.Fatal("tamper kept failing")
}

func flip(b []byte) []byte {
	out := append([]byte(nil), b...)
	out[0] ^= 0xff
	return out
}

func TestVaultRoundTripRotateRevokeExpiry(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store := openVault(t, dir, "")

	if store.KeySource() != vault.KeySourceNew {
		t.Fatalf("key source = %q, want generated on first boot", store.KeySource())
	}
	info, err := os.Stat(filepath.Join(dir, vault.MasterKeyFileName))
	if err != nil {
		t.Fatalf("stat master key: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("master key perms = %o, want 600", perm)
	}

	view, err := store.Put(ctx, refA, []byte("super-secret-value"), nil)
	if err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	if view.Version != 1 || view.Status != vault.StatusActive || view.KeyVersion != 1 || view.AADVersion != 1 {
		t.Fatalf("view = %+v, want v1 active key1 aad1", view)
	}
	plain, _, err := store.Get(ctx, refA)
	if err != nil || string(plain) != "super-secret-value" {
		t.Fatalf("Get() = %q err=%v", plain, err)
	}
	if !store.TestSecret(ctx, refA) {
		t.Fatal("TestSecret() = false, want true")
	}

	// Restart with the persisted key file.
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	reopened := openVault(t, dir, "")
	if reopened.KeySource() != vault.KeySourceFile {
		t.Fatalf("reopen key source = %q, want file", reopened.KeySource())
	}
	plain, _, err = reopened.Get(ctx, refA)
	if err != nil || string(plain) != "super-secret-value" {
		t.Fatalf("Get() after restart = %q err=%v", plain, err)
	}

	// Rotation creates v2; v1 remains decryptable by version.
	v2, err := reopened.Rotate(ctx, refA, []byte("rotated-secret"), nil)
	if err != nil {
		t.Fatalf("Rotate() error = %v", err)
	}
	if v2.Version != 2 {
		t.Fatalf("rotated version = %d, want 2", v2.Version)
	}
	old, _, err := reopened.GetVersion(ctx, refA, 1)
	if err != nil || string(old) != "super-secret-value" {
		t.Fatalf("GetVersion(1) = %q err=%v", old, err)
	}
	latest, _, err := reopened.Get(ctx, refA)
	if err != nil || string(latest) != "rotated-secret" {
		t.Fatalf("Get(latest) = %q err=%v", latest, err)
	}

	// Revoke latest: decrypt refused.
	if err := reopened.Revoke(ctx, refA, 0); err != nil {
		t.Fatalf("Revoke() error = %v", err)
	}
	if _, _, err := reopened.Get(ctx, refA); !errors.Is(err, vault.ErrRevoked) {
		t.Fatalf("Get(revoked) error = %v, want ErrRevoked", err)
	}
	if store.TestSecret(ctx, refA) {
		t.Fatal("TestSecret(revoked) = true, want false")
	}

	// Expiry.
	past := time.Now().Add(-time.Hour)
	if _, err := reopened.Put(ctx, vault.Ref{ClientID: "client-a", Slot: "temp", Purpose: "p"}, []byte("x"), &past); err != nil {
		t.Fatalf("Put(expired) error = %v", err)
	}
	if _, _, err := reopened.Get(ctx, vault.Ref{ClientID: "client-a", Slot: "temp", Purpose: "p"}); !errors.Is(err, vault.ErrExpired) {
		t.Fatalf("Get(expired) error = %v, want ErrExpired", err)
	}

	// Plaintext sentinel never lands in the DB file.
	if err := reopened.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, vault.DBFileName))
	if err != nil {
		t.Fatalf("read db: %v", err)
	}
	if bytes.Contains(data, []byte("super-secret-value")) || bytes.Contains(data, []byte("rotated-secret")) {
		t.Fatal("plaintext secret found in vault DB file")
	}
}

func TestVaultWrongKeyAndMissingKeyFailClosed(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store := openVault(t, dir, "")
	if _, err := store.Put(ctx, refA, []byte("v"), nil); err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	// Wrong KEK via env: canary decrypt must fail, never silently proceed.
	wrongKey := strings.Repeat("ab", 32)
	if _, err := vault.Open(dir, wrongKey); !errors.Is(err, vault.ErrKeyMismatch) {
		t.Fatalf("Open(wrong env key) error = %v, want ErrKeyMismatch", err)
	}

	// Correct env key (from file contents) opens.
	keyBytes, err := os.ReadFile(filepath.Join(dir, vault.MasterKeyFileName))
	if err != nil {
		t.Fatalf("read key file: %v", err)
	}
	envStore := openVault(t, dir, strings.TrimSpace(string(keyBytes)))
	if envStore.KeySource() != vault.KeySourceEnv {
		t.Fatalf("key source = %q, want env", envStore.KeySource())
	}
	if err := envStore.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	// Missing key file with existing data: refuse, and do NOT generate a replacement.
	if err := os.Remove(filepath.Join(dir, vault.MasterKeyFileName)); err != nil {
		t.Fatalf("remove key file: %v", err)
	}
	if _, err := vault.Open(dir, ""); !errors.Is(err, vault.ErrKeyMismatch) {
		t.Fatalf("Open(missing key, existing data) error = %v, want ErrKeyMismatch", err)
	}
	if _, err := os.Stat(filepath.Join(dir, vault.MasterKeyFileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("replacement key file was generated (stat err=%v), want absent", err)
	}

	// Malformed env key rejected.
	if _, err := vault.Open(t.TempDir(), "not-a-key"); err == nil {
		t.Fatal("Open(malformed env key) error = nil, want error")
	}
}

func TestVaultTamperAndAADBinding(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store := openVault(t, dir, "")
	if _, err := store.Put(ctx, refA, []byte("bound-secret"), nil); err != nil {
		t.Fatalf("Put() error = %v", err)
	}

	readBlob := func(column string) []byte {
		db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, vault.DBFileName)+"?_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		defer func() { _ = db.Close() }()
		var blob []byte
		if err := db.QueryRow("SELECT " + column + " FROM vault_secrets WHERE client_id='client-a'").Scan(&blob); err != nil {
			t.Fatalf("scan %s: %v", column, err)
		}
		return blob
	}
	restoreBlob := func(column string, value []byte) {
		db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, vault.DBFileName)+"?_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		defer func() { _ = db.Close() }()
		if _, err := db.Exec("UPDATE vault_secrets SET "+column+" = ? WHERE client_id='client-a'", value); err != nil {
			t.Fatalf("restore %s: %v", column, err)
		}
	}

	for _, column := range []string{"ciphertext", "nonce", "wrapped_dek", "wrap_nonce"} {
		original := readBlob(column)
		tamperRow(t, dir, column, flip(original))
		if _, _, err := store.Get(ctx, refA); !errors.Is(err, vault.ErrTampered) {
			t.Fatalf("Get(tampered %s) error = %v, want ErrTampered", column, err)
		}
		restoreBlob(column, original)
		if _, _, err := store.Get(ctx, refA); err != nil {
			t.Fatalf("Get(restored %s) error = %v", column, err)
		}
	}

	// Cross-client swap: rebind the row to another client; AAD must fail.
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, vault.DBFileName)+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := db.Exec("UPDATE vault_secrets SET client_id='client-b' WHERE client_id='client-a'"); err != nil {
		t.Fatalf("swap client: %v", err)
	}
	_ = db.Close()
	if _, _, err := store.Get(ctx, vault.Ref{ClientID: "client-b", Slot: "provider_key", Purpose: "connector:send"}); !errors.Is(err, vault.ErrTampered) {
		t.Fatalf("Get(cross-client swapped row) error = %v, want ErrTampered (AAD binding)", err)
	}
	if _, _, err := store.Get(ctx, refA); !errors.Is(err, vault.ErrNotFound) {
		t.Fatalf("Get(original client after swap) error = %v, want ErrNotFound", err)
	}
}
