package settlement

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"

	"portops/internal/clock"
	"portops/internal/idgen"
	"portops/internal/journal"
	"portops/internal/logging"
	"portops/internal/storage"

	"github.com/shopspring/decimal"
)

// SchemaVersion is the data-version marker written to every persisted cycle.
const SchemaVersion = 1

// ConfirmedBill is the bill data settlement needs to reconcile a period. It
// decouples settlement from the billing domain.
type ConfirmedBill struct {
	BillID         string `json:"bill_id"`
	BillNumber     string `json:"bill_number"`
	ShipOperatorID string `json:"ship_operator_id"`
	Period         string `json:"period"`
	TotalAmount    string `json:"total_amount"`
	Currency       string `json:"currency"`
}

// BillReader provides the confirmed bills for a billing period.
type BillReader interface {
	ListConfirmedByPeriod(period string) ([]ConfirmedBill, error)
}

// JournalTotaller provides the posted journal totals for a billing period.
type JournalTotaller interface {
	PeriodTotals(ctx context.Context, period string) (*journal.PeriodTotals, error)
}

// Service manages settlement-cycle lifecycle and period reconciliation.
//
// A cycle is persisted to the self-built storage engine (collection
// "settlement_cycles"), so it survives restarts. Reconciliation reads the
// confirmed bills (via BillReader) and the posted journal totals (via
// JournalTotaller) and refuses to close when they disagree — a real
// cross-package financial-control rule.
type Service struct {
	store    *storage.Engine
	bills    BillReader
	totaller JournalTotaller
	idgen    *idgen.Generator
	clock    clock.Clock
	logger   *logging.Logger
	mu       sync.Mutex
}

// NewService creates a settlement service. BillReader and JournalTotaller may
// be nil initially and injected later with SetBillReader/SetTotaller.
func NewService(store *storage.Engine, ig *idgen.Generator, clk clock.Clock,
	logger *logging.Logger) *Service {
	return &Service{store: store, idgen: ig, clock: clk, logger: logger}
}

// SetBillReader injects the bill reader.
func (s *Service) SetBillReader(r BillReader) { s.bills = r }

// SetTotaller injects the journal totaller.
func (s *Service) SetTotaller(t JournalTotaller) { s.totaller = t }

// Open creates a new open settlement cycle for a period. Idempotent: if an
// open/reconciling cycle already exists for the period it is returned.
func (s *Service) Open(period, currency, openedBy string) (*Cycle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if existing, err := s.findOpenByPeriod(period); err == nil && existing != nil {
		return existing, nil
	}

	c := &Cycle{
		ID:            s.idgen.NewID("cyc"),
		CycleNumber:   s.idgen.NewReconNumber(period, int(s.clock.UnixNow()%10000)),
		Period:        period,
		Status:        StatusOpen,
		Currency:      currency,
		SchemaVersion: SchemaVersion,
		CreatedAt:     s.clock.Now(),
	}
	if err := s.save(c); err != nil {
		return nil, fmt.Errorf("save cycle: %w", err)
	}
	s.logger.Info().Str("cycle_id", c.ID).Str("period", period).
		Msg("settlement cycle opened")
	return c, nil
}

// Reconcile verifies the confirmed-bill total equals the posted journal total
// for the cycle's period. On match the cycle becomes reconciled; on mismatch
// it returns to open with the discrepancy recorded.
func (s *Service) Reconcile(ctx context.Context, cycleID, reconciledBy string) (*Cycle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	c, err := s.Get(cycleID)
	if err != nil {
		return nil, err
	}
	// transition open -> reconciling (persist so a crash mid-reconcile is visible).
	if err := c.transition(StatusReconciling); err != nil {
		return nil, err
	}
	if err := s.save(c); err != nil {
		return nil, fmt.Errorf("save reconciling: %w", err)
	}

	billsTotal, billsCount, currency, err := s.sumConfirmedBills(c.Period)
	if err != nil {
		_ = c.transition(StatusOpen)
		_ = s.save(c)
		return nil, err
	}
	c.BillsCount = billsCount
	c.BillsTotal = billsTotal
	c.Currency = currency

	journalTotal, err := s.journalTotalFor(ctx, c.Period)
	if err != nil {
		_ = c.transition(StatusOpen)
		_ = s.save(c)
		return nil, err
	}
	c.JournalTotal = journalTotal

	bd, _ := decimal.NewFromString(billsTotal)
	jd, _ := decimal.NewFromString(journalTotal)
	if !bd.Equal(jd) {
		c.Discrepancy = bd.Sub(jd).String()
		_ = c.transition(StatusOpen)
		if err := s.save(c); err != nil {
			return nil, fmt.Errorf("save mismatch: %w", err)
		}
		return nil, fmt.Errorf("%w: bills=%s journal=%s", ErrReconciliationMismatch, billsTotal, journalTotal)
	}

	c.Discrepancy = ""
	c.ReconciledBy = reconciledBy
	now := s.clock.Now()
	c.ReconciledAt = &now
	if err := c.transition(StatusReconciled); err != nil {
		return nil, err
	}
	if err := s.save(c); err != nil {
		return nil, fmt.Errorf("save reconciled: %w", err)
	}
	s.logger.Info().Str("cycle_id", c.ID).Str("period", c.Period).
		Str("total", c.BillsTotal).Msg("settlement cycle reconciled")
	return c, nil
}

