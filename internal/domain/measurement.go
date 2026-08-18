package domain

import "time"

// MeasurementType classifies the kind of operation recorded.
type MeasurementType string

const (
	MeasurementLoading   MeasurementType = "loading"
	MeasurementUnloading MeasurementType = "unloading"
	MeasurementStorage   MeasurementType = "storage"
	MeasurementNightOT   MeasurementType = "night_overtime"
)

// MeasurementStatus tracks the lifecycle of a measurement slip.
type MeasurementStatus string

const (
	MeasurementDelivered   MeasurementStatus = "delivered"
	MeasurementReordered   MeasurementStatus = "reordered"
	MeasurementBilled      MeasurementStatus = "billed"
	MeasurementQuarantined MeasurementStatus = "quarantined"
)

// OperationMeasurement is filed by the terminal operator.
// Records container counts and event times; may arrive late or out-of-order.
type OperationMeasurement struct {
	ID              string            `json:"id"`
	SlipNumber      string            `json:"slip_number"`
	ShipName        string            `json:"ship_name"`
	VoyageNumber    string            `json:"voyage_number"`
	TerminalOpID    string            `json:"terminal_operator_id"`
	BerthID         string            `json:"berth_id,omitempty"`
	MeasurementType MeasurementType   `json:"measurement_type"`
	ContainerCount  int               `json:"container_count"`
	TEU             int               `json:"teu,omitempty"`
	EventTime       time.Time         `json:"event_time"`
	DeliveryTime    time.Time         `json:"delivery_time"`
	IsNightOvertime bool              `json:"is_night_overtime"`
	UnitPrice       string            `json:"unit_price,omitempty"`
	Status          MeasurementStatus `json:"status"`
	SubmittedBy     string            `json:"submitted_by"`
	Amended         bool              `json:"amended"`
	AmendedBy       string            `json:"amended_by,omitempty"`
	SchemaVersion   int               `json:"schema_version"`
	CreatedAt       time.Time         `json:"created_at"`
	UpdatedAt       time.Time         `json:"updated_at"`
}

// ArrivalKey returns the composite ship/voyage key.
func (m *OperationMeasurement) ArrivalKey() string {
	return m.ShipName + "/" + m.VoyageNumber
}

// IsLate reports whether this measurement arrived after a staleness threshold.
func (m *OperationMeasurement) IsLate(threshold time.Duration) bool {
	return m.DeliveryTime.Sub(m.EventTime) > threshold
}

// Validate checks required fields.
func (m *OperationMeasurement) Validate() error {
	if m.SlipNumber == "" {
		return ValidationErr("slip_number", "must not be empty")
	}
	if m.ShipName == "" {
		return ValidationErr("ship_name", "must not be empty")
	}
	if m.VoyageNumber == "" {
		return ValidationErr("voyage_number", "must not be empty")
	}
	if m.TerminalOpID == "" {
		return ValidationErr("terminal_operator_id", "must not be empty")
	}
	if m.ContainerCount < 0 {
		return ValidationErr("container_count", "must not be negative")
	}
	if m.EventTime.IsZero() {
		return ValidationErr("event_time", "must not be zero")
	}
	if m.DeliveryTime.IsZero() {
		return ValidationErr("delivery_time", "must not be zero")
	}
	return nil
}

// Before reports whether this measurement's event time precedes another's.
func (m *OperationMeasurement) Before(other *OperationMeasurement) bool {
	return m.EventTime.Before(other.EventTime)
}

// MeasurementByEventTime sorts measurements by event time (stable for equal keys).
type MeasurementByEventTime []*OperationMeasurement

func (s MeasurementByEventTime) Len() int      { return len(s) }
func (s MeasurementByEventTime) Swap(i, j int) { s[i], s[j] = s[j], s[i] }
func (s MeasurementByEventTime) Less(i, j int) bool {
	if !s[i].EventTime.Equal(s[j].EventTime) {
		return s[i].EventTime.Before(s[j].EventTime)
	}
	return s[i].SlipNumber < s[j].SlipNumber
}
