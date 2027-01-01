package sessions_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Aparnap2/agenrail/internal/sessions"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

const sentinelSecret = "SENTINEL-SECRET-DO-NOT-PERSIST-42"

// B07: sentinel secrets are rejected from session state and appended events,
// never persisted to the database file, and error surfaces contain no secret.
// Secret-like keys and Bearer-shaped values are also rejected.
func TestB07SecretSentinelNeverPersisted(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "adk_sessions.db")
	store := openTestStore(t, dir, sessions.WithForbiddenValues(sentinelSecret))

	// 1. Sentinel in session state value.
	ref := testRef("owner", "sess-b07")
	if _, err := store.CreateSession(ctx, sessions.CreateRequest{
		Ref: ref, State: map[string]any{"note": sentinelSecret},
	}); !errors.Is(err, sessions.ErrSecretMaterial) {
		t.Fatalf("CreateSession(sentinel state) error = %v, want ErrSecretMaterial", err)
	}
	if _, err := store.GetSession(ctx, ref); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("GetSession() after rejected create error = %v, want ErrNotFound", err)
	}

	// 2. Secret-like key, innocuous value.
	if _, err := store.CreateSession(ctx, sessions.CreateRequest{
		Ref:   testRef("owner", "sess-b07-key"),
		State: map[string]any{"api_key": "whatever"},
	}); !errors.Is(err, sessions.ErrSecretMaterial) {
		t.Fatalf("CreateSession(api_key state) error = %v, want ErrSecretMaterial", err)
	}

	// 3. Bearer-shaped value.
	if _, err := store.CreateSession(ctx, sessions.CreateRequest{
		Ref:   testRef("owner", "sess-b07-bearer"),
		State: map[string]any{"note": "Bearer abcdefgh12345678"},
	}); !errors.Is(err, sessions.ErrSecretMaterial) {
		t.Fatalf("CreateSession(bearer state) error = %v, want ErrSecretMaterial", err)
	}

	// 4. Sentinel inside an appended event.
	goodRef := testRef("owner", "sess-b07-good")
	if _, err := store.CreateSession(ctx, sessions.CreateRequest{
		Ref: goodRef, State: map[string]any{"note": "clean"},
	}); err != nil {
		t.Fatalf("CreateSession(clean) error = %v", err)
	}
	got, err := store.ADKService().Get(ctx, &session.GetRequest{
		AppName: goodRef.AppName, UserID: goodRef.UserID, SessionID: goodRef.SessionID,
	})
	if err != nil {
		t.Fatalf("ADK Get() error = %v", err)
	}
	ev := session.NewEvent(ctx, "inv-b07")
	ev.Author = "user"
	ev.Content = genai.NewContentFromText("leak "+sentinelSecret+" leak", genai.RoleUser)
	appendErr := store.ADKService().AppendEvent(ctx, got.Session, ev)
	if !errors.Is(appendErr, sessions.ErrSecretMaterial) {
		t.Fatalf("AppendEvent(sentinel) error = %v, want ErrSecretMaterial", appendErr)
	}

	// The rejected event must have produced no persisted event.
	info, err := store.GetSession(ctx, goodRef)
	if err != nil {
		t.Fatalf("GetSession(good) error = %v", err)
	}
	if info.EventCount != 0 {
		t.Fatalf("event count after rejected append = %d, want 0", info.EventCount)
	}

	// Sentinel appears in none of the error surfaces.
	for _, err := range []error{appendErr} {
		if err != nil && bytes.Contains([]byte(err.Error()), []byte(sentinelSecret)) {
			t.Fatal("error surface contains the sentinel secret")
		}
	}

	// And it must not appear anywhere in the on-disk database (main file or
	// WAL sidecar, if present) after close.
	if err := store.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	for _, candidate := range []string{path, path + "-wal", path + "-shm"} {
		data, err := os.ReadFile(candidate)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatalf("read %s: %v", candidate, err)
		}
		if bytes.Contains(data, []byte(sentinelSecret)) {
			t.Fatalf("sentinel secret found in on-disk database file %s", candidate)
		}
	}
}
