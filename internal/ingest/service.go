package ingest

import (
	"fmt"
	"time"

	"portops/internal/clock"
	"portops/internal/domain"
	"portops/internal/idgen"
	"portops/internal/logging"
	"portops/internal/storage"
)

// Service ties together arrival registration, measurement submission,
// delivery scanning, and out-of-order reordering.
type Service struct {
	arrivalRepo *ArrivalRepository
	measRepo    *MeasurementRepository
	scanner     *Scanner
	quarantine  *Quarantine
	clock       clock.Clock
	idgen       *idgen.Generator
	logger      *logging.Logger
}

func NewService(store *storage.Engine, ig *idgen.Generator, clk clock.Clock,
	logger *logging.Logger, deliveryDir, quarantineDir string) *Service {
	arrivalRepo := NewArrivalRepository(store)
	measRepo := NewMeasurementRepository(store)
	quarantine := NewQuarantine(quarantineDir, clk, logger)
	scanner := NewScanner(deliveryDir, measRepo, quarantine, ig, clk, logger)
	return &Service{
		arrivalRepo: arrivalRepo,
		measRepo:    measRepo,
		scanner:     scanner,
		quarantine:  quarantine,
		clock:       clk,
		idgen:       ig,
		logger:      logger,
	}
}

// RegisterArrival creates and persists a new arrival declaration.
func (s *Service) RegisterArrival(shipName, voyage, shipOpID, imo string,
	arrivalTime time.Time, declaredNightOT bool,
	nightOTStart, nightOTEnd *time.Time, registeredBy string) (*domain.ArrivalDeclaration, error) {

	a := &domain.ArrivalDeclaration{
		ID:              s.idgen.NewID("arrival"),
		ShipName:        shipName,
		VoyageNumber:    voyage,
		ShipOperatorID:  shipOpID,
		IMO:             imo,
		ArrivalTime:     arrivalTime,
		DeclaredNightOT: declaredNightOT,
		NightOTStart:    nightOTStart,
		NightOTEnd:      nightOTEnd,
		Status:          domain.ArrivalStatusRegistered,
		RegisteredBy:    registeredBy,
		SchemaVersion:   1,
		CreatedAt:       s.clock.Now(),
		UpdatedAt:       s.clock.Now(),
	}

	if err := a.Validate(); err != nil {
		return nil, fmt.Errorf("validate arrival: %w", err)
	}

	if err := s.arrivalRepo.Save(a); err != nil {
		return nil, fmt.Errorf("save arrival: %w", err)
	}

	s.logger.Info().Str("arrival_id", a.ID).Str("ship", shipName).
		Str("voyage", voyage).Msg("arrival registered")
	return a, nil
}

// ConfirmArrival transitions an arrival to confirmed status.
func (s *Service) ConfirmArrival(id string) (*domain.ArrivalDeclaration, error) {
	a, err := s.arrivalRepo.GetByID(id)
	if err != nil {
		return nil, fmt.Errorf("get arrival: %w", err)
	}
	if a.Status != domain.ArrivalStatusRegistered {
		return nil, fmt.Errorf("%w: %s→confirmed", domain.ErrIllegalTransition, a.Status)
	}
	a.Status = domain.ArrivalStatusConfirmed
	a.UpdatedAt = s.clock.Now()
	if err := s.arrivalRepo.Save(a); err != nil {
		return nil, fmt.Errorf("save arrival: %w", err)
	}
	return a, nil
}

// SubmitMeasurement directly submits a measurement (not via file scanning).
func (s *Service) SubmitMeasurement(m *domain.OperationMeasurement) (*domain.OperationMeasurement, error) {
	// Idempotency: check for duplicate slip
	existing, err := s.measRepo.GetBySlipNumber(m.SlipNumber)
	if err == nil && existing != nil {
		return nil, fmt.Errorf("%w: slip %s", domain.ErrDuplicateSlip, m.SlipNumber)
	}

	m.ID = s.idgen.NewID("meas")
	m.DeliveryTime = s.clock.Now()
	m.Status = domain.MeasurementDelivered
	m.SchemaVersion = 1
	m.CreatedAt = s.clock.Now()
	m.UpdatedAt = m.CreatedAt

	if err := m.Validate(); err != nil {
		return nil, fmt.Errorf("validate measurement: %w", err)
	}

	if err := s.measRepo.Save(m); err != nil {
		return nil, fmt.Errorf("save measurement: %w", err)
	}

	s.logger.Info().Str("meas_id", m.ID).Str("slip", m.SlipNumber).
		Str("ship", m.ShipName).Str("voyage", m.VoyageNumber).
		Msg("measurement submitted")
	return m, nil
}

// AmendMeasurement allows the terminal operator to amend a measurement.
func (s *Service) AmendMeasurement(id, amendedBy string,
	containerCount int, teu int, unitPrice string) (*domain.OperationMeasurement, error) {
	m, err := s.measRepo.GetByID(id)
	if err != nil {
		return nil, fmt.Errorf("get measurement: %w", err)
	}
	if m.Status == domain.MeasurementBilled {
		return nil, fmt.Errorf("cannot amend billed measurement")
	}
	m.ContainerCount = containerCount
	m.TEU = teu
	m.UnitPrice = unitPrice
	m.Amended = true
	m.AmendedBy = amendedBy
	m.UpdatedAt = s.clock.Now()
	if err := s.measRepo.Save(m); err != nil {
		return nil, fmt.Errorf("save amended measurement: %w", err)
	}
	return m, nil
}

// ScanDeliveryDir runs a single scan of the delivery directory.
func (s *Service) ScanDeliveryDir() (int, error) {
	return s.scanner.ScanOnce()
}

// Scanner returns the underlying scanner.
func (s *Service) Scanner() *Scanner { return s.scanner }

// ArrivalRepo returns the arrival repository.
func (s *Service) ArrivalRepo() *ArrivalRepository { return s.arrivalRepo }

// MeasRepo returns the measurement repository.
func (s *Service) MeasRepo() *MeasurementRepository { return s.measRepo }

// Quarantine returns the quarantine manager.
func (s *Service) Quarantine() *Quarantine { return s.quarantine }
