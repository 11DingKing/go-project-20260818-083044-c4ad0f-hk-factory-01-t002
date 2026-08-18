package journal

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"portops/internal/account"
	"portops/internal/clock"
	"portops/internal/idgen"
	"portops/internal/logging"

	"github.com/shopspring/decimal"
)

// Service enforces the double-entry business rules and persists balanced
// journal entries through the SQLite store. It is the single place that
// opens an explicit transaction (BeginTx) when posting an entry, so the
// header plus all legs are committed atomically or rolled back together.
type Service struct {
	store  *Store
	chart  *account.Chart
	arCode string
	idgen  *idgen.Generator
	clock  clock.Clock
	logger *logging.Logger
	mu     sync.Mutex
}

// NewService creates a journal service bound to a store, chart and clock.
func NewService(store *Store, chart *account.Chart, ig *idgen.Generator,
	clk clock.Clock, logger *logging.Logger) *Service {
	ar := account.CodeAR
	if a, err := chart.Get(account.CodeAR); err == nil {
		ar = a.Code
	}
	return &Service{
		store:  store,
		chart:  chart,
		arCode: ar,
		idgen:  ig,
		clock:  clk,
		logger: logger,
	}
}

// PostForBill builds and persists a balanced entry for a confirmed bill.
//
// Business rules:
//   - Idempotent: re-posting the same bill returns the existing entry.
//   - Balanced: total debits == total credits == bill total.
//   - One debit to accounts receivable, one credit per revenue line.
//   - Every account code must exist in the chart.
//   - Persisted atomically via BeginTx (header + N lines commit together).
func (s *Service) PostForBill(ctx context.Context, snap BillSnapshot, postedBy string) (*Entry, error) {
	// Idempotency: return the existing entry if one was already posted.
	if existing, err := s.store.GetByBillID(ctx, snap.BillID); err == nil {
		s.logger.Info().Str("bill_id", snap.BillID).
			Str("entry_id", existing.ID).
			Msg("journal entry already posted, returning existing")
		return existing, nil
	} else if !errors.Is(err, ErrEntryNotFound) {
		return nil, fmt.Errorf("check existing entry: %w", err)
	}

	entry, err := s.buildEntryForBill(snap, postedBy)
	if err != nil {
		return nil, err
	}
	if err := s.store.Post(ctx, entry); err != nil {
		if errors.Is(err, ErrAlreadyPosted) {
			// A concurrent poster won the race; return the survivor.
			if existing, lookupErr := s.store.GetByBillID(ctx, snap.BillID); lookupErr == nil {
				return existing, nil
			}
		}
		return nil, err
	}
	s.logger.Info().Str("bill_id", snap.BillID).Str("entry_id", entry.ID).
		Int("lines", len(entry.Lines)).Msg("journal entry posted")
	return entry, nil
}

// buildEntryForBill constructs a balanced entry: debit AR by the bill total,
// credit each revenue line by its amount. Validates balance and accounts.
func (s *Service) buildEntryForBill(snap BillSnapshot, postedBy string) (*Entry, error) {
	total, err := decimal.NewFromString(snap.TotalAmount)
	if err != nil {
		return nil, fmt.Errorf("parse bill total %q: %w", snap.TotalAmount, err)
	}
	if total.LessThanOrEqual(decimal.Zero) {
		return nil, fmt.Errorf("%w: total must be positive", ErrUnbalanced)
	}

	entry := &Entry{
		ID:             s.idgen.NewID("jrn"),
		EntryNumber:    s.idgen.NewID("JE"),
		BillID:         snap.BillID,
		BillingPeriod:  snap.BillingPeriod,
		ShipOperatorID: snap.ShipOperatorID,
		Description:    fmt.Sprintf("Receivable for %s", snap.BillNumber),
		TotalAmount:    snap.TotalAmount,
		Currency:       snap.Currency,
		Status:         StatusPosted,
		PostedBy:       postedBy,
		PostedAt:       s.clock.Now(),
		SchemaVersion:  SchemaVersion,
	}

	// Debit accounts receivable by the full total.
	if err := s.chart.ValidateLine(s.arCode, total.String(), "0"); err != nil {
		return nil, fmt.Errorf("validate AR line: %w", err)
	}
	entry.Lines = append(entry.Lines, Line{
		ID:          s.idgen.NewID("jl"),
		EntryID:     entry.ID,
		AccountCode: s.arCode,
		Description: "Accounts receivable",
		Debit:       total.String(),
		Credit:      "0",
	})

	// Credit each revenue line.
	creditSum := decimal.Zero
	for _, bl := range snap.Lines {
		amt, err := decimal.NewFromString(bl.Amount)
		if err != nil {
			return nil, fmt.Errorf("parse line amount %q: %w", bl.Amount, err)
		}
		if amt.LessThanOrEqual(decimal.Zero) {
			continue
		}
		if !s.chart.Has(bl.AccountCode) {
			return nil, fmt.Errorf("%w: %s", ErrAccountMissing, bl.AccountCode)
		}
		if err := s.chart.ValidateLine(bl.AccountCode, "0", amt.String()); err != nil {
			return nil, fmt.Errorf("validate revenue line: %w", err)
		}
		desc := bl.Description
		if desc == "" {
			desc = "Revenue"
		}
		entry.Lines = append(entry.Lines, Line{
			ID:          s.idgen.NewID("jl"),
			EntryID:     entry.ID,
			AccountCode: bl.AccountCode,
			Description: desc,
			Debit:       "0",
			Credit:      amt.String(),
		})
		creditSum = creditSum.Add(amt)
	}

	if !creditSum.Equal(total) {
		return nil, fmt.Errorf("%w: debits %s != credits %s", ErrUnbalanced, total, creditSum)
	}
	balanced, err := entry.IsBalanced()
	if err != nil {
		return nil, fmt.Errorf("balance check: %w", err)
	}
	if !balanced {
		return nil, fmt.Errorf("%w: entry not balanced", ErrUnbalanced)
	}
	return entry, nil
}

