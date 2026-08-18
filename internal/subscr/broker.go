package subscr

import (
	"context"
	"fmt"
	"sync"
	"time"

	"portops/internal/clock"
	"portops/internal/domain"
	"portops/internal/logging"
)

// Subscription represents a single subscriber's stream.
type Subscription struct {
	id       string
	clientID string
	ch       chan domain.Event
	offset   int64
	mu       sync.Mutex
	closed   bool
	topics   map[domain.EventType]bool // empty = all topics
}

// Broker manages event subscriptions and publishes events to subscribers.
// Events are stored in an in-memory ring buffer indexed by sequence number,
// allowing clients to resume from any offset after disconnecting.
type Broker struct {
	mu          sync.RWMutex
	subscribers map[string]*Subscription
	events      []domain.Event
	maxBuffer   int
	seq         int64
	clock       clock.Clock
	logger      *logging.Logger
}

func NewBroker(maxBuffer int, clk clock.Clock, logger *logging.Logger) *Broker {
	return &Broker{
		subscribers: make(map[string]*Subscription),
		events:      make([]domain.Event, 0, maxBuffer),
		maxBuffer:   maxBuffer,
		clock:       clk,
		logger:      logger,
	}
}

// Publish adds an event to the buffer and notifies all matching subscribers.
func (b *Broker) Publish(eventType domain.EventType, entityType, entityID string, payload any) domain.Event {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.seq++
	event := domain.Event{
		Seq:        b.seq,
		Type:       eventType,
		EntityType: entityType,
		EntityID:   entityID,
		Payload:    payload,
		Timestamp:  b.clock.Now(),
	}

	b.events = append(b.events, event)
	// Trim buffer if it exceeds max
	if len(b.events) > b.maxBuffer {
		b.events = b.events[len(b.events)-b.maxBuffer:]
	}

	// Notify subscribers
	for _, sub := range b.subscribers {
		if !sub.matches(event.Type) {
			continue
		}
		sub.deliver(event)
	}

	return event
}

// Subscribe creates a new subscription starting from the given offset.
// If offset > 0, events from that offset are replayed first.
func (b *Broker) Subscribe(clientID string, offset int64, topics []domain.EventType) (*Subscription, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	sub := &Subscription{
		id:       fmt.Sprintf("sub-%d-%s", b.seq+1, clientID),
		clientID: clientID,
		ch:       make(chan domain.Event, 256),
		offset:   offset,
		topics:   make(map[domain.EventType]bool),
	}
	for _, t := range topics {
		sub.topics[t] = true
	}

	b.subscribers[sub.id] = sub

	// Replay events from offset
	b.replayToSubscriber(sub, offset)

	b.logger.Info().Str("sub_id", sub.id).Str("client", clientID).
		Int64("offset", offset).Msg("subscriber connected")
	return sub, nil
}

func (b *Broker) replayToSubscriber(sub *Subscription, fromOffset int64) {
	for _, event := range b.events {
		if event.Seq <= fromOffset {
			continue
		}
		if !sub.matches(event.Type) {
			continue
		}
		sub.deliver(event)
	}
}

// Unsubscribe removes a subscription.
func (b *Broker) Unsubscribe(subID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	sub, ok := b.subscribers[subID]
	if !ok {
		return
	}
	sub.close()
	delete(b.subscribers, subID)
	b.logger.Info().Str("sub_id", subID).Msg("subscriber disconnected")
}

// SubscriberCount returns the number of active subscribers.
func (b *Broker) SubscriberCount() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subscribers)
}

// LatestOffset returns the latest event sequence number.
func (b *Broker) LatestOffset() int64 {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.seq
}

// EventsSince returns events with seq > offset (for catch-up).
func (b *Broker) EventsSince(offset int64) []domain.Event {
	b.mu.RLock()
	defer b.mu.RUnlock()
	var result []domain.Event
	for _, e := range b.events {
		if e.Seq > offset {
			result = append(result, e)
		}
	}
	return result
}

// Close shuts down the broker and all subscriptions.
func (b *Broker) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, sub := range b.subscribers {
		sub.close()
	}
	b.subscribers = make(map[string]*Subscription)
}

// Subscription methods ------------------------------------------------------

func (s *Subscription) matches(t domain.EventType) bool {
	if len(s.topics) == 0 {
		return true
	}
	return s.topics[t]
}

func (s *Subscription) deliver(event domain.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	select {
	case s.ch <- event:
		s.offset = event.Seq
	default:
		// Buffer full — drop oldest by draining one
		select {
		case <-s.ch:
		default:
		}
		s.ch <- event
		s.offset = event.Seq
	}
}

// Channel returns the event channel for this subscription.
func (s *Subscription) Channel() <-chan domain.Event {
	return s.ch
}

// Offset returns the last consumed sequence number.
func (s *Subscription) Offset() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.offset
}

// ID returns the subscription ID.
func (s *Subscription) ID() string { return s.id }

// ClientID returns the client identifier.
func (s *Subscription) ClientID() string { return s.clientID }

func (s *Subscription) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	close(s.ch)
}

// WaitForEvent blocks until an event is available or context is cancelled.
func WaitForEvent(ctx context.Context, sub *Subscription, timeout time.Duration) (domain.Event, error) {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	select {
	case event, ok := <-sub.Channel():
		if !ok {
			return domain.Event{}, fmt.Errorf("subscription closed")
		}
		return event, nil
	case <-ctx.Done():
		return domain.Event{}, ctx.Err()
	}
}
