package tariff

import (
	"encoding/json"
	"fmt"
	"strconv"

	"portops/internal/domain"
	"portops/internal/storage"
)

// Repository wraps the storage engine for type-safe tariff access.
type Repository struct {
	store *storage.Engine
}

func NewRepository(store *storage.Engine) *Repository {
	return &Repository{store: store}
}

func (r *Repository) Save(t *domain.TariffVersion) error {
	data, err := json.Marshal(t)
	if err != nil {
		return fmt.Errorf("marshal tariff: %w", err)
	}
	indices := map[string]string{
		"rate_type": string(t.RateType),
		"status":    string(t.Status),
		"version":   strconv.Itoa(t.VersionNumber),
	}
	return r.store.Put("tariffs", t.ID, data, indices)
}

func (r *Repository) GetByID(id string) (*domain.TariffVersion, error) {
	data, err := r.store.Get("tariffs", id)
	if err != nil {
		return nil, err
	}
	var t domain.TariffVersion
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("unmarshal tariff: %w", err)
	}
	return &t, nil
}

func (r *Repository) GetByRateType(rateType domain.RateType) ([]*domain.TariffVersion, error) {
	result, err := r.store.Query("tariffs", storage.QueryOpts{
		IndexName:  "rate_type",
		IndexValue: string(rateType),
		Limit:      100,
	})
	if err != nil {
		return nil, err
	}
	var tariffs []*domain.TariffVersion
	for _, rec := range result.Records {
		var t domain.TariffVersion
		if err := json.Unmarshal(rec.Value, &t); err != nil {
			continue
		}
		tariffs = append(tariffs, &t)
	}
	return tariffs, nil
}

func (r *Repository) GetActiveByRateType(rateType domain.RateType) (*domain.TariffVersion, error) {
	tariffs, err := r.GetByRateType(rateType)
	if err != nil {
		return nil, err
	}
	for _, t := range tariffs {
		if t.Status == domain.TariffActive {
			return t, nil
		}
	}
	return nil, fmt.Errorf("%w: no active tariff for %s", domain.ErrNotFound, rateType)
}

func (r *Repository) ListAll() ([]*domain.TariffVersion, error) {
	result, err := r.store.Query("tariffs", storage.QueryOpts{Limit: 200})
	if err != nil {
		return nil, err
	}
	var tariffs []*domain.TariffVersion
	for _, rec := range result.Records {
		var t domain.TariffVersion
		if err := json.Unmarshal(rec.Value, &t); err != nil {
			continue
		}
		tariffs = append(tariffs, &t)
	}
	return tariffs, nil
}

func (r *Repository) ListByStatus(status domain.TariffStatus) ([]*domain.TariffVersion, error) {
	result, err := r.store.Query("tariffs", storage.QueryOpts{
		IndexName:  "status",
		IndexValue: string(status),
		Limit:      200,
	})
	if err != nil {
		return nil, err
	}
	var tariffs []*domain.TariffVersion
	for _, rec := range result.Records {
		var t domain.TariffVersion
		if err := json.Unmarshal(rec.Value, &t); err != nil {
			continue
		}
		tariffs = append(tariffs, &t)
	}
	return tariffs, nil
}

func (r *Repository) Delete(id string) error {
	return r.store.Delete("tariffs", id)
}
