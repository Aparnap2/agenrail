package execution_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Aparnap2/agenrail/internal/execution"
	"github.com/Aparnap2/agenrail/internal/sessions"
	_ "github.com/glebarez/sqlite"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
)

const timeHour = time.Hour

type mutableClock struct {
	mu sync.Mutex
	t  time.Time
}

func testClock() *mutableClock {
	return &mutableClock{t: time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)}
}
func (c *mutableClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}
func (c *mutableClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func adkGetReq(ref sessions.Ref) *session.GetRequest {
	return &session.GetRequest{AppName: ref.AppName, UserID: ref.UserID, SessionID: ref.SessionID}
}

func newForgeEvent(ctx context.Context) *session.Event {
	ev := session.NewEvent(ctx, "inv-forged")
	ev.Author = "mallory"
	ev.Content = genai.NewContentFromText("forged succeeded with different result", genai.RoleModel)
	return ev
}

const (
	secretSentinel = "SENTINEL-SECRET-VALUE-99"
	tokenA         = "token-tenant-a"
	tokenB         = "token-tenant-b"
)

var (
	ctxA     = execution.TenantContext{TenantID: "tenant-a", UserID: "owner-a", TokenID: "tok-a"}
	ctxB     = execution.TenantContext{TenantID: "tenant-b", UserID: "owner-b", TokenID: "tok-b"}
	actorA   = execution.ActorContext{TenantID: "tenant-a", UserID: "owner-a"}
	actorB   = execution.ActorContext{TenantID: "tenant-b", UserID: "owner-b"}
	lowTool  = execution.ToolDef{Name: "low_echo", Version: "v1", ConnectorID: "mock-low", RequiredArgs: []string{"text"}, TimeoutMs: 5000, MaxResponseBytes: 4096}
	sensTool = execution.ToolDef{Name: "send_message", Version: "v1", ConnectorID: "mock-sensitive", SecretSlot: "provider_key", RequiredArgs: []string{"to", "body"}, TimeoutMs: 5000, MaxResponseBytes: 4096}
	denyTool = execution.ToolDef{Name: "admin_delete", Version: "v1", ConnectorID: "mock-low", RequiredArgs: []string{"id"}, TimeoutMs: 5000, MaxResponseBytes: 4096}
)

// --- fakes (prototype providers) ----------------------------------------

type fakeRegistry struct {
	mu    sync.Mutex
	tools map[string]execution.ToolDef
}

func newFakeRegistry() *fakeRegistry {
	return &fakeRegistry{tools: map[string]execution.ToolDef{
		lowTool.Name: lowTool, sensTool.Name: sensTool, denyTool.Name: denyTool,
	}}
}
func (r *fakeRegistry) Get(_ context.Context, name string) (execution.ToolDef, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	def, ok := r.tools[name]
	if !ok {
		return execution.ToolDef{}, fmt.Errorf("unknown tool %s", name)
	}
	return def, nil
}
func (r *fakeRegistry) Set(def execution.ToolDef) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tools[def.Name] = def
}
func (r *fakeRegistry) Remove(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.tools, name)
}

type fakePolicy struct {
	mu        sync.Mutex
	decisions map[string]execution.PolicyDecision
}

func newFakePolicy() *fakePolicy {
	return &fakePolicy{decisions: map[string]execution.PolicyDecision{
		lowTool.Name:  {Outcome: execution.PolicyAllow, PolicyVersion: "policy/v1"},
		sensTool.Name: {Outcome: execution.PolicyRequireApproval, PolicyVersion: "policy/v1"},
		denyTool.Name: {Outcome: execution.PolicyDeny, PolicyVersion: "policy/v1", Reason: "destructive tool denied"},
	}}
}
func (p *fakePolicy) Evaluate(_ context.Context, in execution.PolicyInput) (execution.PolicyDecision, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	d, ok := p.decisions[in.ToolName]
	if !ok {
		return execution.PolicyDecision{}, errors.New("no policy for tool")
	}
	return d, nil
}
func (p *fakePolicy) Set(tool string, d execution.PolicyDecision) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.decisions[tool] = d
}

type fakeSecrets struct {
	mu    sync.Mutex
	slots map[string]execution.SecretInfo
}