// ReverseEntry posts a counter-entry that negates an original posting.
// The reversed lines swap debit/credit sides. Idempotent: reversing twice
// returns the existing reversal (ErrAlreadyReversed).
func (s *Service) ReverseEntry(ctx context.Context, originalID, reason, reversedBy string) (*Entry, error) {
	original, err := s.store.GetByID(ctx, originalID)
	if err != nil {
		return nil, fmt.Errorf("load original: %w", err)
	}
	if original.IsReversal() {
		return nil, fmt.Errorf("%w: cannot reverse a reversal", ErrAlreadyReversed)
	}

	// Idempotency: if a reversal already exists, return it.
	if existing, err := s.store.GetReversal(ctx, originalID); err == nil {
		return existing, nil
	} else if !errors.Is(err, ErrEntryNotFound) {
		return nil, fmt.Errorf("check existing reversal: %w", err)
	}

	reversal := &Entry{
		ID:             s.idgen.NewID("jrn"),
		EntryNumber:    s.idgen.NewID("JE-REV"),
		BillID:         original.BillID + "-REV",
		BillingPeriod:  original.BillingPeriod,
		ShipOperatorID: original.ShipOperatorID,
		ReversalOf:     original.ID,
		Description:    fmt.Sprintf("Reversal of %s: %s", original.EntryNumber, reason),
		TotalAmount:    original.TotalAmount,
		Currency:       original.Currency,
		Status:         StatusReversed,
		PostedBy:       reversedBy,
		PostedAt:       s.clock.Now(),
		SchemaVersion:  SchemaVersion,
	}
	for i, l := range original.Lines {
		reversal.Lines = append(reversal.Lines, Line{
			ID:          s.idgen.NewID("jl"),
			EntryID:     reversal.ID,
			AccountCode: l.AccountCode,
			Description: fmt.Sprintf("Reversal: %s", l.Description),
			Debit:       l.Credit,
			Credit:      l.Debit,
			LineNo:      i + 1,
		})
	}

	if err := s.store.Post(ctx, reversal); err != nil {
		if errors.Is(err, ErrAlreadyReversed) {
			if existing, lookupErr := s.store.GetReversal(ctx, originalID); lookupErr == nil {
				return existing, nil
			}
		}
		return nil, fmt.Errorf("post reversal: %w", err)
	}
	s.logger.Info().Str("reversal_of", originalID).Str("entry_id", reversal.ID).
		Msg("journal entry reversed")
	return reversal, nil
}

// GetEntry returns an entry with its lines.
func (s *Service) GetEntry(ctx context.Context, id string) (*Entry, error) {
	return s.store.GetByID(ctx, id)
}

// GetEntryForBill returns the original posting for a bill.
func (s *Service) GetEntryForBill(ctx context.Context, billID string) (*Entry, error) {
	return s.store.GetByBillID(ctx, billID)
}

// ListEntries returns a page of entries and the total count.
func (s *Service) ListEntries(ctx context.Context, opts ListOpts) ([]*Entry, int, error) {
	return s.store.List(ctx, opts)
}

// PeriodTotals returns aggregated debit/credit per account for a period.
func (s *Service) PeriodTotals(ctx context.Context, period string) (*PeriodTotals, error) {
	return s.store.PeriodTotals(ctx, period)
}

// Close releases the underlying store.
func (s *Service) Close() error { return s.store.Close() }
