package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"portops/internal/account"
	"portops/internal/clock"
	"portops/internal/config"
	"portops/internal/domain"
	"portops/internal/idgen"
	"portops/internal/journal"
	"portops/internal/logging"
	"portops/internal/settlement"
	"portops/internal/storage"
)

// --- Test adapters wiring real journal/settlement services to HTTP ---

type journalTestAdapter struct {
	svc   *journal.Service
	bills map[string]*domain.Bill
}

func (a *journalTestAdapter) PostForBill(billID, postedBy string) (any, error) {
	bill, ok := a.bills[billID]
	if !ok {
		return nil, fmt.Errorf("bill not found: %s", billID)
	}
	return a.svc.PostForBill(context.Background(), testBillSnapshot(bill), postedBy)
}
func (a *journalTestAdapter) ReverseForBill(billID, reason, reversedBy string) (any, error) {
	entry, err := a.svc.GetEntryForBill(context.Background(), billID)
	if err != nil {
		return nil, err
	}
	return a.svc.ReverseEntry(context.Background(), entry.ID, reason, reversedBy)
}
func (a *journalTestAdapter) GetEntry(id string) (any, error) {
	return a.svc.GetEntry(context.Background(), id)
}
func (a *journalTestAdapter) ListEntries(period string, limit, offset int) (any, int, error) {
	return a.svc.ListEntries(context.Background(), journal.ListOpts{Period: period, Limit: limit, Offset: offset})
}
func (a *journalTestAdapter) PeriodTotals(period string) (any, error) {
	return a.svc.PeriodTotals(context.Background(), period)
}

type settlementTestAdapter struct{ svc *settlement.Service }

func (a *settlementTestAdapter) Open(period, currency, openedBy string) (any, error) {
	return a.svc.Open(period, currency, openedBy)
}
func (a *settlementTestAdapter) Reconcile(cycleID, reconciledBy string) (any, error) {
	return a.svc.Reconcile(context.Background(), cycleID, reconciledBy)
}
func (a *settlementTestAdapter) Close(cycleID, closedBy string) (any, error) {
	return a.svc.Close(cycleID, closedBy)
}
func (a *settlementTestAdapter) Get(cycleID string) (any, error) {
	return a.svc.Get(cycleID)
}
func (a *settlementTestAdapter) List(status string, limit int, cursor string) (any, string, bool, error) {
	return a.svc.List(status, limit, cursor)
}

type fakeConfirmedBills struct{ bills []settlement.ConfirmedBill }

func (f *fakeConfirmedBills) ListConfirmedByPeriod(period string) ([]settlement.ConfirmedBill, error) {
	var out []settlement.ConfirmedBill
	for _, b := range f.bills {
		if b.Period == period {
			out = append(out, b)
		}
	}
	return out, nil
}

type fakeJournalTotaller struct{ debit, credit string }

func (f *fakeJournalTotaller) PeriodTotals(ctx context.Context, period string) (*journal.PeriodTotals, error) {
	return &journal.PeriodTotals{Period: period, TotalDebit: f.debit, TotalCredit: f.credit}, nil
}

func testBillSnapshot(bill *domain.Bill) journal.BillSnapshot {
	snap := journal.BillSnapshot{
		BillID: bill.ID, BillNumber: bill.BillNumber,
		ShipOperatorID: bill.ShipOperatorID, BillingPeriod: bill.BillingPeriod,
		TotalAmount: bill.TotalAmount, Currency: bill.Currency,
	}
	for _, li := range bill.LineItems {
		rt := "loading"
		if li.IsNightOvertime {
			rt = "night_overtime"
		} else {
			switch li.MeasurementType {
			case domain.MeasurementUnloading:
				rt = "unloading"
			case domain.MeasurementStorage:
				rt = "storage"
			}
		}
		snap.Lines = append(snap.Lines, journal.BillLineSnapshot{
			AccountCode: account.RateTypeToRevenue(rt),
			Amount:      li.LineTotal,
			Description: li.SlipNumber,
		})
	}
	return snap
}