func newFakeSecrets() *fakeSecrets {
	return &fakeSecrets{slots: map[string]execution.SecretInfo{
		"provider_key": {Slot: "provider_key", Version: "kv1", Status: "active", Value: secretSentinel},
	}}
}
func (s *fakeSecrets) Lookup(_ context.Context, _, slot string) (execution.SecretInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	info, ok := s.slots[slot]
	if !ok {
		return execution.SecretInfo{}, errors.New("unknown secret slot")
	}
	return info, nil
}
func (s *fakeSecrets) Set(info execution.SecretInfo) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.slots[info.Slot] = info
}

type fakeBudget struct {
	mu           sync.Mutex
	reservations map[string]string // id -> state
	exhaust      bool
	reserveCalls int
}

func newFakeBudget() *fakeBudget {
	return &fakeBudget{reservations: map[string]string{}}
}
func (b *fakeBudget) Reserve(_ context.Context, _, stepID string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reserveCalls++
	if b.exhaust {
		return "", errors.New("budget exhausted")
	}
	id := "res-" + stepID
	b.reservations[id] = "held"
	return id, nil
}
func (b *fakeBudget) Check(_ context.Context, _, reservationID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if st, ok := b.reservations[reservationID]; !ok || st != "held" {
		return errors.New("reservation not held")
	}
	return nil
}
func (b *fakeBudget) Settle(_ context.Context, reservationID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reservations[reservationID] = "settled"
	return nil
}
func (b *fakeBudget) Release(_ context.Context, reservationID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.reservations[reservationID] = "released"
	return nil
}
func (b *fakeBudget) SetExhausted(v bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.exhaust = v
}
func (b *fakeBudget) State(reservationID string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.reservations[reservationID]
}

// --- harness --------------------------------------------------------------

type fakes struct {
	registry  *fakeRegistry
	policy    *fakePolicy
	secrets   *fakeSecrets
	budgets   *fakeBudget
	low       *execution.MockConnector
	sensitive *execution.MockConnector
	deps      execution.Deps
}

func newFakes() *fakes {
	f := &fakes{
		registry:  newFakeRegistry(),
		policy:    newFakePolicy(),
		secrets:   newFakeSecrets(),
		budgets:   newFakeBudget(),
		low:       execution.NewMockConnector("mock-low", execution.MockSuccess),
		sensitive: execution.NewMockConnector("mock-sensitive", execution.MockSuccess),
	}
	f.deps = execution.Deps{
		Registry: f.registry,
		Policy:   f.policy,
		Secrets:  f.secrets,
		Budgets:  f.budgets,
		Connectors: map[string]execution.Connector{
			"mock-low":       f.low,
			"mock-sensitive": f.sensitive,
		},
		Tokens: execution.StaticTokenVerifier{Tokens: map[string]execution.TenantContext{
			tokenA: ctxA,
			tokenB: ctxB,
		}},
	}
	return f
}

func openServiceAt(t *testing.T, path string, f *fakes, opts ...execution.Option) *execution.Service {
	t.Helper()
	allOpts := append([]execution.Option{execution.WithForbiddenValues(secretSentinel)}, opts...)
	svc, err := execution.Open(path, f.deps, allOpts...)
	if err != nil {
		t.Fatalf("execution.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	return svc
}

func openService(t *testing.T, f *fakes, opts ...execution.Option) (*execution.Service, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "poc3.db")
	return openServiceAt(t, path, f, opts...), path
}

// tamperStepField updates a column on tool_steps_proto via a raw second
// connection (simulates post-approval ledger tampering).
func tamperStepField(t *testing.T, path, stepID, column, value string) {
	t.Helper()
	for attempt := 0; attempt < 50; attempt++ {
		db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatalf("tamper open: %v", err)
		}
		_, err = db.Exec(fmt.Sprintf("UPDATE tool_steps_proto SET %s = ? WHERE id = ?", column), value, stepID)
		_ = db.Close()
		if err == nil {
			return
		}
	}
	t.Fatalf("tamper %s on %s kept failing (locked)", column, stepID)
}

func queryStepIDByKey(t *testing.T, path, tenantID, idemKey string) string {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatalf("query open: %v", err)
	}
	defer func() { _ = db.Close() }()
	var id string
	if err := db.QueryRow("SELECT id FROM tool_steps_proto WHERE tenant_id = ? AND idempotency_key = ?", tenantID, idemKey).Scan(&id); err != nil {
		t.Fatalf("query step id: %v", err)
	}
	return id
}

func sensArgs() map[string]any {
	return map[string]any{"to": "client@example.test", "body": "hello"}
}
