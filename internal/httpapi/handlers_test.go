package httpapi

import (
	"io"

	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"portops/internal/logging"
)

// MockIngestService for testing
type mockIngestService struct {
	arrivals []any
}

func (m *mockIngestService) RegisterArrival(shipName, voyage, shipOpID, imo string,
	arrivalTime time.Time, declaredNightOT bool,
	nightOTStart, nightOTEnd *time.Time, registeredBy string) (any, error) {
	return map[string]string{"id": "arr-1", "ship": shipName, "voyage": voyage}, nil
}

func (m *mockIngestService) ConfirmArrival(id string) (any, error) {
	return map[string]string{"id": id, "status": "confirmed"}, nil
}

func (m *mockIngestService) SubmitMeasurement(req any) (any, error) {
	return map[string]string{"id": "meas-1", "status": "delivered"}, nil
}

func (m *mockIngestService) AmendMeasurement(id, amendedBy string, containerCount, teu int, unitPrice string) (any, error) {
	return map[string]string{"id": id, "amended": "true"}, nil
}

func (m *mockIngestService) ListArrivals(shipOpID string, limit int, cursor string) (any, string, bool, error) {
	return m.arrivals, "", false, nil
}

func (m *mockIngestService) GetArrival(id string) (any, error) {
	return map[string]string{"id": id}, nil
}

func (m *mockIngestService) ListMeasurements(limit int, cursor string) (any, string, bool, error) {
	return []any{}, "", false, nil
}

func (m *mockIngestService) GetMeasurement(id string) (any, error) {
	return map[string]string{"id": id}, nil
}

type mockTariffService struct{}

func (m *mockTariffService) Create(rateType, unitPrice, currency, effectiveFrom, maintainedBy string) (any, error) {
	return map[string]any{"id": "tariff-1", "rate_type": rateType, "unit_price": unitPrice}, nil
}

func (m *mockTariffService) Activate(id, actorID string) (any, error) {
	return map[string]string{"id": id, "status": "active"}, nil
}

func (m *mockTariffService) GetByID(id string) (any, error) {
	return map[string]string{"id": id}, nil
}

func (m *mockTariffService) ListAll() (any, error) {
	return []any{}, nil
}

type mockBillingService struct{}

func (m *mockBillingService) GenerateBill(shipName, voyage, shipOpID, period, generatedBy string) (any, error) {
	return map[string]any{"id": "bill-1", "bill_number": "BILL-2026-01-0001", "total": "100.00"}, nil
}

func (m *mockBillingService) GetByID(id string) (any, error) {
	return map[string]string{"id": id}, nil
}

func (m *mockBillingService) ListByShipOperator(opID string, limit int, cursor string) (any, string, bool, error) {
	return []any{}, "", false, nil
}

func (m *mockBillingService) ListByStatus(status string, limit int, cursor string) (any, string, bool, error) {
	return []any{}, "", false, nil
}

func (m *mockBillingService) ListByPeriod(period string, limit int, cursor string) (any, string, bool, error) {
	return []any{}, "", false, nil
}

func (m *mockBillingService) SubmitForReview(billID, submittedBy string) (any, error) {
	return map[string]string{"id": billID, "status": "pending_review"}, nil
}

func (m *mockBillingService) ConfirmBill(billID, confirmedBy string) (any, error) {
	return map[string]string{"id": billID, "status": "confirmed"}, nil
}

func (m *mockBillingService) ReverseBill(billID, reversedBy, reason string) (any, error) {
	return map[string]string{"id": billID, "status": "reversed"}, nil
}

type mockLedgerService struct{}

func (m *mockLedgerService) DisputeBill(billID, disputedBy, reason string) (any, error) {
	return map[string]any{"id": "recon-1", "bill_id": billID, "status": "disputed"}, nil
}

func (m *mockLedgerService) AdjudicateDispute(reconID, adjudicatedBy, note, result string) (any, error) {
	return map[string]any{"id": reconID, "status": "adjudicated"}, nil
}

func (m *mockLedgerService) GetReconByID(id string) (any, error) {
	return map[string]string{"id": id}, nil
}

func (m *mockLedgerService) ListReconsByStatus(status string, limit int, cursor string) (any, string, bool, error) {
	return []any{}, "", false, nil
}

func (m *mockLedgerService) ListAllRecons(limit int, cursor string) (any, string, bool, error) {
	return []any{}, "", false, nil
}

type mockAuditService struct{}

func (m *mockAuditService) Query(actorID, entityType, entityID, action string,
	fromTime, toTime time.Time, limit, offset int) (any, int, error) {
	return []any{}, 0, nil
}

type mockBrokerService struct{}

func (m *mockBrokerService) LatestOffset() int64  { return 42 }
func (m *mockBrokerService) SubscriberCount() int { return 5 }

type mockBatchService struct{ running bool }

func (m *mockBatchService) Run(period, generatedBy string) (any, error) {
	return map[string]any{"period": period, "generated": 10, "skipped": 0}, nil
}

