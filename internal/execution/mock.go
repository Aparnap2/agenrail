package execution

import (
	"context"
	"sync"
)

// MockBehavior selects a deterministic mock provider behavior.
type MockBehavior int

const (
	// MockSuccess records one side effect and returns success.
	MockSuccess MockBehavior = iota
	// MockDeterministicError records a failed outcome, no side effect.
	MockDeterministicError
	// MockAmbiguousAfterSideEffect records the side effect, then fails
	// ambiguously (timeout after acceptance). Status reports succeeded.
	MockAmbiguousAfterSideEffect
	// MockAmbiguousNoSideEffect fails ambiguously with no recorded outcome.
	// Status reports unknown.
	MockAmbiguousNoSideEffect
	// MockBlock waits for Release (or ctx) before succeeding. Used to prove
	// no DB transaction is held during the provider call.
	MockBlock
)

// MockConnector is a deterministic PROTOTYPE connector for POC 3 tests. It
// dedupes side effects by idempotency key (provider-side idempotency), counts
// calls, and must never persist Call.SecretValue.
type MockConnector struct {
	id       string
	behavior MockBehavior

	mu          sync.Mutex
	calls       int
	sideEffects map[string]int
	outcomes    map[string]ProviderStatus
	results     map[string]Result
	lastCall    Call

	entered   chan struct{}
	release   chan struct{}
	enterOnce sync.Once
}

// NewMockConnector creates a mock connector with the given behavior.
func NewMockConnector(id string, behavior MockBehavior) *MockConnector {
	return &MockConnector{
		id:          id,
		behavior:    behavior,
		sideEffects: map[string]int{},
		outcomes:    map[string]ProviderStatus{},
		results:     map[string]Result{},
		entered:     make(chan struct{}),
		release:     make(chan struct{}),
	}
}

// ID implements Connector.
func (m *MockConnector) ID() string { return m.id }

// Entered is closed when the first Call begins (blocking-behavior sync).
func (m *MockConnector) Entered() <-chan struct{} { return m.entered }

// Release unblocks a MockBlock call.
func (m *MockConnector) Release() { close(m.release) }

// Calls returns how many times Call was invoked.
func (m *MockConnector) Calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

// SideEffectCount returns how many side effects were recorded for a key
// (provider dedupe makes this 0 or 1).
func (m *MockConnector) SideEffectCount(key string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sideEffects[key]
}

// LastCall returns the most recent call (secret value excluded by tests
// asserting it is never persisted by the service; the mock itself keeps it
// only in memory intentionally so tests can verify redaction paths never
// echo it into stored results).
func (m *MockConnector) LastCall() Call {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastCall
}

// SetBehavior changes behavior for subsequent calls (fault-matrix tests).
func (m *MockConnector) SetBehavior(b MockBehavior) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.behavior = b
}

// Call implements Connector.
func (m *MockConnector) Call(ctx context.Context, call Call) (Result, error) {
	m.enterOnce.Do(func() { close(m.entered) })
	m.mu.Lock()
	m.calls++
	m.lastCall = call
	behavior := m.behavior
	// Provider-side dedupe: a repeated key returns the recorded outcome
	// without a second side effect.
	if prior, ok := m.results[call.IdempotencyKey]; ok {
		m.mu.Unlock()
		return prior, nil
	}
	if status, ok := m.outcomes[call.IdempotencyKey]; ok && status == ProviderFailed {
		m.mu.Unlock()
		return Result{}, &ProviderError{Deterministic: true, Message: "provider previously rejected this idempotency key"}
	}
	m.mu.Unlock()

	switch behavior {
	case MockBlock:
		select {
		case <-m.release:
		case <-ctx.Done():
			return Result{}, &ProviderError{Ambiguous: true, Message: "call cancelled while blocked"}
		}
		return m.succeed(call), nil
	case MockDeterministicError:
		m.mu.Lock()
		m.outcomes[call.IdempotencyKey] = ProviderFailed
		m.mu.Unlock()
		return Result{}, &ProviderError{Deterministic: true, Message: "provider rejected request (deterministic)"}
	case MockAmbiguousAfterSideEffect:
		result := m.succeed(call)
		_ = result
		return Result{}, &ProviderError{Ambiguous: true, Message: "provider timeout after accepting request"}
	case MockAmbiguousNoSideEffect:
		return Result{}, &ProviderError{Ambiguous: true, Message: "provider timeout before accepting request"}
	default: // MockSuccess
		return m.succeed(call), nil
	}
}

func (m *MockConnector) succeed(call Call) Result {
	result := Result{
		Summary: "ok:" + call.ToolName,
		Data:    map[string]any{"tool": call.ToolName, "idempotency_key": call.IdempotencyKey},
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sideEffects[call.IdempotencyKey]++
	m.outcomes[call.IdempotencyKey] = ProviderSucceeded
	m.results[call.IdempotencyKey] = result
	return result
}

// Status implements Connector.
func (m *MockConnector) Status(_ context.Context, idempotencyKey string) (ProviderStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if status, ok := m.outcomes[idempotencyKey]; ok {
		return status, nil
	}
	return ProviderUnknown, nil
}

var _ Connector = (*MockConnector)(nil)
