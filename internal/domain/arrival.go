package domain

import "time"

// ArrivalStatus represents the lifecycle state of an arrival declaration.
type ArrivalStatus string

const (
	ArrivalStatusRegistered ArrivalStatus = "registered"
	ArrivalStatusConfirmed  ArrivalStatus = "confirmed"
	ArrivalStatusCancelled  ArrivalStatus = "cancelled"
)

// ArrivalDeclaration is filed by the ship operator when a vessel reaches port.
// Long-lived: retained indefinitely for historical queries.
type ArrivalDeclaration struct {
	ID              string        `json:"id"`
	ShipName        string        `json:"ship_name"`
	VoyageNumber    string        `json:"voyage_number"`
	ShipOperatorID  string        `json:"ship_operator_id"`
	IMO             string        `json:"imo,omitempty"`
	ArrivalTime     time.Time     `json:"arrival_time"`
	BerthTime       time.Time     `json:"berth_time,omitempty"`
	DeclaredNightOT bool          `json:"declared_night_overtime"`
	NightOTStart    *time.Time    `json:"night_ot_start,omitempty"`
	NightOTEnd      *time.Time    `json:"night_ot_end,omitempty"`
	Status          ArrivalStatus `json:"status"`
	RegisteredBy    string        `json:"registered_by"`
	SchemaVersion   int           `json:"schema_version"`
	CreatedAt       time.Time     `json:"created_at"`
	UpdatedAt       time.Time     `json:"updated_at"`
}

// ArrivalKey returns a composite key for ship + voyage lookups.
func (a *ArrivalDeclaration) ArrivalKey() string {
	return a.ShipName + "/" + a.VoyageNumber
}

// CanBill checks whether night overtime billing is allowed for this arrival.
func (a *ArrivalDeclaration) CanBillNightOvertime() bool {
	return a.Status == ArrivalStatusConfirmed && a.DeclaredNightOT
}

// Validate performs basic field validation.
func (a *ArrivalDeclaration) Validate() error {
	if a.ShipName == "" {
		return ValidationErr("ship_name", "must not be empty")
	}
	if a.VoyageNumber == "" {
		return ValidationErr("voyage_number", "must not be empty")
	}
	if a.ShipOperatorID == "" {
		return ValidationErr("ship_operator_id", "must not be empty")
	}
	if a.ArrivalTime.IsZero() {
		return ValidationErr("arrival_time", "must not be zero")
	}
	if a.DeclaredNightOT && (a.NightOTStart == nil || a.NightOTEnd == nil) {
		return ValidationErr("night_ot", "start and end required when declared")
	}
	return nil
}
