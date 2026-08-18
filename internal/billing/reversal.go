package billing

import (
	"fmt"
	"time"

	"portops/internal/clock"
	"portops/internal/domain"
	"portops/internal/idgen"
	"portops/internal/logging"
)

// ReversalService handles bill reversal and offset operations.
type ReversalService struct {
	repo   *Repository
	pricer *Pricer
	idgen  *idgen.Generator
	clock  clock.Clock
	logger *logging.Logger
}

func NewReversalService(repo *Repository, pricer *Pricer,
	ig *idgen.Generator, clk clock.Clock, logger *logging.Logger) *ReversalService {
	return &ReversalService{
		repo:   repo,
		pricer: pricer,
		idgen:  ig,
		clock:  clk,
		logger: logger,
	}
}

// CreateReversalBill creates an offset bill that negates an existing bill.
// The original bill must be confirmed or adjudicated.
func (rs *ReversalService) CreateReversalBill(originalID, reversedBy, reason string) (*domain.Bill, error) {
	original, err := rs.repo.GetByID(originalID)
	if err != nil {
		return nil, fmt.Errorf("get original bill: %w", err)
	}
	if !original.CanBeReversed() {
		return nil, fmt.Errorf("%w: cannot reverse bill in status %s",
			domain.ErrBillNotConfirmed, original.Status)
	}

	// Negate the total
	negatedTotal, err := rs.pricer.ReverseTotal(original.TotalAmount)
	if err != nil {
		return nil, fmt.Errorf("reverse total: %w", err)
	}

	// Create reversal lines (negated)
	var reversalLines []domain.BillLineItem
	for _, line := range original.LineItems {
		negatedLineTotal, err := rs.pricer.ReverseTotal(line.LineTotal)
		if err != nil {
			return nil, fmt.Errorf("reverse line total: %w", err)
		}
		rl := line
		rl.LineTotal = negatedLineTotal
		rl.SlipNumber = "REV-" + line.SlipNumber
		reversalLines = append(reversalLines, rl)
	}

	now := rs.clock.Now()
	reversal := &domain.Bill{
		ID:              rs.idgen.NewID("bill"),
		BillNumber:      rs.idgen.NewBillNumber("REV", int(now.UnixNano()%10000)),
		ShipOperatorID:  original.ShipOperatorID,
		ShipName:        original.ShipName,
		VoyageNumber:    original.VoyageNumber,
		LineItems:       reversalLines,
		TotalAmount:     negatedTotal,
		Currency:        original.Currency,
		TariffSnapshot:  original.TariffSnapshot,
		BillingPeriod:   original.BillingPeriod,
		NightOTDeclared: original.NightOTDeclared,
		Status:          domain.BillDraft,
		GeneratedBy:     reversedBy,
		SchemaVersion:   2,
		CreatedAt:       now,
	}

	if err := rs.repo.Save(reversal); err != nil {
		return nil, fmt.Errorf("save reversal bill: %w", err)
	}

	// Mark original as reversed
	original.Status = domain.BillReversed
	original.ReversedAt = &now
	if err := rs.repo.Save(original); err != nil {
		return nil, fmt.Errorf("mark original reversed: %w", err)
	}

	rs.logger.Info().Str("original", originalID).Str("reversal", reversal.ID).
		Str("reversed_by", reversedBy).Str("reason", reason).
		Msg("reversal bill created")
	return reversal, nil
}

// CheckDisputeTimeout checks for bills that have been disputed beyond the
// dispute window and marks them for adjudication timeout.
func (rs *ReversalService) CheckDisputeTimeout(timeoutSeconds int) ([]string, error) {
	bills, _, _, err := rs.repo.ListByStatus(domain.BillDisputed, 10000, "")
	if err != nil {
		return nil, fmt.Errorf("list disputed bills: %w", err)
	}

	var timedOut []string
	now := rs.clock.Now()
	timeout := time.Duration(timeoutSeconds) * time.Second

	for _, bill := range bills {
		if bill.DisputedAt == nil {
			continue
		}
		if now.Sub(*bill.DisputedAt) > timeout {
			bill.Status = domain.BillAdjudicated
			bill.AdjudicationResult = "timeout_auto_adjudicate"
			bill.AdjudicatedAt = &now
			if err := rs.repo.Save(bill); err != nil {
				rs.logger.Error().Err(err).Str("bill_id", bill.ID).
					Msg("failed to save timed-out bill")
				continue
			}
			timedOut = append(timedOut, bill.ID)
			rs.logger.Warn().Str("bill_id", bill.ID).
				Msg("dispute timed out, auto-adjudicated")
		}
	}
	return timedOut, nil
}
