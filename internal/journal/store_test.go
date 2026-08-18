package journal

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"portops/internal/account"
	"portops/internal/clock"
	"portops/internal/idgen"
	"portops/internal/logging"
)

func newTestService(t *testing.T) (*Service, *Store, string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "journal.db")
	store, err := NewStore(dbPath)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	t.Cleanup(func() { store.Close() })
	chart := account.NewChart()
	ig := idgen.New("test")
	clk := clock.Real()
	svc := NewService(store, chart, ig, clk, logging.New("error", "json"))
	return svc, store, dbPath
}

func sampleBill(id, period, total string) BillSnapshot {
	return BillSnapshot{
		BillID:         id,
		BillNumber:     "BILL-" + id,
		ShipOperatorID: "op-1",
		BillingPeriod:  period,
		TotalAmount:    total,
		Currency:       "CNY",
		Lines: []BillLineSnapshot{
			{AccountCode: account.CodeRevenueLoading, Amount: total, Description: "loading"},
		},
	}
}

// TestStore_PostCommitSurvivesRestart verifies a committed entry persists
// across a store reopen (crash recovery for the SQLite layer).
func TestStore_PostCommitSurvivesRestart(t *testing.T) {
	svc, store, dbPath := newTestService(t)
	ctx := context.Background()
	bill := sampleBill("B-RESTART", "2026-01", "100.00")
	entry, err := svc.PostForBill(ctx, bill, "tester")
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	if len(entry.Lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(entry.Lines))
	}

	// Simulate restart: close and reopen at the same path.
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	store2, err := NewStore(dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { store2.Close() })
	svc2 := NewService(store2, account.NewChart(), idgen.New("test"), clock.Real(), logging.New("error", "json"))

	got, err := svc2.GetEntryForBill(ctx, "B-RESTART")
	if err != nil {
		t.Fatalf("recover entry: %v", err)
	}
	if got.ID != entry.ID || got.TotalAmount != "100.00" {
		t.Fatalf("recovered entry mismatch: %+v", got)
	}
	if len(got.Lines) != 2 {
		t.Fatalf("expected 2 recovered lines, got %d", len(got.Lines))
	}
}

// TestStore_RollbackLeavesNoHalfEntry forces a mid-transaction failure
// (duplicate line primary key) and asserts the whole entry is rolled back,
// proving the BeginTx commit/rollback path leaves no torn records.
func TestStore_RollbackLeavesNoHalfEntry(t *testing.T) {
	_, store, _ := newTestService(t)
	ctx := context.Background()

	// Build an entry whose two lines share an ID -> second insert fails.
	e := &Entry{
		ID:             "E-ROLLBACK",
		EntryNumber:    "JE-ROLLBACK-0001",
		BillID:         "B-ROLLBACK",
		BillingPeriod:  "2026-01",
		ShipOperatorID: "op-1",
		TotalAmount:    "50.00",
		Currency:       "CNY",
		Status:         StatusPosted,
		PostedBy:       "tester",
		SchemaVersion:  SchemaVersion,
	}
	e.Lines = []Line{
		{ID: "DUP-LINE", EntryID: e.ID, AccountCode: account.CodeAR, Debit: "50.00", Credit: "0"},
		{ID: "DUP-LINE", EntryID: e.ID, AccountCode: account.CodeRevenueLoading, Debit: "0", Credit: "50.00"},
	}

	err := store.Post(ctx, e)
	if err == nil {
		t.Fatal("expected Post to fail on duplicate line id")
	}

	// No half-entry should survive: the header must not be found.
	if _, err := store.GetByBillID(ctx, "B-ROLLBACK"); !errors.Is(err, ErrEntryNotFound) {
		t.Fatalf("expected ErrEntryNotFound after rollback, got %v", err)
	}
	if _, err := store.GetByID(ctx, "E-ROLLBACK"); !errors.Is(err, ErrEntryNotFound) {
		t.Fatalf("expected header gone after rollback, got %v", err)
	}
}

// TestStore_CommitPersistsLines verifies a successful commit writes the
// header and every line.
func TestStore_CommitPersistsLines(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	entry, err := svc.PostForBill(ctx, sampleBill("B-COMMIT", "2026-02", "250.00"), "tester")
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	got, err := svc.GetEntry(ctx, entry.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if len(got.Lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(got.Lines))
	}
	balanced, err := got.IsBalanced()
	if err != nil {
		t.Fatalf("balance: %v", err)
	}
	if !balanced {
		t.Fatal("entry not balanced")
	}
}

// TestStore_EmptyTransaction verifies an entry with no lines is rejected
// (cannot be balanced) rather than committing an empty shell.
func TestStore_EmptyTransaction(t *testing.T) {
	svc, _, _ := newTestService(t)
	ctx := context.Background()
	_, err := svc.PostForBill(ctx, BillSnapshot{
		BillID: "B-EMPTY", BillingPeriod: "2026-01",
		ShipOperatorID: "op-1", TotalAmount: "10.00", Currency: "CNY",
		Lines: nil,
	}, "tester")
	if !errors.Is(err, ErrUnbalanced) {
		t.Fatalf("expected ErrUnbalanced for no-credit entry, got %v", err)
	}
}
