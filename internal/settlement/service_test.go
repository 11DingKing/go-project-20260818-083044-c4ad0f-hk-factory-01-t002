package settlement

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"portops/internal/clock"
	"portops/internal/idgen"
	"portops/internal/journal"
	"portops/internal/logging"
	"portops/internal/storage"
)

type fakeBills struct {
	mu    sync.Mutex
	bills []ConfirmedBill
	err   error
}

func (f *fakeBills) ListConfirmedByPeriod(period string) ([]ConfirmedBill, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	out := make([]ConfirmedBill, 0, len(f.bills))
	for _, b := range f.bills {
		if b.Period == period {
			out = append(out, b)
		}
	}
	return out, nil
}

type fakeTotaller struct {
	pt  *journal.PeriodTotals
	err error
}

func (f *fakeTotaller) PeriodTotals(ctx context.Context, period string) (*journal.PeriodTotals, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.pt == nil {
		return &journal.PeriodTotals{Period: period}, nil
	}
	return f.pt, nil
}

func newSettlementSvc(t *testing.T) (*Service, *storage.Engine, string) {
	t.Helper()
	dir := t.TempDir()
	engine, err := storage.Open(dir, false, nil)
	if err != nil {
		t.Fatalf("open engine: %v", err)
	}
	t.Cleanup(func() { engine.Close() })
	clk := clock.NewMock(time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC))
	svc := NewService(engine, idgen.New("test"), clk, logging.New("error", "json"))
	return svc, engine, dir
}

func confirmed(period, total string) ConfirmedBill {
	return ConfirmedBill{
		BillID: "bill-" + total, BillNumber: "BN-" + total,
		ShipOperatorID: "op-1", Period: period, TotalAmount: total, Currency: "CNY",
	}
}

// TestCycle_LegalTransitions covers the legal paths through the table.
func TestCycle_LegalTransitions(t *testing.T) {
	cases := []struct{ from, to CycleStatus }{
		{StatusOpen, StatusReconciling},
		{StatusReconciling, StatusReconciled},
		{StatusReconciled, StatusClosed},
		{StatusReconciling, StatusOpen},
		{StatusOpen, StatusClosed},
	}
	for _, c := range cases {
		if !CanTransition(c.from, c.to) {
			t.Fatalf("expected legal transition %s->%s", c.from, c.to)
		}
	}
}

// TestCycle_IllegalTransitionRejected verifies illegal transitions are denied.
func TestCycle_IllegalTransitionRejected(t *testing.T) {
	illegal := []struct{ from, to CycleStatus }{
		{StatusOpen, StatusReconciled},    // must reconcile first
		{StatusReconciled, StatusOpen},    // cannot reopen a reconciled cycle
		{StatusClosed, StatusOpen},        // closed is terminal
		{StatusClosed, StatusReconciling}, // closed is terminal
		{StatusReconciling, StatusClosed}, // must be reconciled first
	}
	for _, c := range illegal {
		if CanTransition(c.from, c.to) {
			t.Fatalf("expected illegal transition %s->%s to be rejected", c.from, c.to)
		}
	}
	// Direct transition helper returns the sentinel.
	c := &Cycle{Status: StatusClosed}
	if err := c.transition(StatusOpen); !errors.Is(err, ErrIllegalCycleTransition) {
		t.Fatalf("expected ErrIllegalCycleTransition, got %v", err)
	}
}

// TestCycle_ReconcileSuccess verifies a matching bill/journal total reconciles.
func TestCycle_ReconcileSuccess(t *testing.T) {
	svc, _, _ := newSettlementSvc(t)
	bills := &fakeBills{bills: []ConfirmedBill{confirmed("2026-01", "100.00"), confirmed("2026-01", "50.00")}}
	totaller := &fakeTotaller{pt: &journal.PeriodTotals{Period: "2026-01", TotalDebit: "150", TotalCredit: "150"}}
	svc.SetBillReader(bills)
	svc.SetTotaller(totaller)

	ctx := context.Background()
	cyc, err := svc.Open("2026-01", "CNY", "opener")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	got, err := svc.Reconcile(ctx, cyc.ID, "reconciler")
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if got.Status != StatusReconciled {
		t.Fatalf("status = %s, want reconciled", got.Status)
	}
	if got.BillsTotal != "150" || got.JournalTotal != "150" {
		t.Fatalf("totals bill=%s journal=%s", got.BillsTotal, got.JournalTotal)
	}
	if got.BillsCount != 2 {
		t.Fatalf("bills count = %d, want 2", got.BillsCount)
	}
	// Close it.
	closed, err := svc.Close(cyc.ID, "closer")
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if closed.Status != StatusClosed || closed.ClosedAt == nil {
		t.Fatalf("close failed: %+v", closed)
	}
}

// TestCycle_ReconcileMismatchRejected verifies a discrepancy blocks reconcile.
func TestCycle_ReconcileMismatchRejected(t *testing.T) {
	svc, _, _ := newSettlementSvc(t)
	bills := &fakeBills{bills: []ConfirmedBill{confirmed("2026-02", "100.00")}}
	totaller := &fakeTotaller{pt: &journal.PeriodTotals{Period: "2026-02", TotalDebit: "90", TotalCredit: "90"}}
	svc.SetBillReader(bills)
	svc.SetTotaller(totaller)

	ctx := context.Background()
	cyc, _ := svc.Open("2026-02", "CNY", "opener")
	_, err := svc.Reconcile(ctx, cyc.ID, "reconciler")
	if !errors.Is(err, ErrReconciliationMismatch) {
		t.Fatalf("expected ErrReconciliationMismatch, got %v", err)
	}
	// After mismatch the cycle returns to open and records the discrepancy.
	got, _ := svc.Get(cyc.ID)
	if got.Status != StatusOpen {
		t.Fatalf("status = %s, want open after mismatch", got.Status)
	}
	if got.Discrepancy == "" {
		t.Fatal("expected non-empty discrepancy")
	}
}