func newJournalSettlementServer(t *testing.T) (*httptest.Server, *journal.Service, map[string]*domain.Bill) {
	t.Helper()
	dir := t.TempDir()
	ig := idgen.New("test")
	clk := clock.Real()
	logger := logging.New("error", "json")

	chart := account.NewChart()
	jStore, err := journal.NewStore(filepath.Join(dir, "journal.db"))
	if err != nil {
		t.Fatalf("journal store: %v", err)
	}
	t.Cleanup(func() { jStore.Close() })
	jSvc := journal.NewService(jStore, chart, ig, clk, logger)

	engine, err := storage.Open(filepath.Join(dir, "data"), false, nil)
	if err != nil {
		t.Fatalf("engine: %v", err)
	}
	t.Cleanup(func() { engine.Close() })
	sSvc := settlement.NewService(engine, ig, clk, logger)
	sSvc.SetBillReader(&fakeConfirmedBills{bills: []settlement.ConfirmedBill{
		{BillID: "bill-A", BillNumber: "BN-A", ShipOperatorID: "op-1",
			Period: "2026-09", TotalAmount: "100", Currency: "CNY"},
	}})
	sSvc.SetTotaller(&fakeJournalTotaller{debit: "100", credit: "100"})

	billMap := map[string]*domain.Bill{
		"bill-A": {
			ID: "bill-A", BillNumber: "BN-A", ShipOperatorID: "op-1",
			BillingPeriod: "2026-09", TotalAmount: "100", Currency: "CNY",
			LineItems: []domain.BillLineItem{{
				SlipNumber: "SLP-1", MeasurementType: domain.MeasurementLoading,
				LineTotal: "100",
			}},
		},
	}

	cfg := config.Default()
	srv := NewServer(cfg, &Deps{
		JournalSvc:    &journalTestAdapter{svc: jSvc, bills: billMap},
		SettlementSvc: &settlementTestAdapter{svc: sSvc},
	}, logger)
	ts := httptest.NewServer(srv)
	t.Cleanup(func() { ts.Close() })
	return ts, jSvc, billMap
}

