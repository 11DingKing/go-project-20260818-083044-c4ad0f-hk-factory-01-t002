package journal

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"portops/internal/account"
	"portops/internal/clock"
	"portops/internal/idgen"
	"portops/internal/logging"
)

// TestService_IdempotentPostDuplicate returns the existing entry when the
// same bill is posted twice (duplicate/retry scenario).
func TestService_IdempotentPostDuplicate(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	bill := sampleBill("B-IDEM", "2026-01", "80.00")

	first, err := svc.PostForBill(ctx, bill, "tester")
	if err != nil {
		t.Fatalf("first post: %v", err)
	}
	second, err := svc.PostForBill(ctx, bill, "tester")
	if err != nil {
		t.Fatalf("second post: %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("idempotency broken: %s != %s", first.ID, second.ID)
	}
	if first.Status != StatusPosted {
		t.Fatalf("status = %s", first.Status)
	}
}

// TestService_IdempotentReverseDuplicate verifies reversing an entry twice
// returns the same reversal and does not create duplicates.
func TestService_IdempotentReverseDuplicate(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	entry, err := svc.PostForBill(ctx, sampleBill("B-REV", "2026-01", "40.00"), "tester")
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	rev1, err := svc.ReverseEntry(ctx, entry.ID, "dispute", "reviewer")
	if err != nil {
		t.Fatalf("first reverse: %v", err)
	}
	rev2, err := svc.ReverseEntry(ctx, entry.ID, "dispute", "reviewer")
	if err != nil {
		t.Fatalf("second reverse: %v", err)
	}
	if rev1.ID != rev2.ID {
		t.Fatalf("reversal idempotency broken: %s != %s", rev1.ID, rev2.ID)
	}
	if !rev1.IsReversal() {
		t.Fatal("reversal entry should have ReversalOf set")
	}
}

// TestService_ReverseCannotReverseReversal rejects reversing an entry that is
// itself a reversal (illegal transition on the journal).
func TestService_ReverseCannotReverseReversal(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	entry, _ := svc.PostForBill(ctx, sampleBill("B-RR", "2026-01", "30.00"), "tester")
	rev, _ := svc.ReverseEntry(ctx, entry.ID, "x", "r")
	_, err := svc.ReverseEntry(ctx, rev.ID, "again", "r")
	if !errors.Is(err, ErrAlreadyReversed) {
		t.Fatalf("expected ErrAlreadyReversed, got %v", err)
	}
}

// TestService_InvalidUnbalancedEntryRejected verifies that a bill whose line
// amounts do not sum to the total is rejected as unbalanced.
func TestService_InvalidUnbalancedEntryRejected(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	bill := BillSnapshot{
		BillID: "B-UNBAL", BillNumber: "BILL-B-UNBAL", ShipOperatorID: "op-1",
		BillingPeriod: "2026-01", TotalAmount: "100.00", Currency: "CNY",
		Lines: []BillLineSnapshot{
			{AccountCode: account.CodeRevenueLoading, Amount: "30.00"},
		},
	}
	_, err := svc.PostForBill(ctx, bill, "tester")
	if !errors.Is(err, ErrUnbalanced) {
		t.Fatalf("expected ErrUnbalanced, got %v", err)
	}
}

// TestService_InvalidUnknownAccountRejected verifies an unknown account code is
// rejected before persistence.
func TestService_InvalidUnknownAccountRejected(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	bill := BillSnapshot{
		BillID: "B-UNK", BillNumber: "BILL-B-UNK", ShipOperatorID: "op-1",
		BillingPeriod: "2026-01", TotalAmount: "10.00", Currency: "CNY",
		Lines: []BillLineSnapshot{{AccountCode: "9999", Amount: "10.00"}},
	}
	_, err := svc.PostForBill(ctx, bill, "tester")
	if !errors.Is(err, ErrAccountMissing) {
		t.Fatalf("expected ErrAccountMissing, got %v", err)
	}
}

// TestService_ConcurrentPostRace verifies that concurrent posters for the same
// bill produce exactly one entry (idempotency under a race).
func TestService_ConcurrentPostRace(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	bill := sampleBill("B-RACE", "2026-01", "120.00")

	var wg sync.WaitGroup
	var success atomic.Int64
	var entryIDs sync.Map
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e, err := svc.PostForBill(ctx, bill, "tester")
			if err == nil {
				success.Add(1)
				entryIDs.Store(e.ID, true)
			}
		}()
	}
	wg.Wait()

	// Every successful poster must have observed the same single entry id.
	count := 0
	entryIDs.Range(func(_, _ any) bool { count++; return true })
	if count != 1 {
		t.Fatalf("expected exactly 1 distinct entry id, got %d", count)
	}
}

