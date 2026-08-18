package ingest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"portops/internal/clock"
	"portops/internal/domain"
	"portops/internal/idgen"
	"portops/internal/logging"
)

// FileMeasurement is the JSON schema for delivery files.
type FileMeasurement struct {
	SlipNumber      string `json:"slip_number"`
	ShipName        string `json:"ship_name"`
	VoyageNumber    string `json:"voyage_number"`
	TerminalOpID    string `json:"terminal_operator_id"`
	BerthID         string `json:"berth_id,omitempty"`
	MeasurementType string `json:"measurement_type"`
	ContainerCount  int    `json:"container_count"`
	TEU             int    `json:"teu,omitempty"`
	EventTime       string `json:"event_time"`
	IsNightOvertime bool   `json:"is_night_overtime"`
	UnitPrice       string `json:"unit_price,omitempty"`
	SubmittedBy     string `json:"submitted_by,omitempty"`
}

// Scanner periodically scans the delivery directory for new measurement files.
type Scanner struct {
	dir           string
	measRepo      *MeasurementRepository
	quarantine    *Quarantine
	idgen         *idgen.Generator
	clock         clock.Clock
	logger        *logging.Logger
	mu            sync.Mutex
	processed     map[string]bool // track processed files
	scanCount     int
	mu2           sync.RWMutex
	lateThreshold time.Duration
}

func NewScanner(dir string, measRepo *MeasurementRepository, quarantine *Quarantine,
	ig *idgen.Generator, clk clock.Clock, logger *logging.Logger) *Scanner {
	return &Scanner{
		dir:           dir,
		measRepo:      measRepo,
		quarantine:    quarantine,
		idgen:         ig,
		clock:         clk,
		logger:        logger,
		processed:     make(map[string]bool),
		lateThreshold: 72 * time.Hour, // 3 days late threshold
	}
}

// SetLateThreshold overrides the default late threshold.
func (s *Scanner) SetLateThreshold(d time.Duration) {
	s.mu2.Lock()
	defer s.mu2.Unlock()
	s.lateThreshold = d
}

// ScanOnce performs a single scan of the delivery directory.
// Returns the number of files processed.
func (s *Scanner) ScanOnce() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scanCount++

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("scan delivery dir: %w", err)
	}

	processed := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if s.processed[name] {
			continue
		}
		path := filepath.Join(s.dir, name)

		count, err := s.processFile(path, name)
		if err != nil {
			s.logger.Error().Err(err).Str("file", name).
				Msg("failed to process delivery file")
			if _, qErr := s.quarantine.MoveToQuarantine(path, err.Error()); qErr != nil {
				s.logger.Error().Err(qErr).Str("file", name).
					Msg("failed to quarantine file")
			}
			continue
		}
		s.processed[name] = true
		processed += count

		// Remove the file after successful processing
		_ = os.Remove(path)
	}

	return processed, nil
}

func (s *Scanner) processFile(path, name string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, fmt.Errorf("read file %s: %w", name, err)
	}

	var fileMeas []FileMeasurement
	if err := json.Unmarshal(data, &fileMeas); err != nil {
		// Try single measurement
		var single FileMeasurement
		if err2 := json.Unmarshal(data, &single); err2 != nil {
			return 0, fmt.Errorf("parse file %s: %w", name, err)
		}
		fileMeas = []FileMeasurement{single}
	}

	count := 0
	for _, fm := range fileMeas {
		m, err := s.fileToMeasurement(fm)
		if err != nil {
			s.logger.Warn().Err(err).Str("slip", fm.SlipNumber).
				Msg("invalid measurement in file")
			continue
		}

		// Idempotency: check if slip already exists
		existing, err := s.measRepo.GetBySlipNumber(m.SlipNumber)
		if err == nil && existing != nil {
			s.logger.Info().Str("slip", m.SlipNumber).
				Msg("duplicate slip delivery, skipping")
			continue
		}

		if err := m.Validate(); err != nil {
			s.logger.Warn().Err(err).Str("slip", m.SlipNumber).
				Msg("invalid measurement")
			continue
		}

		if err := s.measRepo.Save(m); err != nil {
			return count, fmt.Errorf("save measurement: %w", err)
		}
		count++
	}

	return count, nil
}

func (s *Scanner) fileToMeasurement(fm FileMeasurement) (*domain.OperationMeasurement, error) {
	eventTime, err := time.Parse(time.RFC3339, fm.EventTime)
	if err != nil {
		return nil, fmt.Errorf("parse event_time %s: %w", fm.EventTime, err)
	}

	mType := domain.MeasurementType(fm.MeasurementType)
	switch mType {
	case domain.MeasurementLoading, domain.MeasurementUnloading,
		domain.MeasurementStorage, domain.MeasurementNightOT:
	default:
		return nil, fmt.Errorf("unknown measurement type: %s", fm.MeasurementType)
	}

	now := s.clock.Now()
	m := &domain.OperationMeasurement{
		ID:              s.idgen.NewID("meas"),
		SlipNumber:      fm.SlipNumber,
		ShipName:        fm.ShipName,
		VoyageNumber:    fm.VoyageNumber,
		TerminalOpID:    fm.TerminalOpID,
		BerthID:         fm.BerthID,
		MeasurementType: mType,
		ContainerCount:  fm.ContainerCount,
		TEU:             fm.TEU,
		EventTime:       eventTime,
		DeliveryTime:    now,
		IsNightOvertime: fm.IsNightOvertime,
		UnitPrice:       fm.UnitPrice,
		Status:          domain.MeasurementDelivered,
		SubmittedBy:     fm.SubmittedBy,
		SchemaVersion:   1,
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	// Mark as reordered if late
	if m.IsLate(s.lateThreshold) {
		m.Status = domain.MeasurementReordered
	}

	return m, nil
}

// ScanCount returns the total number of scans performed.
func (s *Scanner) ScanCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scanCount
}

// ProcessedFiles returns the count of processed files.
func (s *Scanner) ProcessedFiles() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.processed)
}

// MarkProcessed manually marks a file as processed (for testing).
func (s *Scanner) MarkProcessed(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.processed[name] = true
}

// IsProcessed checks if a file has been processed.
func (s *Scanner) IsProcessed(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.processed[name]
}
