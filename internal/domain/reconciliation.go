package domain

import "time"

// ReconStatus represents the lifecycle of a reconciliation statement.
type ReconStatus string

const (
	ReconOpen        ReconStatus = "open"
	ReconDisputed    ReconStatus = "disputed"
	ReconAdjudicated ReconStatus = "adjudicated"
	ReconClosed      ReconStatus = "closed"
)

// ReconciliationStatement pairs a bill with its dispute/adjudication history.
type ReconciliationStatement struct {
	ID                string      `json:"id"`
	ReconNumber       string      `json:"recon_number"`
	BillID            string      `json:"bill_id"`
	BillNumber        string      `json:"bill_number"`
	ShipOperatorID    string      `json:"ship_operator_id"`
	Status            ReconStatus `json:"status"`
	DisputeReason     string      `json:"dispute_reason,omitempty"`
	DisputedBy        string      `json:"disputed_by,omitempty"`
	AdjudicationBy    string      `json:"adjudication_by,omitempty"`
	AdjudicationNote  string      `json:"adjudication_note,omitempty"`
	AdjudicatedAmount string      `json:"adjudicated_amount,omitempty"`
	SchemaVersion     int         `json:"schema_version"`
	CreatedAt         time.Time   `json:"created_at"`
	DisputedAt        *time.Time  `json:"disputed_at,omitempty"`
	AdjudicatedAt     *time.Time  `json:"adjudicated_at,omitempty"`
	ClosedAt          *time.Time  `json:"closed_at,omitempty"`
}

// CanAdjudicate reports whether the reconciliation can be adjudicated.
func (r *ReconciliationStatement) CanAdjudicate() bool {
	return r.Status == ReconDisputed
}

// CanClose reports whether the reconciliation can be closed.
func (r *ReconciliationStatement) CanClose() bool {
	return r.Status == ReconOpen || r.Status == ReconAdjudicated
}

// Validate checks required fields.
func (r *ReconciliationStatement) Validate() error {
	if r.ReconNumber == "" {
		return ValidationErr("recon_number", "must not be empty")
	}
	if r.BillID == "" {
		return ValidationErr("bill_id", "must not be empty")
	}
	if r.ShipOperatorID == "" {
		return ValidationErr("ship_operator_id", "must not be empty")
	}
	return nil
}
