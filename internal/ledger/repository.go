package ledger

import (
	"encoding/json"
	"fmt"

	"portops/internal/domain"
	"portops/internal/storage"
)

// Repository wraps the storage engine for reconciliation persistence.
type Repository struct {
	store *storage.Engine
}

func NewRepository(store *storage.Engine) *Repository {
	return &Repository{store: store}
}

func (r *Repository) Save(recon *domain.ReconciliationStatement) error {
	data, err := json.Marshal(recon)
	if err != nil {
		return fmt.Errorf("marshal recon: %w", err)
	}
	indices := map[string]string{
		"bill_id":   recon.BillID,
		"ship_op":   recon.ShipOperatorID,
		"status":    string(recon.Status),
		"recon_num": recon.ReconNumber,
	}
	return r.store.Put("reconciliations", recon.ID, data, indices)
}

func (r *Repository) GetByID(id string) (*domain.ReconciliationStatement, error) {
	data, err := r.store.Get("reconciliations", id)
	if err != nil {
		return nil, err
	}
	var recon domain.ReconciliationStatement
	if err := json.Unmarshal(data, &recon); err != nil {
		return nil, fmt.Errorf("unmarshal recon: %w", err)
	}
	return &recon, nil
}

func (r *Repository) GetByBillID(billID string) (*domain.ReconciliationStatement, error) {
	result, err := r.store.Query("reconciliations", storage.QueryOpts{
		IndexName:  "bill_id",
		IndexValue: billID,
		Limit:      1,
	})
	if err != nil {
		return nil, err
	}
	if len(result.Records) == 0 {
		return nil, fmt.Errorf("%w: recon for bill %s", domain.ErrNotFound, billID)
	}
	var recon domain.ReconciliationStatement
	if err := json.Unmarshal(result.Records[0].Value, &recon); err != nil {
		return nil, fmt.Errorf("unmarshal recon: %w", err)
	}
	return &recon, nil
}

func (r *Repository) ListByStatus(status domain.ReconStatus, limit int, cursor string) ([]*domain.ReconciliationStatement, string, bool, error) {
	result, err := r.store.Query("reconciliations", storage.QueryOpts{
		IndexName:  "status",
		IndexValue: string(status),
		Limit:      limit,
		Cursor:     cursor,
	})
	if err != nil {
		return nil, "", false, err
	}
	var recons []*domain.ReconciliationStatement
	for _, rec := range result.Records {
		var recon domain.ReconciliationStatement
		if err := json.Unmarshal(rec.Value, &recon); err != nil {
			continue
		}
		recons = append(recons, &recon)
	}
	return recons, result.NextCursor, result.HasMore, nil
}

func (r *Repository) ListByShipOperator(opID string, limit int, cursor string) ([]*domain.ReconciliationStatement, string, bool, error) {
	result, err := r.store.Query("reconciliations", storage.QueryOpts{
		IndexName:  "ship_op",
		IndexValue: opID,
		Limit:      limit,
		Cursor:     cursor,
	})
	if err != nil {
		return nil, "", false, err
	}
	var recons []*domain.ReconciliationStatement
	for _, rec := range result.Records {
		var recon domain.ReconciliationStatement
		if err := json.Unmarshal(rec.Value, &recon); err != nil {
			continue
		}
		recons = append(recons, &recon)
	}
	return recons, result.NextCursor, result.HasMore, nil
}

func (r *Repository) ListAll(limit int, cursor string) ([]*domain.ReconciliationStatement, string, bool, error) {
	result, err := r.store.Query("reconciliations", storage.QueryOpts{
		Limit:  limit,
		Cursor: cursor,
	})
	if err != nil {
		return nil, "", false, err
	}
	var recons []*domain.ReconciliationStatement
	for _, rec := range result.Records {
		var recon domain.ReconciliationStatement
		if err := json.Unmarshal(rec.Value, &recon); err != nil {
			continue
		}
		recons = append(recons, &recon)
	}
	return recons, result.NextCursor, result.HasMore, nil
}

func (r *Repository) Delete(id string) error {
	return r.store.Delete("reconciliations", id)
}
