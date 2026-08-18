package billing

import (
	"encoding/json"
	"fmt"

	"portops/internal/domain"
	"portops/internal/storage"
)

// Repository wraps the storage engine for bill persistence.
type Repository struct {
	store *storage.Engine
}

func NewRepository(store *storage.Engine) *Repository {
	return &Repository{store: store}
}

func (r *Repository) Save(b *domain.Bill) error {
	data, err := json.Marshal(b)
	if err != nil {
		return fmt.Errorf("marshal bill: %w", err)
	}
	indices := map[string]string{
		"ship_op":  b.ShipOperatorID,
		"status":   string(b.Status),
		"period":   b.BillingPeriod,
		"ship_voy": b.ShipName + "/" + b.VoyageNumber,
		"bill_num": b.BillNumber,
	}
	return r.store.Put("bills", b.ID, data, indices)
}

func (r *Repository) GetByID(id string) (*domain.Bill, error) {
	data, err := r.store.Get("bills", id)
	if err != nil {
		return nil, err
	}
	var b domain.Bill
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("unmarshal bill: %w", err)
	}
	return &b, nil
}

func (r *Repository) GetByBillNumber(num string) (*domain.Bill, error) {
	result, err := r.store.Query("bills", storage.QueryOpts{
		IndexName:  "bill_num",
		IndexValue: num,
		Limit:      1,
	})
	if err != nil {
		return nil, err
	}
	if len(result.Records) == 0 {
		return nil, fmt.Errorf("%w: bill %s", domain.ErrNotFound, num)
	}
	var b domain.Bill
	if err := json.Unmarshal(result.Records[0].Value, &b); err != nil {
		return nil, fmt.Errorf("unmarshal bill: %w", err)
	}
	return &b, nil
}

func (r *Repository) ListByShipOperator(opID string, limit int, cursor string) ([]*domain.Bill, string, bool, error) {
	result, err := r.store.Query("bills", storage.QueryOpts{
		IndexName:  "ship_op",
		IndexValue: opID,
		Limit:      limit,
		Cursor:     cursor,
	})
	if err != nil {
		return nil, "", false, err
	}
	var bills []*domain.Bill
	for _, rec := range result.Records {
		var b domain.Bill
		if err := json.Unmarshal(rec.Value, &b); err != nil {
			continue
		}
		bills = append(bills, &b)
	}
	return bills, result.NextCursor, result.HasMore, nil
}

func (r *Repository) ListByStatus(status domain.BillStatus, limit int, cursor string) ([]*domain.Bill, string, bool, error) {
	result, err := r.store.Query("bills", storage.QueryOpts{
		IndexName:  "status",
		IndexValue: string(status),
		Limit:      limit,
		Cursor:     cursor,
	})
	if err != nil {
		return nil, "", false, err
	}
	var bills []*domain.Bill
	for _, rec := range result.Records {
		var b domain.Bill
		if err := json.Unmarshal(rec.Value, &b); err != nil {
			continue
		}
		bills = append(bills, &b)
	}
	return bills, result.NextCursor, result.HasMore, nil
}

func (r *Repository) ListByPeriod(period string, limit int, cursor string) ([]*domain.Bill, string, bool, error) {
	result, err := r.store.Query("bills", storage.QueryOpts{
		IndexName:  "period",
		IndexValue: period,
		Limit:      limit,
		Cursor:     cursor,
	})
	if err != nil {
		return nil, "", false, err
	}
	var bills []*domain.Bill
	for _, rec := range result.Records {
		var b domain.Bill
		if err := json.Unmarshal(rec.Value, &b); err != nil {
			continue
		}
		bills = append(bills, &b)
	}
	return bills, result.NextCursor, result.HasMore, nil
}

func (r *Repository) ListByShipVoyage(shipName, voyage string) ([]*domain.Bill, error) {
	result, err := r.store.Query("bills", storage.QueryOpts{
		IndexName:  "ship_voy",
		IndexValue: shipName + "/" + voyage,
		Limit:      100,
	})
	if err != nil {
		return nil, err
	}
	var bills []*domain.Bill
	for _, rec := range result.Records {
		var b domain.Bill
		if err := json.Unmarshal(rec.Value, &b); err != nil {
			continue
		}
		bills = append(bills, &b)
	}
	return bills, nil
}

func (r *Repository) Delete(id string) error {
	return r.store.Delete("bills", id)
}
