package ledger

import (
	"fmt"

	"portops/internal/clock"
	"portops/internal/domain"
	"portops/internal/idgen"
	"portops/internal/logging"
)

// BillReader provides read access to bills (implemented by billing service).
type BillReader interface {
	GetByID(id string) (*domain.Bill, error)
}

// BillWriter provides write access to bills.
type BillWriter interface {
	SaveBill(bill *domain.Bill) error
}

// Service manages bill lifecycle and reconciliation.
type Service struct {
	repo    *Repository
	sm      *domain.BillStateMachine
	idgen   *idgen.Generator
	clock   clock.Clock
	logger  *logging.Logger
	billRdr BillReader
	billWtr BillWriter
}

func NewService(repo *Repository, ig *idgen.Generator, clk clock.Clock, logger *logging.Logger) *Service {
	return &Service{
		repo:   repo,
		sm:     domain.NewBillStateMachine(),
		idgen:  ig,
		clock:  clk,
		logger: logger,
	}
}

func (s *Service) SetBillReader(r BillReader) { s.billRdr = r }
func (s *Service) SetBillWriter(w BillWriter) { s.billWtr = w }

// StateMachine returns the bill state machine (for introspection).
func (s *Service) StateMachine() *domain.BillStateMachine { return s.sm }

// DisputeBill transitions a bill to disputed and creates a reconciliation statement.
func (s *Service) DisputeBill(billID, disputedBy, reason string) (*domain.ReconciliationStatement, error) {
	if s.billRdr == nil {
		return nil, fmt.Errorf("bill reader not set")
	}
	bill, err := s.billRdr.GetByID(billID)
	if err != nil {
		return nil, fmt.Errorf("get bill: %w", err)
	}
	if !bill.CanBeDisputed() {
		return nil, fmt.Errorf("%w: %s→disputed", domain.ErrIllegalTransition, bill.Status)
	}

	// Transition via state machine
	_, err = s.sm.Transition(bill.Status, domain.BillDisputed)
	if err != nil {
		return nil, fmt.Errorf("state machine: %w", err)
	}

	now := s.clock.Now()
	bill.Status = domain.BillDisputed
	bill.DisputeReason = reason
	bill.DisputedAt = &now

	if s.billWtr != nil {
		if err := s.billWtr.SaveBill(bill); err != nil {
			return nil, fmt.Errorf("save disputed bill: %w", err)
		}
	}

	// Create reconciliation statement
	recon := &domain.ReconciliationStatement{
		ID:             s.idgen.NewID("recon"),
		ReconNumber:    s.idgen.NewReconNumber("DISP", int(now.UnixNano()%10000)),
		BillID:         bill.ID,
		BillNumber:     bill.BillNumber,
		ShipOperatorID: bill.ShipOperatorID,
		Status:         domain.ReconDisputed,
		DisputeReason:  reason,
		DisputedBy:     disputedBy,
		SchemaVersion:  1,
		CreatedAt:      now,
		DisputedAt:     &now,
	}

	if err := s.repo.Save(recon); err != nil {
		return nil, fmt.Errorf("save recon: %w", err)
	}

	s.logger.Info().Str("bill_id", billID).Str("recon_id", recon.ID).
		Str("disputed_by", disputedBy).Msg("bill disputed")
	return recon, nil
}

// AdjudicateDispute resolves a disputed bill.
func (s *Service) AdjudicateDispute(reconID, adjudicatedBy, note, result string) (*domain.ReconciliationStatement, error) {
	if s.billRdr == nil {
		return nil, fmt.Errorf("bill reader not set")
	}
	recon, err := s.repo.GetByID(reconID)
	if err != nil {
		return nil, fmt.Errorf("get recon: %w", err)
	}
	if !recon.CanAdjudicate() {
		return nil, fmt.Errorf("%w: cannot adjudicate recon in status %s",
			domain.ErrIllegalTransition, recon.Status)
	}

	bill, err := s.billRdr.GetByID(recon.BillID)
	if err != nil {
		return nil, fmt.Errorf("get bill: %w", err)
	}

	now := s.clock.Now()
	recon.Status = domain.ReconAdjudicated
	recon.AdjudicationBy = adjudicatedBy
	recon.AdjudicationNote = note
	recon.AdjudicatedAt = &now

	// Transition bill based on adjudication result
	var targetStatus domain.BillStatus
	switch result {
	case "uphold":
		targetStatus = domain.BillConfirmed
	case "overturn":
		targetStatus = domain.BillReversed
	default:
		targetStatus = domain.BillAdjudicated
	}

	if s.sm.CanTransition(bill.Status, targetStatus) {
		bill.Status = targetStatus
		bill.AdjudicationResult = result
		bill.AdjudicatedAt = &now
		if s.billWtr != nil {
			if err := s.billWtr.SaveBill(bill); err != nil {
				return nil, fmt.Errorf("save adjudicated bill: %w", err)
			}
		}
	} else {
		bill.Status = domain.BillAdjudicated
		bill.AdjudicationResult = result
		bill.AdjudicatedAt = &now
		if s.billWtr != nil {
			if err := s.billWtr.SaveBill(bill); err != nil {
				return nil, fmt.Errorf("save adjudicated bill: %w", err)
			}
		}
	}

	if err := s.repo.Save(recon); err != nil {
		return nil, fmt.Errorf("save adjudicated recon: %w", err)
	}

	s.logger.Info().Str("recon_id", reconID).Str("result", result).
		Str("adjudicated_by", adjudicatedBy).Msg("dispute adjudicated")
	return recon, nil
}

// GetReconByID retrieves a reconciliation by ID.
func (s *Service) GetReconByID(id string) (*domain.ReconciliationStatement, error) {
	return s.repo.GetByID(id)
}

// GetReconByBillID retrieves the reconciliation for a bill.
func (s *Service) GetReconByBillID(billID string) (*domain.ReconciliationStatement, error) {
	return s.repo.GetByBillID(billID)
}

// ListReconsByStatus returns reconciliations by status (paginated).
func (s *Service) ListReconsByStatus(status domain.ReconStatus, limit int, cursor string) ([]*domain.ReconciliationStatement, string, bool, error) {
	return s.repo.ListByStatus(status, limit, cursor)
}

// ListReconsByShipOperator returns reconciliations for an operator (paginated).
func (s *Service) ListReconsByShipOperator(opID string, limit int, cursor string) ([]*domain.ReconciliationStatement, string, bool, error) {
	return s.repo.ListByShipOperator(opID, limit, cursor)
}

// ListAllRecons returns all reconciliations (paginated).
func (s *Service) ListAllRecons(limit int, cursor string) ([]*domain.ReconciliationStatement, string, bool, error) {
	return s.repo.ListAll(limit, cursor)
}

// LegalTransitions returns the legal next statuses for a bill status.
func (s *Service) LegalTransitions(status domain.BillStatus) []domain.BillStatus {
	return s.sm.LegalTransitions(status)
}

// CanTransition checks whether a transition is legal.
func (s *Service) CanTransition(from, to domain.BillStatus) bool {
	return s.sm.CanTransition(from, to)
}
