package security_test

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/security"
)

var (
	ctxTenantA = security.Context{TenantID: "tenant-a", UserID: "owner-a"}
	ctxTenantB = security.Context{TenantID: "tenant-b", UserID: "owner-b"}
	ownerCtx   = security.Context{TenantID: "agency", UserID: "agency-owner", Owner: true}
)

func openFixtureStore(t *testing.T) (*security.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tenant_fixture.db")
	store, err := security.Open(path)
	if err != nil {
		t.Fatalf("security.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, path
}

// D03 (records/files fixture): cross-tenant read/update/delete fail closed
// as not-found; the owning tenant is unaffected. D06: calls without a
// trusted tenant fail at the repository level.
func TestD03CrossTenantRecordsAndFiles(t *testing.T) {
	ctx := context.Background()
	store, _ := openFixtureStore(t)

	rec, err := store.CreateRecord(ctx, ctxTenantA, security.Record{Kind: "note", Name: "a-note", Body: "secret-a"})
	if err != nil {
		t.Fatalf("CreateRecord(tenant-a) error = %v", err)
	}
	file, err := store.CreateFile(ctx, ctxTenantA, security.FileMeta{Name: "a.pdf", SizeBytes: 10, SHA256Hex: "abc"})
	if err != nil {
		t.Fatalf("CreateFile(tenant-a) error = %v", err)
	}

	// Tenant-b cannot read, update, or delete tenant-a resources — even
	// knowing the exact IDs.
	if _, err := store.GetRecord(ctx, ctxTenantB, rec.ID); !errors.Is(err, security.ErrNotFound) {
		t.Fatalf("GetRecord(cross) error = %v, want ErrNotFound", err)
	}
	if _, err := store.UpdateRecord(ctx, ctxTenantB, rec.ID, "pwned"); !errors.Is(err, security.ErrNotFound) {
		t.Fatalf("UpdateRecord(cross) error = %v, want ErrNotFound", err)
	}
	if err := store.DeleteRecord(ctx, ctxTenantB, rec.ID); !errors.Is(err, security.ErrNotFound) {
		t.Fatalf("DeleteRecord(cross) error = %v, want ErrNotFound", err)
	}
	if _, err := store.GetFile(ctx, ctxTenantB, file.ID); !errors.Is(err, security.ErrNotFound) {
		t.Fatalf("GetFile(cross) error = %v, want ErrNotFound", err)
	}
	if err := store.DeleteFile(ctx, ctxTenantB, file.ID); !errors.Is(err, security.ErrNotFound) {
		t.Fatalf("DeleteFile(cross) error = %v, want ErrNotFound", err)
	}
	listB, err := store.ListRecords(ctx, ctxTenantB)
	if err != nil || len(listB) != 0 {
		t.Fatalf("ListRecords(tenant-b) = %v err=%v, want empty", listB, err)
	}

	// Owning tenant unaffected.
	got, err := store.GetRecord(ctx, ctxTenantA, rec.ID)
	if err != nil || got.Body != "secret-a" {
		t.Fatalf("GetRecord(owner) = %+v err=%v, want untouched secret-a", got, err)
	}
	if _, err := store.UpdateRecord(ctx, ctxTenantA, rec.ID, "updated-a"); err != nil {
		t.Fatalf("UpdateRecord(owner) error = %v", err)
	}
	if err := store.DeleteFile(ctx, ctxTenantA, file.ID); err != nil {
		t.Fatalf("DeleteFile(owner) error = %v", err)
	}

	// D06: no trusted tenant -> fail closed at the repository, not the handler.
	anon := security.Context{}
	if _, err := store.GetRecord(ctx, anon, rec.ID); !errors.Is(err, security.ErrMissingTenant) {
		t.Fatalf("GetRecord(no tenant) error = %v, want ErrMissingTenant", err)
	}
	if _, err := store.CreateRecord(ctx, anon, security.Record{Name: "x"}); !errors.Is(err, security.ErrMissingTenant) {
		t.Fatalf("CreateRecord(no tenant) error = %v, want ErrMissingTenant", err)
	}
	if _, err := store.ListRecords(ctx, anon); !errors.Is(err, security.ErrMissingTenant) {
		t.Fatalf("ListRecords(no tenant) error = %v, want ErrMissingTenant", err)
	}
	if _, err := store.GetFile(ctx, anon, file.ID); !errors.Is(err, security.ErrMissingTenant) {
		t.Fatalf("GetFile(no tenant) error = %v, want ErrMissingTenant", err)
	}
}

// D02/D10 (hook equivalent): a payload claiming another tenant is rejected
// by the repository validation hook; a blank claim is filled from context.
func TestD02ClaimedTenantRejectedByHook(t *testing.T) {
	ctx := context.Background()
	store, _ := openFixtureStore(t)

	if _, err := store.CreateRecord(ctx, ctxTenantA, security.Record{
		TenantID: "tenant-b", Name: "forged", Body: "x",
	}); !errors.Is(err, security.ErrTenantMismatch) {
		t.Fatalf("CreateRecord(forged tenant claim) error = %v, want ErrTenantMismatch", err)
	}
	if _, err := store.CreateFile(ctx, ctxTenantA, security.FileMeta{
		TenantID: "tenant-b", Name: "forged.pdf",
	}); !errors.Is(err, security.ErrTenantMismatch) {
		t.Fatalf("CreateFile(forged tenant claim) error = %v, want ErrTenantMismatch", err)
	}

	rec, err := store.CreateRecord(ctx, ctxTenantA, security.Record{Name: "honest", Body: "y"})
	if err != nil {
		t.Fatalf("CreateRecord(blank claim) error = %v", err)
	}
	if rec.TenantID != "tenant-a" {
		t.Fatalf("record tenant = %q, want filled from trusted context tenant-a", rec.TenantID)
	}
	list, err := store.ListRecords(ctx, ctxTenantB)
	if err != nil || len(list) != 0 {
		t.Fatalf("ListRecords(tenant-b) after forged attempts = %v err=%v, want empty", list, err)
	}
}

// D09: realtime delivery is bound to the subscriber's trusted tenant;
// forged subscription tenants are ignored and owner publish requires Owner.
func TestD09RealtimeBrokerTenantAuthorization(t *testing.T) {
	broker := security.NewBroker()

	subA, err := broker.Subscribe(ctxTenantA, "runs", "tenant-b") // forged hint ignored
	if err != nil {
		t.Fatalf("Subscribe(tenant-a) error = %v", err)
	}
	defer subA.Close()
	subB, err := broker.Subscribe(ctxTenantB, "runs", "")
	if err != nil {
		t.Fatalf("Subscribe(tenant-b) error = %v", err)
	}
	defer subB.Close()

	if subA.Tenant() != "tenant-a" {
		t.Fatalf("subA tenant = %q, want tenant-a (forged hint ignored)", subA.Tenant())
	}
	if _, err := broker.Subscribe(security.Context{}, "runs", "tenant-a"); !errors.Is(err, security.ErrMissingTenant) {
		t.Fatalf("Subscribe(no tenant) error = %v, want ErrMissingTenant", err)
	}

	if err := broker.Publish(ctxTenantA, "runs", "a-event"); err != nil {
		t.Fatalf("Publish(tenant-a) error = %v", err)
	}
	if err := broker.Publish(ctxTenantB, "runs", "b-event"); err != nil {
		t.Fatalf("Publish(tenant-b) error = %v", err)
	}

	recv := func(ch <-chan security.Event) (security.Event, bool) {
		select {
		case ev := <-ch:
			return ev, true
		case <-time.After(2 * time.Second):
			return security.Event{}, false
		}
	}
	recvNone := func(ch <-chan security.Event) bool {
		select {
		case <-ch:
			return false
		case <-time.After(150 * time.Millisecond):
			return true
		}
	}
	evA, ok := recv(subA.Events())
	if !ok || evA.Payload != "a-event" || evA.TenantID != "tenant-a" {
		t.Fatalf("subA first event = %+v ok=%v, want a-event from tenant-a only", evA, ok)
	}
	evB, ok := recv(subB.Events())
	if !ok || evB.Payload != "b-event" || evB.TenantID != "tenant-b" {
		t.Fatalf("subB first event = %+v ok=%v, want b-event from tenant-b only", evB, ok)
	}
	// No further cross-tenant leakage queued for either subscriber.
	if !recvNone(subA.Events()) {
		t.Fatal("subA received unexpected extra event (cross-tenant leak)")
	}
	if !recvNone(subB.Events()) {
		t.Fatal("subB received unexpected extra event (cross-tenant leak)")
	}

	// Owner publish: non-owner refused; owner reaches only target tenant.
	if err := broker.PublishAsOwner(ctxTenantA, "tenant-a", "runs", "owner-for-a"); !errors.Is(err, security.ErrNotOwner) {
		t.Fatalf("PublishAsOwner(non-owner) error = %v, want ErrNotOwner", err)
	}
	if err := broker.PublishAsOwner(ownerCtx, "tenant-a", "runs", "owner-for-a"); err != nil {
		t.Fatalf("PublishAsOwner(owner) error = %v", err)
	}
	evA, ok = recv(subA.Events())
	if !ok || evA.Payload != "owner-for-a" {
		t.Fatalf("subA owner event = %+v ok=%v, want owner-for-a", evA, ok)
	}
	if !recvNone(subB.Events()) {
		t.Fatal("subB received owner event intended for tenant-a")
	}
}

// D10 (fixture level): owner bootstrap is one-time and race-safe under
// concurrency — exactly one of N concurrent bootstraps succeeds.
func TestD10OwnerBootstrapRaceSafe(t *testing.T) {
	ctx := context.Background()
	store, _ := openFixtureStore(t)

	const racers = 8
	start := make(chan struct{})
	results := make(chan error, racers)
	var wg sync.WaitGroup
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := store.BootstrapOwner(ctx, "Owner@Example.Test")
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	successes, exists := 0, 0
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, security.ErrOwnerExists):
			exists++
		default:
			t.Fatalf("BootstrapOwner() unexpected error = %v", err)
		}
	}
	if successes != 1 || exists != racers-1 {
		t.Fatalf("bootstrap race successes=%d exists=%d, want 1/%d", successes, exists, racers-1)
	}
	count, err := store.OwnerCount(ctx)
	if err != nil || count != 1 {
		t.Fatalf("OwnerCount() = %d err=%v, want exactly 1", count, err)
	}
	if _, err := store.BootstrapOwner(ctx, "second@example.test"); !errors.Is(err, security.ErrOwnerExists) {
		t.Fatalf("second BootstrapOwner() error = %v, want ErrOwnerExists", err)
	}
	if _, err := store.BootstrapOwner(ctx, "not-an-email"); err == nil {
		t.Fatal("BootstrapOwner(invalid email) error = nil, want error")
	}
}

