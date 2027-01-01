package vault

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// MasterKeyFileName is the persisted KEK file inside the data directory.
const MasterKeyFileName = ".master.key"

// KeySource identifies where the KEK came from.
type KeySource string

const (
	KeySourceEnv  KeySource = "env"
	KeySourceFile KeySource = "file"
	KeySourceNew  KeySource = "generated"
)

// ErrKeyMismatch is returned when the available key cannot decrypt the
// vault canary (wrong/missing key for existing data). The vault never
// silently generates a replacement key over existing encrypted data.
var ErrKeyMismatch = errors.New("vault: master key does not match existing vault data")

// ParseMasterKey parses a 32-byte KEK from hex (64 chars) or standard
// base64. Raw 32-byte strings are rejected to avoid silent weak keys.
func ParseMasterKey(encoded string) ([]byte, error) {
	encoded = strings.TrimSpace(encoded)
	if len(encoded) == 64 {
		if key, err := hex.DecodeString(encoded); err == nil && len(key) == 32 {
			return key, nil
		}
	}
	if key, err := base64.StdEncoding.DecodeString(encoded); err == nil && len(key) == 32 {
		return key, nil
	}
	return nil, errors.New("vault: master key must be 32 bytes encoded as hex (64 chars) or base64")
}

// generateKeyFile atomically creates the key file with 0600 permissions
// (temp file + fsync + rename). If a racing creator wins, the winner's key
// is returned.
func generateKeyFile(path string) ([]byte, KeySource, error) {
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return nil, "", fmt.Errorf("vault: generate master key: %w", err)
	}
	encoded := hex.EncodeToString(key[:]) + "\n"
	dir := filepath.Dir(path)
	tmp, err := os.OpenFile(filepath.Join(dir, ".master.key.tmp"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			existing, readErr := readKeyFile(path)
			if readErr != nil {
				return nil, "", readErr
			}
			return existing, KeySourceFile, nil
		}
		return nil, "", fmt.Errorf("vault: create master key file: %w", err)
	}
	if _, err := tmp.WriteString(encoded); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return nil, "", fmt.Errorf("vault: write master key: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return nil, "", fmt.Errorf("vault: sync master key: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return nil, "", fmt.Errorf("vault: close master key: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		if existing, readErr := readKeyFile(path); readErr == nil {
			return existing, KeySourceFile, nil
		}
		return nil, "", fmt.Errorf("vault: install master key file: %w", err)
	}
	if dirFile, err := os.Open(dir); err == nil {
		_ = dirFile.Sync()
		_ = dirFile.Close()
	}
	return append([]byte(nil), key[:]...), KeySourceNew, nil
}

func readKeyFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(path, 0o600); err != nil {
			return nil, fmt.Errorf("vault: tighten master key permissions: %w", err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("vault: read master key file: %w", err)
	}
	return ParseMasterKey(strings.TrimSpace(string(raw)))
}
