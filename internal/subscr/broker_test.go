package subscr

import (
	"context"
	"testing"
	"time"

	"portops/internal/clock"
	"portops/internal/domain"
	"portops/internal/logging"
)

func newTestBroker(t *testing.T) (*Broker, clock.Clock) {
	t.Helper()
	clk := clock.Real()
	logger := logging.New("error", "json")
	return NewBroker(100, clk, logger), clk
}

func TestBroker_PublishAndReceive(t *testing.T) {
	broker, _ := newTestBroker(t)
	defer broker.Close()

	sub, err := broker.Subscribe("client-1", 0, nil)
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}

	broker.Publish(domain.EventBillGenerated, "bill", "bill-1", map[string]string{"amount": "100"})

	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()

	event, err := WaitForEvent(ctx, sub, 0)
	if err != nil {
		t.Fatalf("WaitForEvent: %v", err)
	}

	if event.Type != domain.EventBillGenerated {
		t.Fatalf("expected event type %s, got %s", domain.EventBillGenerated, event.Type)
	}
	if event.EntityID != "bill-1" {
		t.Fatalf("expected entity_id bill-1, got %s", event.EntityID)
	}
}

func TestBroker_LatestOffset(t *testing.T) {
	broker, _ := newTestBroker(t)
	defer broker.Close()

	initial := broker.LatestOffset()
	if initial != 0 {
		t.Fatalf("expected initial offset 0, got %d", initial)
	}

	broker.Publish(domain.EventBillConfirmed, "bill", "bill-1", nil)

	after := broker.LatestOffset()
	if after != 1 {
		t.Fatalf("expected offset 1 after publish, got %d", after)
	}
}

func TestBroker_SubscribeFromOffset(t *testing.T) {
	broker, _ := newTestBroker(t)
	defer broker.Close()

	// Publish 3 events before subscribing
	broker.Publish(domain.EventBillGenerated, "bill", "bill-1", nil)
	broker.Publish(domain.EventBillSubmitted, "bill", "bill-2", nil)
	broker.Publish(domain.EventBillConfirmed, "bill", "bill-3", nil)

	// Subscribe from offset 1 (should receive events 2 and 3)
	sub, err := broker.Subscribe("client-2", 1, nil)
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()

	event, err := WaitForEvent(ctx, sub, 0)
	if err != nil {
		t.Fatalf("WaitForEvent: %v", err)
	}

	// First event should be seq=2 (bill-2)
	if event.Seq != 2 {
		t.Fatalf("expected seq 2, got %d", event.Seq)
	}
	if event.EntityID != "bill-2" {
		t.Fatalf("expected entity_id bill-2, got %s", event.EntityID)
	}
}

func TestBroker_TopicFilter(t *testing.T) {
	broker, _ := newTestBroker(t)
	defer broker.Close()

	// Subscribe only to bill.confirmed events
	topics := []domain.EventType{domain.EventBillConfirmed}
	sub, err := broker.Subscribe("client-3", 0, topics)
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}

	// Publish different event types
	broker.Publish(domain.EventBillGenerated, "bill", "bill-1", nil)
	broker.Publish(domain.EventBillConfirmed, "bill", "bill-2", nil)

	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()

	event, err := WaitForEvent(ctx, sub, 0)
	if err != nil {
		t.Fatalf("WaitForEvent: %v", err)
	}

	// Should only receive the confirmed event
	if event.Type != domain.EventBillConfirmed {
		t.Fatalf("expected only confirmed event, got %s", event.Type)
	}
}

func TestBroker_MultipleSubscribers(t *testing.T) {
	broker, _ := newTestBroker(t)
	defer broker.Close()

	sub1, _ := broker.Subscribe("client-a", 0, nil)
	sub2, _ := broker.Subscribe("client-b", 0, nil)

	if broker.SubscriberCount() != 2 {
		t.Fatalf("expected 2 subscribers, got %d", broker.SubscriberCount())
	}

	broker.Publish(domain.EventBillGenerated, "bill", "bill-1", nil)

	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()

	event1, err := WaitForEvent(ctx, sub1, 0)
	if err != nil {
		t.Fatalf("sub1 WaitForEvent: %v", err)
	}
	if event1.EntityID != "bill-1" {
		t.Fatalf("sub1: expected bill-1, got %s", event1.EntityID)
	}

	event2, err := WaitForEvent(ctx, sub2, 0)
	if err != nil {
		t.Fatalf("sub2 WaitForEvent: %v", err)
	}
	if event2.EntityID != "bill-1" {
		t.Fatalf("sub2: expected bill-1, got %s", event2.EntityID)
	}
}

func TestBroker_Unsubscribe(t *testing.T) {
	broker, _ := newTestBroker(t)
	defer broker.Close()

	sub, _ := broker.Subscribe("client-4", 0, nil)
	if broker.SubscriberCount() != 1 {
		t.Fatalf("expected 1 subscriber, got %d", broker.SubscriberCount())
	}

	broker.Unsubscribe(sub.ID())

	if broker.SubscriberCount() != 0 {
		t.Fatalf("expected 0 subscribers after unsubscribe, got %d", broker.SubscriberCount())
	}
}

func TestBroker_EventsSince(t *testing.T) {
	broker, _ := newTestBroker(t)
	defer broker.Close()

	broker.Publish(domain.EventBillGenerated, "bill", "bill-1", nil)
	broker.Publish(domain.EventBillConfirmed, "bill", "bill-2", nil)
	broker.Publish(domain.EventBillReversed, "bill", "bill-3", nil)

	events := broker.EventsSince(1)
	if len(events) != 2 {
		t.Fatalf("expected 2 events since offset 1, got %d", len(events))
	}
}

func TestBroker_SubscriptionOffset(t *testing.T) {
	broker, _ := newTestBroker(t)
	defer broker.Close()

	sub, _ := broker.Subscribe("client-5", 0, nil)

	broker.Publish(domain.EventBillGenerated, "bill", "bill-1", nil)

	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()
	_, _ = WaitForEvent(ctx, sub, 0)

	if sub.Offset() != 1 {
		t.Fatalf("expected offset 1 after receiving event, got %d", sub.Offset())
	}
}

func TestOffsetStore(t *testing.T) {
	store := NewOffsetStore()

	store.Set("client-1", 42)
	if store.Get("client-1") != 42 {
		t.Fatalf("expected 42, got %d", store.Get("client-1"))
	}

	store.Set("client-1", 50)
	if store.Get("client-1") != 50 {
		t.Fatalf("expected 50, got %d", store.Get("client-1"))
	}

	store.Delete("client-1")
	if store.Get("client-1") != 0 {
		t.Fatalf("expected 0 after delete, got %d", store.Get("client-1"))
	}
}