// D11: ADK Web launcher addressing is loopback-only by default, and the
// production app serves neither ADK Web nor the Gate 2 prototype handler.
func TestD11ADKWebLoopbackOnlyAndAbsentFromProduction(t *testing.T) {
	if err := security.ValidateADKWebAddr(security.DefaultADKWebAddr, false); err != nil {
		t.Fatalf("ValidateADKWebAddr(default) error = %v", err)
	}
	for _, addr := range []string{"127.0.0.1:8080", "127.0.0.1:0", "[::1]:8080", "localhost:8080"} {
		if err := security.ValidateADKWebAddr(addr, false); err != nil {
			t.Fatalf("ValidateADKWebAddr(%q) error = %v, want nil (loopback)", addr, err)
		}
	}
	for _, addr := range []string{"0.0.0.0:8080", ":8080", "192.168.1.10:8080", "example.com:8080", "not-an-addr"} {
		if err := security.ValidateADKWebAddr(addr, false); err == nil {
			t.Fatalf("ValidateADKWebAddr(%q) error = nil, want rejection (non-loopback)", addr)
		}
	}
	if err := security.ValidateADKWebAddr("0.0.0.0:8080", true); err != nil {
		t.Fatalf("ValidateADKWebAddr(0.0.0.0, explicit opt-in) error = %v, want nil", err)
	}

	// Production absence (no /proto/execute, no ADK Web) is asserted in
	// internal/app (TestProductionExcludesGate2Surfaces): linking
	// PocketBase's modernc driver and glebarez in one test binary would
	// collide on the "sqlite" driver registration.

}
