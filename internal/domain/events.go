package domain

import "time"

// EventType identifies what kind of change occurred.
type EventType string

const (
	EventArrivalRegistered      EventType = "arrival.registered"
	EventArrivalConfirmed       EventType = "arrival.confirmed"
	EventMeasurementDelivered   EventType = "measurement.delivered"
	EventMeasurementReordered   EventType = "measurement.reordered"
	EventMeasurementQuarantined EventType = "measurement.quarantined"
	EventTariffActivated        EventType = "tariff.activated"
	EventTariffSuperseded       EventType = "tariff.superseded"
	EventBillGenerated          EventType = "bill.generated"
	EventBillSubmitted          EventType = "bill.submitted"
	EventBillConfirmed          EventType = "bill.confirmed"
	EventBillDisputed           EventType = "bill.disputed"
	EventBillAdjudicated        EventType = "bill.adjudicated"
	EventBillReversed           EventType = "bill.reversed"
	EventDisputeTimeout         EventType = "dispute.timeout"
	EventBacklogAlert           EventType = "backlog.alert"
)

// Event is the unit of data pushed to subscribers.
type Event struct {
	Seq        int64     `json:"seq"`
	Type       EventType `json:"type"`
	EntityType string    `json:"entity_type"`
	EntityID   string    `json:"entity_id"`
	Payload    any       `json:"payload"`
	Timestamp  time.Time `json:"timestamp"`
	TraceID    string    `json:"trace_id,omitempty"`
}

// EventForBillType maps a bill status to the corresponding event type.
func EventForBillStatus(status BillStatus) EventType {
	switch status {
	case BillPendingReview:
		return EventBillSubmitted
	case BillConfirmed:
		return EventBillConfirmed
	case BillDisputed:
		return EventBillDisputed
	case BillAdjudicated:
		return EventBillAdjudicated
	case BillReversed:
		return EventBillReversed
	default:
		return EventBillGenerated
	}
}
