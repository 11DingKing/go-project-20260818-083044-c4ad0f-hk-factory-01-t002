package billing

import (
	"fmt"
	"sync"
	"time"

	"portops/internal/clock"
	"portops/internal/domain"
	"portops/internal/logging"
)

// BatchResult records the outcome of a batch billing run.
type BatchResult struct {
	Period     string
	StartedAt  time.Time
	FinishedAt time.Time
	Generated  int
	Skipped    int
	Errors     []BatchError
}

// BatchError records a single failure during batch billing.
type BatchError struct {
	ShipName     string
	VoyageNumber string
	Error        error
}

// BatchRunner runs monthly batch bill generation.
type BatchRunner struct {
	service *Service
	clock   clock.Clock
	logger  *logging.Logger
	mu      sync.Mutex
	running bool
}

func NewBatchRunner(service *Service, clk clock.Clock, logger *logging.Logger) *BatchRunner {
	return &BatchRunner{
		service: service,
		clock:   clk,
		logger:  logger,
	}
}

// ShipVoyageReader provides the list of ship/voyage pairs that need billing.
// This is implemented by the ingest package.
type ShipVoyageReader interface {
	ListUnbilledShipVoyages() ([]ShipVoyage, error)
}

// ShipVoyage identifies a unique ship + voyage combination.
type ShipVoyage struct {
	ShipName       string
	VoyageNumber   string
	ShipOperatorID string
}

// Run executes the batch billing for the given period.
// It processes each ship/voyage independently — a failure on one
// does not affect the others.
func (br *BatchRunner) Run(period string, reader ShipVoyageReader, generatedBy string) (*BatchResult, error) {
	br.mu.Lock()
	if br.running {
		br.mu.Unlock()
		return nil, fmt.Errorf("batch already running")
	}
	br.running = true
	br.mu.Unlock()

	defer func() {
		br.mu.Lock()
		br.running = false
		br.mu.Unlock()
	}()

	result := &BatchResult{
		Period:    period,
		StartedAt: br.clock.Now(),
	}

	pairs, err := reader.ListUnbilledShipVoyages()
	if err != nil {
		result.FinishedAt = br.clock.Now()
		return result, fmt.Errorf("list unbilled ship voyages: %w", err)
	}

	for _, pair := range pairs {
		bill, err := br.service.GenerateBill(
			pair.ShipName, pair.VoyageNumber,
			pair.ShipOperatorID, period, generatedBy,
		)
		if err != nil {
			result.Errors = append(result.Errors, BatchError{
				ShipName:     pair.ShipName,
				VoyageNumber: pair.VoyageNumber,
				Error:        err,
			})
			result.Skipped++
			br.logger.Warn().Str("ship", pair.ShipName).
				Str("voyage", pair.VoyageNumber).Err(err).
				Msg("batch billing: skipped ship/voyage")
			continue
		}
		result.Generated++
		br.logger.Info().Str("bill_id", bill.ID).
			Str("ship", pair.ShipName).Str("voyage", pair.VoyageNumber).
			Msg("batch billing: bill generated")
	}

	result.FinishedAt = br.clock.Now()
	br.logger.Info().Int("generated", result.Generated).
		Int("skipped", result.Skipped).Int("errors", len(result.Errors)).
		Str("period", period).Msg("batch billing complete")
	return result, nil
}

// IsRunning reports whether a batch run is in progress.
func (br *BatchRunner) IsRunning() bool {
	br.mu.Lock()
	defer br.mu.Unlock()
	return br.running
}

// CurrentPeriod returns the billing period label for the current time.
func (br *BatchRunner) CurrentPeriod(window string) string {
	return PeriodLabel(br.clock.Now(), window)
}

// PendingBillsCount returns the number of bills awaiting review.
func (br *BatchRunner) PendingBillsCount() (int, error) {
	bills, _, _, err := br.service.ListByStatus(domain.BillPendingReview, 10000, "")
	if err != nil {
		return 0, err
	}
	return len(bills), nil
}

// DisputedBillsCount returns the number of disputed bills.
func (br *BatchRunner) DisputedBillsCount() (int, error) {
	bills, _, _, err := br.service.ListByStatus(domain.BillDisputed, 10000, "")
	if err != nil {
		return 0, err
	}
	return len(bills), nil
}
