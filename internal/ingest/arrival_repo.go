package ingest

import (
	"encoding/json"
	"fmt"

	"portops/internal/domain"
	"portops/internal/storage"
)

// ArrivalRepository persists arrival declarations.
type ArrivalRepository struct {
	store *storage.Engine
}

func NewArrivalRepository(store *storage.Engine) *ArrivalRepository {
	return &ArrivalRepository{store: store}
}

func (r *ArrivalRepository) Save(a *domain.ArrivalDeclaration) error {
	data, err := json.Marshal(a)
	if err != nil {
		return fmt.Errorf("marshal arrival: %w", err)
	}
	indices := map[string]string{
		"ship_op":  a.ShipOperatorID,
		"ship_voy": a.ArrivalKey(),
		"status":   string(a.Status),
	}
	return r.store.Put("arrivals", a.ID, data, indices)
}

func (r *ArrivalRepository) GetByID(id string) (*domain.ArrivalDeclaration, error) {
	data, err := r.store.Get("arrivals", id)
	if err != nil {
		return nil, err
	}
	var a domain.ArrivalDeclaration
	if err := json.Unmarshal(data, &a); err != nil {
		return nil, fmt.Errorf("unmarshal arrival: %w", err)
	}
	return &a, nil
}

// GetByShipVoyage implements billing.ArrivalReader.
func (r *ArrivalRepository) GetByShipVoyage(shipName, voyage string) (*domain.ArrivalDeclaration, error) {
	result, err := r.store.Query("arrivals", storage.QueryOpts{
		IndexName:  "ship_voy",
		IndexValue: shipName + "/" + voyage,
		Limit:      1,
	})
	if err != nil {
		return nil, err
	}
	if len(result.Records) == 0 {
		return nil, fmt.Errorf("%w: arrival for %s/%s", domain.ErrNotFound, shipName, voyage)
	}
	var a domain.ArrivalDeclaration
	if err := json.Unmarshal(result.Records[0].Value, &a); err != nil {
		return nil, fmt.Errorf("unmarshal arrival: %w", err)
	}
	return &a, nil
}

func (r *ArrivalRepository) ListByShipOperator(opID string, limit int, cursor string) ([]*domain.ArrivalDeclaration, string, bool, error) {
	result, err := r.store.Query("arrivals", storage.QueryOpts{
		IndexName:  "ship_op",
		IndexValue: opID,
		Limit:      limit,
		Cursor:     cursor,
	})
	if err != nil {
		return nil, "", false, err
	}
	var arrivals []*domain.ArrivalDeclaration
	for _, rec := range result.Records {
		var a domain.ArrivalDeclaration
		if err := json.Unmarshal(rec.Value, &a); err != nil {
			continue
		}
		arrivals = append(arrivals, &a)
	}
	return arrivals, result.NextCursor, result.HasMore, nil
}

func (r *ArrivalRepository) ListAll(limit int, cursor string) ([]*domain.ArrivalDeclaration, string, bool, error) {
	result, err := r.store.Query("arrivals", storage.QueryOpts{
		Limit:  limit,
		Cursor: cursor,
	})
	if err != nil {
		return nil, "", false, err
	}
	var arrivals []*domain.ArrivalDeclaration
	for _, rec := range result.Records {
		var a domain.ArrivalDeclaration
		if err := json.Unmarshal(rec.Value, &a); err != nil {
			continue
		}
		arrivals = append(arrivals, &a)
	}
	return arrivals, result.NextCursor, result.HasMore, nil
}

func (r *ArrivalRepository) Delete(id string) error {
	return r.store.Delete("arrivals", id)
}