// TestCycle_PersistAcrossRestart verifies a cycle survives an engine restart
// (memory index + snapshot/WAL recovery).
func TestCycle_PersistAcrossRestart(t *testing.T) {
	svc, _, dir := newSettlementSvc(t)
	cyc, err := svc.Open("2026-03", "CNY", "opener")
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	// Reopen a fresh engine+service at the same data dir.
	engine2, err := storage.Open(dir, false, nil)
	if err != nil {
		t.Fatalf("reopen engine: %v", err)
	}
	t.Cleanup(func() { engine2.Close() })
	clk := clock.NewMock(time.Date(2026, 1, 15, 11, 0, 0, 0, time.UTC))
	svc2 := NewService(engine2, idgen.New("test"), clk, logging.New("error", "json"))

	recovered, err := svc2.Get(cyc.ID)
	if err != nil {
		t.Fatalf("recover cycle: %v", err)
	}
	if recovered.ID != cyc.ID || recovered.Status != StatusOpen || recovered.Period != "2026-03" {
		t.Fatalf("recovered cycle mismatch: %+v", recovered)
	}
}

// TestCycle_OpenIdempotentForPeriod verifies opening twice for one period
// returns the same open cycle rather than duplicating.
func TestCycle_OpenIdempotentForPeriod(t *testing.T) {
	svc, _, _ := newSettlementSvc(t)
	first, err := svc.Open("2026-04", "CNY", "opener")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	second, err := svc.Open("2026-04", "CNY", "opener")
	if err != nil {
		t.Fatalf("open again: %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("idempotent open broken: %s != %s", first.ID, second.ID)
	}
}

// TestCycle_ReconcileMissingTotallerRejected verifies a missing totaller
// aborts reconciliation cleanly (returns to open).
func TestCycle_ReconcileMissingTotallerRejected(t *testing.T) {
	svc, _, _ := newSettlementSvc(t)
	svc.SetBillReader(&fakeBills{bills: []ConfirmedBill{confirmed("2026-05", "10.00")}})
	// totaller intentionally nil
	ctx := context.Background()
	cyc, _ := svc.Open("2026-05", "CNY", "opener")
	_, err := svc.Reconcile(ctx, cyc.ID, "reconciler")
	if err == nil {
		t.Fatal("expected error with nil totaller")
	}
	got, _ := svc.Get(cyc.ID)
	if got.Status != StatusOpen {
		t.Fatalf("status = %s, want open after abort", got.Status)
	}
}

// TestCycle_GetNotFound verifies a missing cycle returns the sentinel.
func TestCycle_GetNotFound(t *testing.T) {
	svc, _, _ := newSettlementSvc(t)
	_, err := svc.Get("does-not-exist")
	if !errors.Is(err, ErrCycleNotFound) {
		t.Fatalf("expected ErrCycleNotFound, got %v", err)
	}
}

// TestCycle_ConcurrentOpen verifies concurrent opens for one period produce a
// single cycle (best-effort; at least one survives).
func TestCycle_ConcurrentOpen(t *testing.T) {
	svc, _, _ := newSettlementSvc(t)
	var wg sync.WaitGroup
	var ok atomic.Int64
	ids := sync.Map{}
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := svc.Open("2026-06", "CNY", "opener")
			if err == nil {
				ok.Add(1)
				ids.Store(c.ID, true)
			}
		}()
	}
	wg.Wait()
	if ok.Load() == 0 {
		t.Fatal("no successful opens")
	}
	// At most one open/reconciling cycle should exist for the period.
	cycles, _, _, err := svc.ListByPeriod("2026-06", 100, "")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var openCount int
	for _, c := range cycles {
		if c.Status == StatusOpen || c.Status == StatusReconciling {
			openCount++
		}
	}
	if openCount != 1 {
		t.Fatalf("expected 1 open cycle, got %d", openCount)
	}
}

// TestCycle_Pagination verifies page boundaries and cursor continuation.
func TestCycle_Pagination(t *testing.T) {
	svc, _, _ := newSettlementSvc(t)
	for i := 0; i < 5; i++ {
		if _, err := svc.Open(period(i), "CNY", "opener"); err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
	}
	page, cursor, hasMore, err := svc.List("", 3, "")
	if err != nil {
		t.Fatalf("list page1: %v", err)
	}
	if len(page) != 3 {
		t.Fatalf("page1 len = %d, want 3", len(page))
	}
	if !hasMore {
		t.Fatal("expected hasMore after page1")
	}
	page2, _, hasMore2, err := svc.List("", 3, cursor)
	if err != nil {
		t.Fatalf("list page2: %v", err)
	}
	if len(page2) != 2 {
		t.Fatalf("page2 len = %d, want 2 (boundary)", len(page2))
	}
	if hasMore2 {
		t.Fatal("expected no more after page2")
	}
}

func period(i int) string {
	return "2026-" + twoDigits(i+7)
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + string(rune('0'+n))
	}
	return string(rune('0'+n/10)) + string(rune('0'+n%10))
}
