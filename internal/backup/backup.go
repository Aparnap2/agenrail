// Package backup implements consistent data-directory backup and restore
// (Gate 5): glebarez VACUUM INTO snapshots of every SQLite store, a file
// tree snapshot, and a checksum manifest. Master/owner key files are
// always excluded — restore requires the operator to supply the master
// key separately and verifies it against the vault canary.
package backup

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Aparnap2/agenrail/internal/vault"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// ManifestFileName is the backup manifest in the destination directory.
const ManifestFileName = "manifest.json"

// ExcludedFiles are never copied into a backup.
var ExcludedFiles = []string{".master.key", ".owner-token"}

// databaseFiles are the SQLite stores snapshotted with VACUUM INTO.
var databaseFiles = []string{
	"data.db", "auxiliary.db", // PocketBase
	"adk_sessions.db", // ADK sessions
	"ledger.db",       // execution ledger
	"vault.db",        // secrets vault
	"clients.db",      // clients/tokens/intake/files metadata
	"spend.db",        // spend ledger + heartbeats
	"knowledge.db",    // chunk metadata
	"vectors.db",      // sqlite-vec store
}

// FileEntry is one manifest file record.
type FileEntry struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256Hex string `json:"sha256"`
}

// Manifest describes a backup snapshot.
type Manifest struct {
	CreatedAt   time.Time   `json:"created_at"`
	Files       []FileEntry `json:"files"`
	Excluded    []string    `json:"excluded"`
	KeyRequired bool        `json:"key_required"`
}

// Manager performs backup/restore for one data directory.
type Manager struct {
	DataDir string
}

// New creates a Manager for dataDir.
func New(dataDir string) *Manager { return &Manager{DataDir: dataDir} }

// Backup writes a consistent snapshot into destDir (must not exist or be
// an empty directory). Key files are excluded by construction.
func (m *Manager) Backup(destDir string) (*Manifest, error) {
	if err := ensureEmptyOrAbsent(destDir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, fmt.Errorf("backup: create destination: %w", err)
	}
	var files []FileEntry

	for _, name := range databaseFiles {
		src := filepath.Join(m.DataDir, name)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		dst := filepath.Join(destDir, name)
		if err := vacuumInto(src, dst); err != nil {
			return nil, fmt.Errorf("backup: snapshot %s: %w", name, err)
		}
		entry, err := fileEntry(destDir, name)
		if err != nil {
			return nil, err
		}
		files = append(files, entry)
	}

	filesDir := filepath.Join(m.DataDir, "files")
	if _, err := os.Stat(filesDir); err == nil {
		err := filepath.Walk(filesDir, func(path string, info os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if info.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(m.DataDir, path)
			if err != nil {
				return err
			}
			if isExcluded(rel) {
				return nil
			}
			dst := filepath.Join(destDir, rel)
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			if err := copyFile(path, dst); err != nil {
				return err
			}
			entry, err := fileEntry(destDir, rel)
			if err != nil {
				return err
			}
			files = append(files, entry)
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("backup: snapshot files: %w", err)
		}
	}

	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	manifest := &Manifest{
		CreatedAt:   time.Now().UTC(),
		Files:       files,
		Excluded:    append([]string(nil), ExcludedFiles...),
		KeyRequired: true,
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(destDir, ManifestFileName), raw, 0o644); err != nil {
		return nil, fmt.Errorf("backup: write manifest: %w", err)
	}
	return manifest, nil
}

// BackupZip writes a zipped backup archive to destZip.
func (m *Manager) BackupZip(destZip string) (*Manifest, error) {
	tmpDir, err := os.MkdirTemp("", "agenrail-backup-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()
	manifest, err := m.Backup(tmpDir)
	if err != nil {
		return nil, err
	}
	out, err := os.Create(destZip)
	if err != nil {
		return nil, err
	}
	defer func() { _ = out.Close() }()
	zw := zip.NewWriter(out)
	walkErr := filepath.Walk(tmpDir, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil || info.IsDir() {
			return walkErr
		}
		rel, err := filepath.Rel(tmpDir, path)
		if err != nil {
			return err
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(rel)
		header.Method = zip.Deflate
		writer, err := zw.CreateHeader(header)
		if err != nil {
			return err
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		_, err = io.Copy(writer, file)
		return err
	})
	if walkErr != nil {
		return nil, walkErr
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return manifest, nil
}

// Restore verifies a backup's manifest checksums and copies it into
// targetDir (must not exist or be empty). Key files inside a backup are
// refused. When masterKeyEnv is non-empty, the restored vault canary is
// verified against it before success is reported.
func (m *Manager) Restore(backupDir, targetDir, masterKeyEnv string) error {
	manifestData, err := os.ReadFile(filepath.Join(backupDir, ManifestFileName))
	if err != nil {
		return fmt.Errorf("backup: read manifest: %w", err)
	}
	var manifest Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return fmt.Errorf("backup: parse manifest: %w", err)
	}
	for _, entry := range manifest.Files {
		if isExcluded(entry.Path) {
			return fmt.Errorf("backup: manifest contains excluded key file %q; refusing poisoned backup", entry.Path)
		}
	}
	if err := ensureEmptyOrAbsent(targetDir); err != nil {
		return err
	}
	// Verify all checksums before copying anything.
	for _, entry := range manifest.Files {
		actual, err := fileEntry(backupDir, entry.Path)
		if err != nil {
			return fmt.Errorf("backup: verify %s: %w", entry.Path, err)
		}
		if actual.SHA256Hex != entry.SHA256Hex || actual.SizeBytes != entry.SizeBytes {
			return fmt.Errorf("backup: checksum mismatch for %s (corrupt backup)", entry.Path)
		}
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return fmt.Errorf("backup: create target: %w", err)
	}
	for _, entry := range manifest.Files {
		dst := filepath.Join(targetDir, filepath.FromSlash(entry.Path))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := copyFile(filepath.Join(backupDir, filepath.FromSlash(entry.Path)), dst); err != nil {
			return fmt.Errorf("backup: restore %s: %w", entry.Path, err)
		}
	}
	if strings.TrimSpace(masterKeyEnv) != "" {
		store, err := vault.Open(targetDir, masterKeyEnv)
		if err != nil {
			return fmt.Errorf("backup: master key verification against restored vault failed: %w", err)
		}
		if err := store.Close(); err != nil {
			return err
		}
	}
	return nil
}

func isExcluded(rel string) bool {
	base := filepath.Base(rel)
	for _, excluded := range ExcludedFiles {
		if base == excluded {
			return true
		}
	}
	return false
}

func ensureEmptyOrAbsent(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("backup: %s exists and is not a directory", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return fmt.Errorf("backup: destination %s is not empty", dir)
	}
	return nil
}

func vacuumInto(src, dst string) error {
	db, err := gorm.Open(sqlite.Open(src), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer func() { _ = sqlDB.Close() }()
	escaped := strings.ReplaceAll(dst, "'", "''")
	return db.Exec(fmt.Sprintf("VACUUM INTO '%s'", escaped)).Error
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func fileEntry(root, rel string) (FileEntry, error) {
	path := filepath.Join(root, filepath.FromSlash(rel))
	file, err := os.Open(path)
	if err != nil {
		return FileEntry{}, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return FileEntry{}, err
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return FileEntry{}, err
	}
	return FileEntry{
		Path:      filepath.ToSlash(rel),
		SizeBytes: info.Size(),
		SHA256Hex: hex.EncodeToString(hash.Sum(nil)),
	}, nil
}
