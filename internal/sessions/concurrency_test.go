package sessions_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/sessions"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

// B10: concurrent append/get/list access plus a concurrent retention sweep
// is safe; no appended event is lost for active sessions.
func TestB10ConcurrentAccessAndCleanupRace(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t, t.TempDir())

	const workers = 6
	const eventsPerWorker = 10

	refs := make([]sessions.Ref, workers)
	for i := 0; i < workers; i++ {
		ref := testRef("owner", fmt.Sprintf("sess-b10-%d", i))
		refs[i] = ref
		if _, err := store.CreateSession(ctx, sessions.CreateRequest{
			Ref: ref, TenantID: "tenant-a",
			RunID: fmt.Sprintf("run-b10-%d", i), Status: sessions.StatusActive,
		}); err != nil {
			t.Fatalf("CreateSession(%s) error = %v", ref.SessionID, err)
		}
	}

	errCh := make(chan error, workers*eventsPerWorker+16)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ref := refs[i]
			got, err := store.ADKService().Get(ctx, &session.GetRequest{
				AppName: ref.AppName, UserID: ref.UserID, SessionID: ref.SessionID,
			})
			if err != nil {
				errCh <- fmt.Errorf("worker %d get: %w", i, err)
				return
			}
			for n := 0; n < eventsPerWorker; n++ {
				ev := session.NewEvent(ctx, fmt.Sprintf("inv-b10-%d", i))
				ev.Author = "user"
				ev.Content = genai.NewContentFromText(fmt.Sprintf("msg-%d", n), genai.RoleUser)
				if err := store.ADKService().AppendEvent(ctx, got.Session, ev); err != nil {
					errCh <- fmt.Errorf("worker %d append %d: %w", i, n, err)
					return
				}
				if _, err := store.GetSession(ctx, ref); err != nil {
					errCh <- fmt.Errorf("worker %d get-session %d: %w", i, n, err)
					return
				}
			}
		}(i)
	}

	// Concurrent retention sweep with a horizon that deletes nothing.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 5; i++ {
			if _, err := store.Cleanup(ctx, sessions.RetentionPolicy{MaxAge: 24 * time.Hour}); err != nil {
				errCh <- fmt.Errorf("cleanup sweep: %w", err)
				return
			}
			if _, err := store.ListSessions(ctx, sessions.AppName, "owner"); err != nil {
				errCh <- fmt.Errorf("list sweep: %w", err)
				return
			}
		}
	}()

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent access error = %v", err)
	}

	for i, ref := range refs {
		info, err := store.GetSession(ctx, ref)
		if err != nil {
			t.Fatalf("GetSession(%s) error = %v", ref.SessionID, err)
		}
		if info.EventCount != eventsPerWorker {
			t.Fatalf("worker %d (%s) event count = %d, want %d (lost events)", i, ref.SessionID, info.EventCount, eventsPerWorker)
		}
	}
}