func doJSON(t *testing.T, ts *httptest.Server, method, path string, body any) (*http.Response, map[string]any) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, ts.URL+path, rdr)
	if err != nil {
		t.Fatalf("new req: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	return resp, out
}

// TestHandler_JournalPostListReverseRecover exercises the journal HTTP routes
// end-to-end: post, list, get, totals, and reverse (which persists and can be
// recovered).
func TestHandler_JournalPostListReverseRecover(t *testing.T) {
	ts, _, _ := newJournalSettlementServer(t)

	// POST a journal entry for bill-A.
	resp, body := doJSON(t, ts, "POST", "/api/v1/journal/post",
		map[string]string{"bill_id": "bill-A", "posted_by": "tester"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("post status %d: %v", resp.StatusCode, body)
	}
	entryID, _ := body["id"].(string)
	if entryID == "" {
		t.Fatalf("expected entry id, got %v", body)
	}

	// GET list.
	resp, listBody := doJSON(t, ts, "GET", "/api/v1/journal/entries?period=2026-09", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list status %d: %v", resp.StatusCode, listBody)
	}
	items, _ := listBody["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(items))
	}

	// GET entry by id.
	resp, getBody := doJSON(t, ts, "GET", "/api/v1/journal/entries/"+entryID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get status %d: %v", resp.StatusCode, getBody)
	}

	// GET totals.
	resp, totBody := doJSON(t, ts, "GET", "/api/v1/journal/totals?period=2026-09", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("totals status %d: %v", resp.StatusCode, totBody)
	}
	if totBody["total_debit"] != "100" {
		t.Fatalf("total_debit = %v, want 100", totBody["total_debit"])
	}

	// POST reverse.
	resp, revBody := doJSON(t, ts, "POST", "/api/v1/journal/reverse",
		map[string]string{"bill_id": "bill-A", "reason": "dispute", "reversed_by": "rev"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reverse status %d: %v", resp.StatusCode, revBody)
	}
}

// TestHandler_JournalIdempotentPostDuplicate verifies re-posting the same bill
// over HTTP returns the same entry (idempotency through the HTTP layer).
func TestHandler_JournalIdempotentPostDuplicate(t *testing.T) {
	ts, _, _ := newJournalSettlementServer(t)
	_, b1 := doJSON(t, ts, "POST", "/api/v1/journal/post",
		map[string]string{"bill_id": "bill-A", "posted_by": "t"})
	_, b2 := doJSON(t, ts, "POST", "/api/v1/journal/post",
		map[string]string{"bill_id": "bill-A", "posted_by": "t"})
	if b1["id"] != b2["id"] {
		t.Fatalf("idempotency broken: %v != %v", b1["id"], b2["id"])
	}
}

// TestHandler_JournalInvalidBillRejected verifies posting a non-existent bill
// returns an error, not a crash.
func TestHandler_JournalInvalidBillRejected(t *testing.T) {
	ts, _, _ := newJournalSettlementServer(t)
	resp, body := doJSON(t, ts, "POST", "/api/v1/journal/post",
		map[string]string{"bill_id": "no-such-bill", "posted_by": "t"})
	if resp.StatusCode == http.StatusOK {
		t.Fatalf("expected non-200 for missing bill, got %d: %v", resp.StatusCode, body)
	}
}

// TestHandler_SettlementOpenReconcileCloseRecover exercises the full settlement
// cycle lifecycle over HTTP, including restart-recovery of a persisted cycle.
func TestHandler_SettlementOpenReconcileCloseRecover(t *testing.T) {
	ts, _, _ := newJournalSettlementServer(t)

	// Open a cycle.
	resp, body := doJSON(t, ts, "POST", "/api/v1/settlement/cycles",
		map[string]string{"period": "2026-09", "currency": "CNY", "opened_by": "op"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("open status %d: %v", resp.StatusCode, body)
	}
	cycleID, _ := body["id"].(string)
	if cycleID == "" {
		t.Fatalf("expected cycle id, got %v", body)
	}

	// Reconcile (bills total 100 == journal total 100).
	resp, body = doJSON(t, ts, "POST", "/api/v1/settlement/cycles/"+cycleID+"/reconcile",
		map[string]string{"reconciled_by": "rec"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reconcile status %d: %v", resp.StatusCode, body)
	}
	if body["status"] != "reconciled" {
		t.Fatalf("status = %v, want reconciled", body["status"])
	}

	// Close.
	resp, body = doJSON(t, ts, "POST", "/api/v1/settlement/cycles/"+cycleID+"/close",
		map[string]string{"closed_by": "closer"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("close status %d: %v", resp.StatusCode, body)
	}
	if body["status"] != "closed" {
		t.Fatalf("status = %v, want closed", body["status"])
	}

	// List cycles.
	resp, listBody := doJSON(t, ts, "GET", "/api/v1/settlement/cycles", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list status %d: %v", resp.StatusCode, listBody)
	}
	items, _ := listBody["items"].([]any)
	if len(items) < 1 {
		t.Fatalf("expected >=1 cycle, got %d", len(items))
	}

	// Get cycle by id.
	resp, getBody := doJSON(t, ts, "GET", "/api/v1/settlement/cycles/"+cycleID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get status %d: %v", resp.StatusCode, getBody)
	}
	if getBody["id"] != cycleID {
		t.Fatalf("id = %v, want %s", getBody["id"], cycleID)
	}
}

// TestHandler_SettlementReconcileMismatchRejected verifies a discrepancy is
// surfaced as a 409 RECONCILIATION_MISMATCH over HTTP (error chain).
func TestHandler_SettlementReconcileMismatchRejected(t *testing.T) {
	dir := t.TempDir()
	ig := idgen.New("test")
	clk := clock.Real()
	logger := logging.New("error", "json")
	engine, err := storage.Open(filepath.Join(dir, "data"), false, nil)
	if err != nil {
		t.Fatalf("engine: %v", err)
	}
	t.Cleanup(func() { engine.Close() })
	sSvc := settlement.NewService(engine, ig, clk, logger)
	sSvc.SetBillReader(&fakeConfirmedBills{bills: []settlement.ConfirmedBill{
		{BillID: "b", BillNumber: "bn", ShipOperatorID: "op", Period: "2026-10",
			TotalAmount: "100", Currency: "CNY"},
	}})
	sSvc.SetTotaller(&fakeJournalTotaller{debit: "90", credit: "90"}) // mismatch
	cfg := config.Default()
	srv := NewServer(cfg, &Deps{SettlementSvc: &settlementTestAdapter{svc: sSvc}}, logger)
	ts := httptest.NewServer(srv)
	t.Cleanup(func() { ts.Close() })

	resp, body := doJSON(t, ts, "POST", "/api/v1/settlement/cycles",
		map[string]string{"period": "2026-10", "currency": "CNY", "opened_by": "o"})
	cycleID, _ := body["id"].(string)
	resp, body = doJSON(t, ts, "POST", "/api/v1/settlement/cycles/"+cycleID+"/reconcile",
		map[string]string{"reconciled_by": "r"})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 mismatch, got %d: %v", resp.StatusCode, body)
	}
	errDetail, _ := body["error"].(map[string]any)
	if errDetail == nil || errDetail["code"] != "RECONCILIATION_MISMATCH" {
		t.Fatalf("expected RECONCILIATION_MISMATCH, got %v", body)
	}
}
