package app

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// loadOrCreateOwnerToken returns the persisted owner API token, generating
// it atomically with 0600 permissions on first boot (like the master key).
func loadOrCreateOwnerToken(dataDir string) (string, error) {
	path := filepath.Join(dataDir, ".owner-token")
	if raw, err := os.ReadFile(path); err == nil {
		token := strings.TrimSpace(string(raw))
		if strings.HasPrefix(token, "own_") && len(token) == 68 {
			if info, statErr := os.Stat(path); statErr == nil && info.Mode().Perm()&0o077 != 0 {
				_ = os.Chmod(path, 0o600)
			}
			return token, nil
		}
		return "", fmt.Errorf("app: owner token file is malformed")
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("app: read owner token: %w", err)
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("app: generate owner token: %w", err)
	}
	token := "own_" + hex.EncodeToString(raw[:])
	tmpPath := path + ".tmp"
	file, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			content, readErr := os.ReadFile(path)
			if readErr != nil {
				return "", readErr
			}
			return strings.TrimSpace(string(content)), nil
		}
		return "", fmt.Errorf("app: create owner token: %w", err)
	}
	if _, err := file.WriteString(token + "\n"); err != nil {
		_ = file.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("app: install owner token: %w", err)
	}
	return token, nil
}
