package gate2_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

// D10 (collection hook): a PocketBase OnRecordCreateRequest hook enforces
// that a record's claimed tenant matches the trusted header tenant; forged
// claims are rejected at the collection layer before persistence.
func TestD10CollectionHookEnforcesTenantClaim(t *testing.T) {
	pb := newExperimentApp(t)

	coll := core.NewBaseCollection("d10_notes")
	rule := ""
	coll.ListRule = &rule
	coll.ViewRule = &rule
	coll.CreateRule = &rule
	coll.UpdateRule = &rule
	coll.DeleteRule = &rule
	coll.Fields.Add(&core.TextField{Name: "tenant_id"})
	coll.Fields.Add(&core.TextField{Name: "body"})
	if err := pb.Save(coll); err != nil {
		t.Fatalf("save collection: %v", err)
	}

	// Hook shape (Gate 3 production wiring derives the tenant from the
	// verified token instead of a header): claimed tenant must match the
	// trusted tenant signal.
	pb.OnRecordCreateRequest("d10_notes").BindFunc(func(e *core.RecordRequestEvent) error {
		claimed := e.Record.GetString("tenant_id")
		trusted := e.Request.Header.Get("X-Tenant-Id")
		if trusted == "" || claimed != trusted {
			return e.BadRequestError("tenant claim does not match trusted tenant", nil)
		}
		return e.Next()
	})

	apiRouter, err := apis.NewRouter(pb)
	if err != nil {
		t.Fatalf("apis.NewRouter() error = %v", err)
	}
	handler, err := apiRouter.BuildMux()
	if err != nil {
		t.Fatalf("apiRouter.BuildMux() error = %v", err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	post := func(tenantClaim, headerTenant string) int {
		body, _ := json.Marshal(map[string]string{"tenant_id": tenantClaim, "body": "x"})
		req, err := http.NewRequest(http.MethodPost, server.URL+"/api/collections/d10_notes/records", bytes.NewReader(body))
		if err != nil {
			t.Fatalf("build request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		if headerTenant != "" {
			req.Header.Set("X-Tenant-Id", headerTenant)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST error = %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		return resp.StatusCode
	}

	if status := post("tenant-b", "tenant-a"); status != http.StatusBadRequest {
		t.Fatalf("forged tenant claim status = %d, want 400 (hook rejection)", status)
	}
	if status := post("tenant-a", ""); status != http.StatusBadRequest {
		t.Fatalf("missing trusted tenant status = %d, want 400", status)
	}
	if status := post("tenant-a", "tenant-a"); status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("matching tenant claim status = %d, want 200/201", status)
	}

	// Only the matching record was persisted.
	var count int
	ctx := context.Background()
	if err := mustDataConcurrentDB(t, pb).QueryRowContext(ctx,
		`SELECT COUNT(*) FROM d10_notes WHERE tenant_id = 'tenant-b'`).Scan(&count); err != nil {
		t.Fatalf("count forged records: %v", err)
	}
	if count != 0 {
		t.Fatalf("forged records persisted = %d, want 0", count)
	}
}

// D10 (bootstrap race): concurrent first-superuser creation with the same
// email succeeds exactly once (unique constraint), giving the one-time
// race-safe bootstrap shape Gate 3 builds on.
func TestD10ConcurrentSuperuserBootstrapExactlyOnce(t *testing.T) {
	pb := newExperimentApp(t)
	superusers, err := pb.FindCollectionByNameOrId(core.CollectionNameSuperusers)
	if err != nil || superusers == nil {
		t.Fatalf("superusers collection missing (err=%v)", err)
	}

	const racers = 8
	start := make(chan struct{})
	errs := make(chan error, racers)
	var wg sync.WaitGroup
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			<-start
			record := core.NewRecord(superusers)
			record.SetEmail("bootstrap@example.test")
			record.SetPassword("correct-horse-battery")
			record.SetVerified(true)
			errs <- pb.Save(record)
		}(i)
	}
	close(start)
	wg.Wait()
	close(errs)

	successes := 0
	for err := range errs {
		if err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent bootstrap successes = %d, want exactly 1 (%s)", successes, "unique email must win once")
	}

	// Exactly one such superuser persisted.
	var count int
	if err := mustDataConcurrentDB(t, pb).QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM _superusers WHERE email = ?`, "bootstrap@example.test").Scan(&count); err != nil {
		t.Fatalf("count bootstrapped superusers: %v", err)
	}
	if count != 1 {
		t.Fatalf("bootstrapped superusers persisted = %d, want 1", count)
	}
}
