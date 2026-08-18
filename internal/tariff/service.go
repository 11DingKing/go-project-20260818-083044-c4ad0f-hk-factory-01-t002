package tariff

import (
	"fmt"
	"time"

	"portops/internal/clock"
	"portops/internal/domain"
	"portops/internal/idgen"
	"portops/internal/logging"
	"portops/internal/version"
)

// Service manages tariff version lifecycle and historical compatibility.
type Service struct {
	repo     *Repository
	idgen    *idgen.Generator
	clock    clock.Clock
	logger   *logging.Logger
	registry *version.Registry
}

func NewService(repo *Repository, ig *idgen.Generator, clk clock.Clock, logger *logging.Logger) *Service {
	return &Service{
		repo:     repo,
		idgen:    ig,
		clock:    clk,
		logger:   logger,
		registry: version.DefaultRegistry(),
	}
}

// Create drafts a new tariff version.
func (s *Service) Create(rateType domain.RateType, unitPrice, currency string,
	effectiveFrom time.Time, maintainedBy string) (*domain.TariffVersion, error) {
	versionNum := s.nextVersionNumber(rateType)
	t := &domain.TariffVersion{
		ID:            s.idgen.NewID("tariff"),
		VersionNumber: versionNum,
		RateType:      rateType,
		UnitPrice:     unitPrice,
		Currency:      currency,
		EffectiveFrom: effectiveFrom,
		Status:        domain.TariffDraft,
		MaintainedBy:  maintainedBy,
		SchemaVersion: int(version.Current),
		CreatedAt:     s.clock.Now(),
	}
	if err := t.Validate(); err != nil {
		return nil, fmt.Errorf("validate tariff: %w", err)
	}
	if err := s.repo.Save(t); err != nil {
		return nil, fmt.Errorf("save tariff: %w", err)
	}
	s.logger.Info().Str("tariff_id", t.ID).Int("version", t.VersionNumber).
		Msg("tariff version created")
	return t, nil
}

// Activate promotes a draft tariff to active, superseding any previous active version.
func (s *Service) Activate(id, actorID string) (*domain.TariffVersion, error) {
	t, err := s.repo.GetByID(id)
	if err != nil {
		return nil, fmt.Errorf("get tariff: %w", err)
	}
	if t.Status != domain.TariffDraft {
		return nil, fmt.Errorf("%w: tariff %s is %s, not draft",
			domain.ErrIllegalTransition, id, t.Status)
	}

	// Supersede any existing active tariff for the same rate type
	existing, err := s.repo.GetActiveByRateType(t.RateType)
	if err == nil && existing != nil && existing.ID != t.ID {
		now := s.clock.Now()
		existing.Status = domain.TariffSuperseded
		existing.EffectiveTo = &now
		if err := s.repo.Save(existing); err != nil {
			return nil, fmt.Errorf("supersede old tariff: %w", err)
		}
		s.logger.Info().Str("old_id", existing.ID).
			Msg("previous tariff version superseded")
	}

	now := s.clock.Now()
	t.Status = domain.TariffActive
	t.ActivatedAt = &now
	if err := s.repo.Save(t); err != nil {
		return nil, fmt.Errorf("save active tariff: %w", err)
	}
	s.logger.Info().Str("tariff_id", t.ID).Str("activated_by", actorID).
		Msg("tariff version activated")
	return t, nil
}

// GetByID retrieves a tariff version.
func (s *Service) GetByID(id string) (*domain.TariffVersion, error) {
	return s.repo.GetByID(id)
}

// GetActiveForRateType returns the active tariff for a rate type.
func (s *Service) GetActiveForRateType(rateType domain.RateType) (*domain.TariffVersion, error) {
	return s.repo.GetActiveByRateType(rateType)
}

// ListAll returns all tariff versions.
func (s *Service) ListAll() ([]*domain.TariffVersion, error) {
	return s.repo.ListAll()
}

// ListByStatus returns tariff versions filtered by status.
func (s *Service) ListByStatus(status domain.TariffStatus) ([]*domain.TariffVersion, error) {
	return s.repo.ListByStatus(status)
}

// GetEffectiveAt returns the tariff that was in effect at a given time.
func (s *Service) GetEffectiveAt(rateType domain.RateType, at time.Time) (*domain.TariffVersion, error) {
	tariffs, err := s.repo.GetByRateType(rateType)
	if err != nil {
		return nil, err
	}
	for _, t := range tariffs {
		if t.IsEffectiveAt(at) {
			return t, nil
		}
	}
	return nil, fmt.Errorf("%w: no tariff for %s at %v", domain.ErrNotFound, rateType, at)
}

func (s *Service) nextVersionNumber(rateType domain.RateType) int {
	tariffs, err := s.repo.GetByRateType(rateType)
	if err != nil || len(tariffs) == 0 {
		return 1
	}
	max := 0
	for _, t := range tariffs {
		if t.VersionNumber > max {
			max = t.VersionNumber
		}
	}
	return max + 1
}

// MigrateIfNeeded upgrades a tariff record to the current schema version.
func (s *Service) MigrateIfNeeded(data []byte, fromVersion int) ([]byte, error) {
	if fromVersion >= int(version.Current) {
		return data, nil
	}
	return s.registry.MigrateUp(data, version.SchemaVersion(fromVersion), version.Current)
}
