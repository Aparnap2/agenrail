//go:build unix

package gate2_test

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/vectors/gate2"
	"github.com/Aparnap2/agenrail/internal/vectors/sqlitevec"
)

func readAckComplete(path string) (int, []int) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, nil
	}
	text := string(data)
	if !strings.HasSuffix(text, "\n") {
		if idx := strings.LastIndex(text, "\n"); idx == -1 {
			return 0, nil
		} else {
			text = text[:idx+1]
		}
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	ids := make([]int, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		var id int
		if _, err := fmt.Sscanf(line, "%d", &id); err != nil {
			continue
		}
		ids = append(ids, id)
	}
	return len(ids), ids
}

func waitForAckCount(t *testing.T, path string, min int) []int {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		count, ids := readAckComplete(path)
		if count >= min {
			return ids
		}
		if time.Now().After(deadline) {
			t.Fatalf("ack file %s did not reach %d lines in time (count=%d)", path, min, count)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func checkDBIntegrity(t *testing.T, db *sql.DB, name string) {
	t.Helper()
	ctx := context.Background()
	var integrity string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil {
		t.Fatalf("%s integrity_check: %v", name, err)
	}
	if integrity != "ok" {
		t.Fatalf("%s integrity_check = %q, want ok", name, integrity)
	}
}

func TestA12CrashRecoverySIGKILLDuringWrites(t *testing.T) {
	dir := t.TempDir()
	readyPath := filepath.Join(dir, "ready")
	ackPath := filepath.Join(dir, "acked.log")

	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashHelperProcess$")
	cmd.Env = append(os.Environ(),
		"AGENRAIL_GATE2_CRASH=1",
		"AGENRAIL_GATE2_CRASH_DATA_DIR="+dir,
		"AGENRAIL_GATE2_CRASH_READY="+readyPath,
		"AGENRAIL_GATE2_CRASH_ACK="+ackPath,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		t.Fatalf("start crash helper: %v", err)
	}

	deadline := time.Now().Add(20 * time.Second)
	for {
		if _, err := os.Stat(readyPath); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatal("crash helper did not signal ready in time")
		}
		time.Sleep(10 * time.Millisecond)
	}

	acked := waitForAckCount(t, ackPath, 5)

	if err := cmd.Process.Signal(syscall.SIGKILL); err != nil {
		t.Fatalf("SIGKILL crash helper: %v", err)
	}
	waitErr := cmd.Wait()
	exitErr, ok := waitErr.(*exec.ExitError)
	if !ok {
		t.Fatalf("crash helper wait error = %v, want *exec.ExitError", waitErr)
	}
	waitState, ok := exitErr.Sys().(syscall.WaitStatus)
	if !ok || !waitState.Signaled() || waitState.Signal() != syscall.SIGKILL {
		t.Fatalf("crash helper wait state = %#v, want SIGKILL", exitErr.Sys())
	}

	pb, err := gate2.NewApp(gate2.DefaultConfig(dir))
	if err != nil {
		t.Fatalf("reopen experimental app: %v", err)
	}
	t.Cleanup(func() {
		if err := pb.ClearBootstrap(); err != nil {
			t.Errorf("ClearBootstrap() error = %v", err)
		}
	})

	db := mustDataConcurrentDB(t, pb)
	ctx := context.Background()
	store, err := sqlitevec.NewWithDB(db, 8)
	if err != nil {
		t.Fatalf("sqlitevec.NewWithDB() after crash: %v", err)
	}

	for _, id := range acked {
		var metaCount int
		if err := db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM agenrail_meta WHERE key = ?`,
			fmt.Sprintf("crash-%d", id),
		).Scan(&metaCount); err != nil {
			t.Fatalf("query meta for crash-%d: %v", id, err)
		}
		if metaCount != 1 {
			t.Fatalf("meta row for crash-%d = %d, want 1", id, metaCount)
		}
		matches, err := store.Search(ctx, "crash", crashVector(id), 1)
		if err != nil {
			t.Fatalf("search vector for crash-%d: %v", id, err)
		}
		if len(matches) != 1 || matches[0].ItemID != fmt.Sprintf("item-%d", id) {
			t.Fatalf("vector matches for crash-%d = %+v, want exactly item-%d", id, matches, id)
		}
	}

	checkDBIntegrity(t, db, "data.db")
	auxDB := mustAuxConcurrentDB(t, pb)
	checkDBIntegrity(t, auxDB, "auxiliary.db")

	// WAL checkpoint must succeed after crash recovery, and committed state
	// must remain queryable afterwards.
	var busy, logFrames, checkpointedFrames int
	if err := db.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logFrames, &checkpointedFrames); err != nil {
		t.Fatalf("wal_checkpoint(TRUNCATE) after crash: %v", err)
	}
	if busy != 0 {
		t.Fatalf("wal_checkpoint busy = %d, want 0", busy)
	}
	for _, id := range acked {
		matches, err := store.Search(ctx, "crash", crashVector(id), 1)
		if err != nil {
			t.Fatalf("search vector after checkpoint for crash-%d: %v", id, err)
		}
		if len(matches) != 1 || matches[0].ItemID != fmt.Sprintf("item-%d", id) {
			t.Fatalf("vector matches after checkpoint for crash-%d = %+v, want item-%d", id, matches, id)
		}
	}
}
