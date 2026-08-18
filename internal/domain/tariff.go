package domain

import "time"

// TariffStatus represents the lifecycle of a tariff version.
type TariffStatus string

const (
	TariffDraft      TariffStatus = "draft"
	TariffActive     TariffStatus = "active"
	TariffSuperseded TariffStatus = "superseded"
)

// RateType identifies which operation a tariff rate applies to.
type RateType string

const (
	RateLoading       RateType = "loading"
	RateUnloading     RateType = "unloading"
	RateStorage       RateType = "storage"
	RateNightOvertime RateType = "night_overtime"
	RateTugAssist     RateType = "tug_assist"
	RatePilotage      RateType = "pilotage"
)

// DiscountRule defines a conditional discount on a tariff line.
type DiscountRule struct {
	Name       string `json:"name"`
	MinTEU     int    `json:"min_teu,omitempty"`
	Percentage string `json:"percentage"` // e.g. "5" for 5%
}

// TariffVersion is maintained by the port tariff office.
// When a new version becomes active, the previous one is superseded.
// Bills already confirmed are not affected by later tariff changes.
type TariffVersion struct {
	ID            string         `json:"id"`
	VersionNumber int            `json:"version_number"`
	RateType      RateType       `json:"rate_type"`
	UnitPrice     string         `json:"unit_price"` // decimal as string
	Currency      string         `json:"currency"`
	EffectiveFrom time.Time      `json:"effective_from"`
	EffectiveTo   *time.Time     `json:"effective_to,omitempty"`
	Status        TariffStatus   `json:"status"`
	DiscountRules []DiscountRule `json:"discount_rules,omitempty"`
	MaintainedBy  string         `json:"maintained_by"`
	SchemaVersion int            `json:"schema_version"`
	CreatedAt     time.Time      `json:"created_at"`
	ActivatedAt   *time.Time     `json:"activated_at,omitempty"`
}

// IsEffectiveAt reports whether this tariff version is in effect at the given time.
func (t *TariffVersion) IsEffectiveAt(at time.Time) bool {
	if t.Status != TariffActive {
		return false
	}
	if at.Before(t.EffectiveFrom) {
		return false
	}
	if t.EffectiveTo != nil && !at.Before(*t.EffectiveTo) {
		return false
	}
	return true
}

// AppliesTo checks whether this tariff covers the given measurement type.
func (t *TariffVersion) AppliesTo(mt MeasurementType) bool {
	switch t.RateType {
	case RateLoading:
		return mt == MeasurementLoading
	case RateUnloading:
		return mt == MeasurementUnloading
	case RateStorage:
		return mt == MeasurementStorage
	case RateNightOvertime:
		return mt == MeasurementNightOT
	case RateTugAssist, RatePilotage:
		return false // separate billing, not per-container
	}
	return false
}

// Validate checks required fields.
func (t *TariffVersion) Validate() error {
	if t.VersionNumber <= 0 {
		return ValidationErr("version_number", "must be positive")
	}
	if t.UnitPrice == "" {
		return ValidationErr("unit_price", "must not be empty")
	}
	if t.Currency == "" {
		return ValidationErr("currency", "must not be empty")
	}
	if t.EffectiveFrom.IsZero() {
		return ValidationErr("effective_from", "must not be zero")
	}
	return nil
}
