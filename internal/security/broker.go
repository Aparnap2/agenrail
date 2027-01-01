package security

import (
	"errors"
	"sync"
)

// Event is one realtime fixture event, tenant-stamped by the publisher's
// trusted context (never by payload claims).
type Event struct {
	TenantID string
	Topic    string
	Payload  string
}

// Subscription is a tenant-bound realtime subscription. The tenant binding
// comes from the trusted Context at Subscribe time; caller-supplied tenant
// hints are ignored.
type Subscription struct {
	tenant string
	topic  string
	ch     chan Event
	once   sync.Once
	broker *Broker
	mu     sync.Mutex
	closed bool
}

// Broker is the Gate 2 realtime authorization fixture: delivery is filtered
// by the subscription's trusted tenant at publish time (repository-level
// check, not a UI filter). Production PocketBase realtime authorization
// (collection rules + auth hooks) is Gate 3.
type Broker struct {
	mu   sync.Mutex
	subs map[*Subscription]bool
}

// NewBroker creates an empty broker.
func NewBroker() *Broker {
	return &Broker{subs: map[*Subscription]bool{}}
}

// Subscribe binds a subscription to tc.TenantID and topic. Empty tenant
// contexts fail closed. requestedTenant is accepted only to prove it is
// ignored: the binding always uses tc.
func (b *Broker) Subscribe(tc Context, topic, requestedTenant string) (*Subscription, error) {
	if err := tc.RequireTenant(); err != nil {
		return nil, err
	}
	_ = requestedTenant // deliberately ignored: identity is server-derived
	sub := &Subscription{tenant: tc.TenantID, topic: topic, ch: make(chan Event, 64), broker: b}
	b.mu.Lock()
	b.subs[sub] = true
	b.mu.Unlock()
	return sub, nil
}

// Publish sends event to same-tenant subscribers of the topic. The event's
// tenant is taken from the publisher's trusted context.
func (b *Broker) Publish(tc Context, topic, payload string) error {
	if err := tc.RequireTenant(); err != nil {
		return err
	}
	event := Event{TenantID: tc.TenantID, Topic: topic, Payload: payload}
	b.mu.Lock()
	defer b.mu.Unlock()
	for sub := range b.subs {
		if sub.tenant != tc.TenantID || sub.topic != topic {
			continue
		}
		select {
		case sub.ch <- event:
		default:
			// Slow consumer: drop for this fixture rather than block publishers.
		}
	}
	return nil
}

// PublishAsOwner sends an owner-authorized event to one tenant's
// subscribers. Non-owner contexts are refused.
func (b *Broker) PublishAsOwner(tc Context, tenantID, topic, payload string) error {
	if err := tc.RequireTenant(); err != nil {
		return err
	}
	if !tc.Owner {
		return ErrNotOwner
	}
	if tenantID == "" {
		return errors.New("security: target tenant is required")
	}
	event := Event{TenantID: tenantID, Topic: topic, Payload: payload}
	b.mu.Lock()
	defer b.mu.Unlock()
	for sub := range b.subs {
		if sub.tenant != tenantID || sub.topic != topic {
			continue
		}
		select {
		case sub.ch <- event:
		default:
		}
	}
	return nil
}

// Events returns the subscription's delivery channel.
func (s *Subscription) Events() <-chan Event { return s.ch }

// Tenant returns the bound tenant (trusted, from Subscribe).
func (s *Subscription) Tenant() string { return s.tenant }

// Close unsubscribes and closes the delivery channel (idempotent).
func (s *Subscription) Close() {
	s.once.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		s.broker.mu.Lock()
		delete(s.broker.subs, s)
		s.broker.mu.Unlock()
		close(s.ch)
	})
}