// Close finalises a reconciled cycle.
func (s *Service) Close(cycleID, closedBy string) (*Cycle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.Get(cycleID)
	if err != nil {
		return nil, err
	}
	if err := c.transition(StatusClosed); err != nil {
		return nil, err
	}
	now := s.clock.Now()
	c.ClosedAt = &now
	c.ReconciledBy = orDefault(c.ReconciledBy, closedBy)
	if err := s.save(c); err != nil {
		return nil, fmt.Errorf("save closed: %w", err)
	}
	return c, nil
}

// Get loads a cycle by ID.
func (s *Service) Get(id string) (*Cycle, error) {
	data, err := s.store.Get("settlement_cycles", id)
	if err != nil {
		var knf *storage.ErrKeyNotFound
		var cnf *storage.ErrCollectionNotFound
		if errors.As(err, &knf) || errors.As(err, &cnf) {
			return nil, fmt.Errorf("%w: %s", ErrCycleNotFound, id)
		}
		return nil, fmt.Errorf("get cycle: %w", err)
	}
	var c Cycle
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("unmarshal cycle: %w", err)
	}
	return &c, nil
}

// List returns cycles filtered by status (or all), paginated.
func (s *Service) List(status string, limit int, cursor string) ([]*Cycle, string, bool, error) {
	opts := storage.QueryOpts{Limit: limit, Cursor: cursor}
	if status != "" {
		opts.IndexName = "status"
		opts.IndexValue = status
	}
	result, err := s.store.Query("settlement_cycles", opts)
	if err != nil {
		return nil, "", false, fmt.Errorf("query cycles: %w", err)
	}
	var cycles []*Cycle
	for _, rec := range result.Records {
		var c Cycle
		if err := json.Unmarshal(rec.Value, &c); err != nil {
			continue
		}
		cycles = append(cycles, &c)
	}
	return cycles, result.NextCursor, result.HasMore, nil
}

// ListByPeriod returns cycles for a period, paginated.
func (s *Service) ListByPeriod(period string, limit int, cursor string) ([]*Cycle, string, bool, error) {
	result, err := s.store.Query("settlement_cycles", storage.QueryOpts{
		IndexName: "period", IndexValue: period, Limit: limit, Cursor: cursor,
	})
	if err != nil {
		return nil, "", false, fmt.Errorf("query cycles by period: %w", err)
	}
	var cycles []*Cycle
	for _, rec := range result.Records {
		var c Cycle
		if err := json.Unmarshal(rec.Value, &c); err != nil {
			continue
		}
		cycles = append(cycles, &c)
	}
	return cycles, result.NextCursor, result.HasMore, nil
}

func (s *Service) save(c *Cycle) error {
	data, err := json.Marshal(c)
	if err != nil {
		return fmt.Errorf("marshal cycle: %w", err)
	}
	indices := map[string]string{
		"period":       c.Period,
		"status":       string(c.Status),
		"cycle_number": c.CycleNumber,
	}
	return s.store.Put("settlement_cycles", c.ID, data, indices)
}

func (s *Service) findOpenByPeriod(period string) (*Cycle, error) {
	cycles, _, _, err := s.ListByPeriod(period, 50, "")
	if err != nil {
		return nil, err
	}
	for _, c := range cycles {
		if c.Status == StatusOpen || c.Status == StatusReconciling {
			return c, nil
		}
	}
	return nil, ErrCycleNotFound
}

func (s *Service) sumConfirmedBills(period string) (string, int, string, error) {
	if s.bills == nil {
		return "0", 0, "", fmt.Errorf("bill reader not set")
	}
	bills, err := s.bills.ListConfirmedByPeriod(period)
	if err != nil {
		return "0", 0, "", fmt.Errorf("list confirmed bills: %w", err)
	}
	sum := decimal.Zero
	currency := ""
	for _, b := range bills {
		amt, err := decimal.NewFromString(b.TotalAmount)
		if err != nil {
			return "0", 0, "", fmt.Errorf("parse bill total %q: %w", b.TotalAmount, err)
		}
		sum = sum.Add(amt)
		if currency == "" {
			currency = b.Currency
		}
	}
	if currency == "" {
		currency = "CNY"
	}
	return sum.String(), len(bills), currency, nil
}

func (s *Service) journalTotalFor(ctx context.Context, period string) (string, error) {
	if s.totaller == nil {
		return "0", fmt.Errorf("journal totaller not set")
	}
	pt, err := s.totaller.PeriodTotals(ctx, period)
	if err != nil {
		return "0", fmt.Errorf("journal totals: %w", err)
	}
	return pt.TotalDebit, nil
}

func orDefault(v, d string) string {
	if v != "" {
		return v
	}
	return d
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// SortedStatuses returns all cycle statuses in a stable order (for tests/docs).
func SortedStatuses() []CycleStatus {
	out := []CycleStatus{StatusOpen, StatusReconciling, StatusReconciled, StatusClosed}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
