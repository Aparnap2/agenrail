package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Aparnap2/agenrail/internal/backup"
	"github.com/Aparnap2/agenrail/internal/config"
)

func flagValue(args []string, name string) string {
	for i, arg := range args {
		if arg == name && i+1 < len(args) {
			return args[i+1]
		}
		if strings.HasPrefix(arg, name+"=") {
			return strings.TrimPrefix(arg, name+"=")
		}
	}
	return ""
}

// agenrail backup --dest <dir-or-zip>
func runBackup(args []string, stdout, stderr io.Writer, lookup config.LookupFunc) int {
	cfg, err := config.Load(lookup)
	if err != nil {
		fmt.Fprintf(stderr, "configuration error: %v\n", err)
		return 2
	}
	dest := flagValue(args, "--dest")
	if dest == "" {
		fmt.Fprintln(stderr, "backup: --dest <dir-or-zip.zip> is required")
		return 2
	}
	manager := backup.New(cfg.DataDir)
	var manifest *backup.Manifest
	if strings.HasSuffix(dest, ".zip") {
		manifest, err = manager.BackupZip(dest)
	} else {
		manifest, err = manager.Backup(dest)
	}
	if err != nil {
		fmt.Fprintf(stderr, "backup failed: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "backup written to %s (%d files, key excluded; supply .master.key separately to restore)\n", dest, len(manifest.Files))
	return 0
}

// agenrail restore --from <backup-dir> --to <new-data-dir>
func runRestore(args []string, stdout, stderr io.Writer, lookup config.LookupFunc) int {
	cfg, err := config.Load(lookup)
	if err != nil {
		fmt.Fprintf(stderr, "configuration error: %v\n", err)
		return 2
	}
	_ = cfg
	from := flagValue(args, "--from")
	to := flagValue(args, "--to")
	if from == "" || to == "" {
		fmt.Fprintln(stderr, "restore: --from <backup-dir> and --to <new-data-dir> are required")
		return 2
	}
	manager := backup.New(to)
	if err := manager.Restore(from, to, os.Getenv(config.EnvMasterKey)); err != nil {
		fmt.Fprintf(stderr, "restore failed: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "restored %s -> %s (copy .master.key into the target before first boot if not verified via env)\n", from, to)
	return 0
}