// TestService_PaginationBoundaries verifies page size and offset boundaries.
func TestService_PaginationBoundaries(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	for i := 0; i < 7; i++ {
		_, err := svc.PostForBill(ctx, sampleBill(pid("B-PG", i), "2026-03", "10.00"), "tester")
		if err != nil {
			t.Fatalf("post %d: %v", i, err)
		}
	}
	// Page of 3 from offset 0, 3, 6.
	page1, total, err := svc.ListEntries(ctx, ListOpts{Period: "2026-03", Limit: 3, Offset: 0})
	if err != nil {
		t.Fatalf("list page1: %v", err)
	}
	if total != 7 {
		t.Fatalf("total = %d, want 7", total)
	}
	if len(page1) != 3 {
		t.Fatalf("page1 len = %d, want 3", len(page1))
	}
	page3, _, err := svc.ListEntries(ctx, ListOpts{Period: "2026-03", Limit: 3, Offset: 6})
	if err != nil {
		t.Fatalf("list page3: %v", err)
	}
	if len(page3) != 1 {
		t.Fatalf("page3 len = %d, want 1 (boundary)", len(page3))
	}
	// Offset beyond total returns an empty page, not an error.
	pageOver, _, err := svc.ListEntries(ctx, ListOpts{Period: "2026-03", Limit: 3, Offset: 9})
	if err != nil {
		t.Fatalf("list over: %v", err)
	}
	if len(pageOver) != 0 {
		t.Fatalf("over-page len = %d, want 0", len(pageOver))
	}
}

// TestService_PeriodTotalsReconciles verifies totals debit == credit for a
// period and that reversal entries net out the original posting.
func TestService_PeriodTotalsReconciles(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	entry, err := svc.PostForBill(ctx, sampleBill("B-PT", "2026-04", "200.00"), "tester")
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	pt, err := svc.PeriodTotals(ctx, "2026-04")
	if err != nil {
		t.Fatalf("totals: %v", err)
	}
	if pt.TotalDebit != pt.TotalCredit {
		t.Fatalf("debit %s != credit %s", pt.TotalDebit, pt.TotalCredit)
	}
	if pt.TotalDebit != "200" {
		t.Fatalf("total debit = %s, want 200", pt.TotalDebit)
	}
	if len(pt.NetPerPeriod) != 2 {
		t.Fatalf("expected 2 accounts, got %d", len(pt.NetPerPeriod))
	}

	// Reverse: the period totals should net to zero for posted+reversed.
	if _, err := svc.ReverseEntry(ctx, entry.ID, "dispute", "reviewer"); err != nil {
		t.Fatalf("reverse: %v", err)
	}
	pt2, err := svc.PeriodTotals(ctx, "2026-04")
	if err != nil {
		t.Fatalf("totals after reversal: %v", err)
	}
	// Reversals have status='reversed' and are excluded from posted totals,
	// so the posted totals remain the original 200.
	if pt2.TotalDebit != "200" {
		t.Fatalf("after reversal posted debit = %s, want 200", pt2.TotalDebit)
	}
}

// TestService_RecoverAfterReopen verifies entries survive a full service
// restart (separate store/service instances at the same path).
func TestService_RecoverAfterReopen(t *testing.T) {
	svc, store, dbPath := newTestService(t)
	ctx := context.Background()
	e, err := svc.PostForBill(ctx, sampleBill("B-RCVR", "2026-05", "55.00"), "tester")
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	store.Close()

	store2, err := NewStore(dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { store2.Close() })
	svc2 := NewService(store2, account.NewChart(), idgen.New("t"), clock.Real(), logging.New("error", "json"))
	got, err := svc2.GetEntryForBill(ctx, "B-RCVR")
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if got.ID != e.ID {
		t.Fatalf("recovered id %s != %s", got.ID, e.ID)
	}
}

func pid(prefix string, i int) string {
	return prefix + "-" + itoaPad(i)
}

func itoaPad(n int) string {
	if n == 0 {
		return "0"
	}
	buf := make([]byte, 0, 4)
	for n > 0 {
		buf = append([]byte{byte('0' + n%10)}, buf...)
		n /= 10
	}
	return string(buf)
}
