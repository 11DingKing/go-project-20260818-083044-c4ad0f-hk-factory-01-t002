package ingest

import (
	"encoding/json"
	"fmt"

	"portops/internal/billing"
	"portops/internal/domain"

	"portops/internal/storage"
)

// MeasurementRepository persists operation measurements.
// It implements billing.MeasurementReader and billing.ShipVoyageReader.
type MeasurementRepository struct {
	store *storage.Engine
}

func NewMeasurementRepository(store *storage.Engine) *MeasurementRepository {
	return &MeasurementRepository{store: store}
}

func (r *MeasurementRepository) Save(m *domain.OperationMeasurement) error {
	data, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("marshal measurement: %w", err)
	}
	indices := map[string]string{
		"slip":     m.SlipNumber,
		"ship_voy": m.ArrivalKey(),
		"terminal": m.TerminalOpID,
		"status":   string(m.Status),
		"billed":   fmt.Sprintf("%v", m.Status == domain.MeasurementBilled),
	}
	return r.store.Put("measurements", m.ID, data, indices)
}

func (r *MeasurementRepository) GetByID(id string) (*domain.OperationMeasurement, error) {
	data, err := r.store.Get("measurements", id)
	if err != nil {
		return nil, err
	}
	var m domain.OperationMeasurement
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("unmarshal measurement: %w", err)
	}
	return &m, nil
}

func (r *MeasurementRepository) GetBySlipNumber(slip string) (*domain.OperationMeasurement, error) {
	result, err := r.store.Query("measurements", storage.QueryOpts{
		IndexName:  "slip",
		IndexValue: slip,
		Limit:      1,
	})
	if err != nil {
		return nil, err
	}
	if len(result.Records) == 0 {
		return nil, fmt.Errorf("%w: slip %s", domain.ErrNotFound, slip)
	}
	var m domain.OperationMeasurement
	if err := json.Unmarshal(result.Records[0].Value, &m); err != nil {
		return nil, fmt.Errorf("unmarshal measurement: %w", err)
	}
	return &m, nil
}

// GetByShipVoyage implements billing.MeasurementReader.
func (r *MeasurementRepository) GetByShipVoyage(shipName, voyage string) ([]*domain.OperationMeasurement, error) {
	result, err := r.store.Query("measurements", storage.QueryOpts{
		IndexName:  "ship_voy",
		IndexValue: shipName + "/" + voyage,
		Limit:      1000,
	})
	if err != nil {
		return nil, err
	}
	var measurements []*domain.OperationMeasurement
	for _, rec := range result.Records {
		var m domain.OperationMeasurement
		if err := json.Unmarshal(rec.Value, &m); err != nil {
			continue
		}
		measurements = append(measurements, &m)
	}
	return measurements, nil
}

// GetUnbilledByShipVoyage returns measurements not yet billed for a ship/voyage.
func (r *MeasurementRepository) GetUnbilledByShipVoyage(shipName, voyage string) ([]*domain.OperationMeasurement, error) {
	result, err := r.store.Query("measurements", storage.QueryOpts{
		IndexName:  "ship_voy",
		IndexValue: shipName + "/" + voyage,
		Limit:      1000,
	})
	if err != nil {
		return nil, err
	}
	var measurements []*domain.OperationMeasurement
	for _, rec := range result.Records {
		var m domain.OperationMeasurement
		if err := json.Unmarshal(rec.Value, &m); err != nil {
			continue
		}
		if m.Status != domain.MeasurementBilled {
			measurements = append(measurements, &m)
		}
	}
	return measurements, nil
}

// IsBilled checks whether a slip has already been billed.
func (r *MeasurementRepository) IsBilled(slipNumber string) (bool, error) {
	m, err := r.GetBySlipNumber(slipNumber)
	if err != nil {
		return false, nil // not found = not billed
	}
	return m.Status == domain.MeasurementBilled, nil
}

// MarkBilled marks a measurement as billed (implements billing.MeasurementReader).
func (r *MeasurementRepository) MarkBilled(id string, billID string) error {
	m, err := r.GetByID(id)
	if err != nil {
		return err
	}
	m.Status = domain.MeasurementBilled
	return r.Save(m)
}

// ListUnbilledShipVoyages returns distinct ship/voyage pairs with unbilled measurements.
func (r *MeasurementRepository) ListUnbilledShipVoyages() ([]billing.ShipVoyage, error) {
	// Query all measurements and group by ship/voyage
	result, err := r.store.Query("measurements", storage.QueryOpts{Limit: 100000})
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var pairs []billing.ShipVoyage
	for _, rec := range result.Records {
		var m domain.OperationMeasurement
		if err := json.Unmarshal(rec.Value, &m); err != nil {
			continue
		}
		if m.Status == domain.MeasurementBilled {
			continue
		}
		key := m.ShipName + "/" + m.VoyageNumber
		if seen[key] {
			continue
		}
		seen[key] = true
		pairs = append(pairs, billing.ShipVoyage{
			ShipName:       m.ShipName,
			VoyageNumber:   m.VoyageNumber,
			ShipOperatorID: r.deriveOperatorID(&m),
		})
	}
	return pairs, nil
}

func (r *MeasurementRepository) deriveOperatorID(m *domain.OperationMeasurement) string {
	// In production, this would come from the arrival declaration.
	// For now, derive from ship name + voyage.
	return m.ShipName + "-" + m.VoyageNumber
}

// ListAll returns all measurements (paginated).
func (r *MeasurementRepository) ListAll(limit int, cursor string) ([]*domain.OperationMeasurement, string, bool, error) {
	result, err := r.store.Query("measurements", storage.QueryOpts{
		Limit:  limit,
		Cursor: cursor,
	})
	if err != nil {
		return nil, "", false, err
	}
	var measurements []*domain.OperationMeasurement
	for _, rec := range result.Records {
		var m domain.OperationMeasurement
		if err := json.Unmarshal(rec.Value, &m); err != nil {
			continue
		}
		measurements = append(measurements, &m)
	}
	return measurements, result.NextCursor, result.HasMore, nil
}

// Delete removes a measurement.
func (r *MeasurementRepository) Delete(id string) error {
	return r.store.Delete("measurements", id)
}