func (m *mockBatchService) IsRunning() bool { return m.running }

func newTestServer(t *testing.T) *Server {
	t.Helper()
	deps := &Deps{
		IngestSvc:   &mockIngestService{},
		TariffSvc:   &mockTariffService{},
		BillingSvc:  &mockBillingService{},
		LedgerSvc:   &mockLedgerService{},
		AuditSvc:    &mockAuditService{},
		Broker:      &mockBrokerService{},
		BatchRunner: &mockBatchService{},
	}
	logger := logging.New("error", "json")
	s := &Server{deps: deps, logger: logger}
	s.router = s.buildRouter()
	return s
}

func TestHandler_HealthCheck(t *testing.T) {
	s := newTestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestHandler_RegisterArrival(t *testing.T) {
	s := newTestServer(t)

	body := `{"ship_name":"MSC-Oscar","voyage_number":"V001","ship_operator_id":"op-1","arrival_time":"2026-03-15T10:00:00Z","registered_by":"captain"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/arrivals", strReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 201 {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandler_RegisterArrival_InvalidJSON(t *testing.T) {
	s := newTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/arrivals", strReader("{invalid"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 400 {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestHandler_RegisterArrival_MissingFields(t *testing.T) {
	s := newTestServer(t)

	body := `{"ship_name":""}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/arrivals", strReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 400 {
		t.Fatalf("expected 400, got %d", w.Code)
	}
}

func TestHandler_GetArrival(t *testing.T) {
	s := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/arrivals/arr-123", nil)
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestHandler_ListArrivals(t *testing.T) {
	s := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/arrivals?page_size=10", nil)
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestHandler_ConfirmArrival(t *testing.T) {
	s := newTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/arrivals/arr-1/confirm", strReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestHandler_SubmitMeasurement(t *testing.T) {
	s := newTestServer(t)

	body := `{"slip_number":"SLIP-001","ship_name":"test","voyage_number":"V1","terminal_operator_id":"t1","measurement_type":"loading","container_count":10,"event_time":"2026-03-15T10:00:00Z"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/measurements", strReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 201 {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandler_CreateTariff(t *testing.T) {
	s := newTestServer(t)

	body := `{"rate_type":"loading","unit_price":"25.00","currency":"CNY","effective_from":"2026-03-15T00:00:00Z","maintained_by":"tariff_office"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tariffs", strReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 201 {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandler_GenerateBill(t *testing.T) {
	s := newTestServer(t)

	body := `{"ship_name":"MSC-Oscar","voyage_number":"V001","ship_operator_id":"op-1","period":"2026-03","generated_by":"system"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bills/generate", strReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 201 {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandler_DisputeBill(t *testing.T) {
	s := newTestServer(t)

	body := `{"disputed_by":"operator-1","reason":"wrong amount"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bills/bill-1/dispute", strReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandler_BatchBilling(t *testing.T) {
	s := newTestServer(t)

	body := `{"period":"2026-03","generated_by":"system"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/billing/batch", strReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandler_BatchBilling_Running(t *testing.T) {
	deps := &Deps{
		IngestSvc:   &mockIngestService{},
		BatchRunner: &mockBatchService{running: true},
	}
	logger := logging.New("error", "json")
	s := &Server{deps: deps, logger: logger}
	s.router = s.buildRouter()

	body := `{"period":"2026-03","generated_by":"system"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/billing/batch", strReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 409 {
		t.Fatalf("expected 409 (batch running), got %d", w.Code)
	}
}

func TestHandler_AuditQuery(t *testing.T) {
	s := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/audit?entity_type=bill&limit=10", nil)
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestHandler_NotFound(t *testing.T) {
	s := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/nonexistent", nil)
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 404 {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestHandler_ConfirmBill(t *testing.T) {
	s := newTestServer(t)

	body := `{"confirmed_by":"reviewer-1"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bills/bill-1/confirm", strReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandler_ReverseBill(t *testing.T) {
	s := newTestServer(t)

	body := `{"reversed_by":"admin","reason":"duplicate"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bills/bill-1/reverse", strReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandler_Adjudicate(t *testing.T) {
	s := newTestServer(t)

	body := `{"adjudicated_by":"judge-1","note":"upheld","result":"uphold"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/reconciliations/recon-1/adjudicate", strReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandler_ListBills(t *testing.T) {
	s := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/bills?status=confirmed&page_size=5", nil)
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestHandler_ListRecons(t *testing.T) {
	s := newTestServer(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/reconciliations?status=disputed", nil)
	w := httptest.NewRecorder()

	s.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func strReader(s string) *strReaderType {
	return &strReaderType{s: s}
}

type strReaderType struct {
	s   string
	pos int
}

func (r *strReaderType) Read(p []byte) (int, error) {
	if r.pos >= len(r.s) {
		return 0, io.EOF
	}
	n := copy(p, r.s[r.pos:])
	r.pos += n
	return n, nil
}
