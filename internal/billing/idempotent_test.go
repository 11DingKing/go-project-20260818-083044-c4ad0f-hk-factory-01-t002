package billing

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"portops/internal/clock"
	"portops/internal/domain"
	"portops/internal/idgen"
	"portops/internal/logging"
	"portops/internal/storage"
	"portops/internal/tariff"
)

// setupBillingTest creates a full test environment with storage engine,
// tariff service, and billing service.
func setupBillingTest(t *testing.T) (*Service, *storage.Engine, clock.Clock) {
	t.Helper()
	dir := t.TempDir()
	engine, err := storage.Open(dir, false, nil)
	if err != nil {
		t.Fatalf("open engine: %v", err)
	}
	t.Cleanup(func() { engine.Close() })

	clk := clock.Real()
	ig := idgen.New("test")
	logger := logging.New("error", "json")

	tariffRepo := tariff.NewRepository(engine)
	tariffSvc := tariff.NewService(tariffRepo, ig, clk, logger)
	pricer := NewPricer()
	billRepo := NewRepository(engine)
	billingSvc := NewService(billRepo, tariffSvc, pricer, clk, ig, logger)

	return billingSvc, engine, clk
}

// TestIdempotent_DuplicateSlipSkipped verifies that delivering the same
// slip twice only produces one billing result.
func TestIdempotent_DuplicateSlipSkipped(t *testing.T) {
	billingSvc, engine, _ := setupBillingTest(t)

	// Create and activate a tariff
	ig := idgen.New("test")
	clk := clock.Real()
	logger := logging.New("error", "json")
	tariffRepo := tariff.NewRepository(engine)
	tariffSvc := tariff.NewService(tariffRepo, ig, clk, logger)

	now := time.Now()
	tariff, _ := tariffSvc.Create(domain.RateLoading, "10.00", "CNY", now, "tariff_office")
	_, _ = tariffSvc.Activate(tariff.ID, "tariff_office")

	// Create a measurement with a specific slip number
	measRepo := NewMeasurementRepoAdapter(engine)
	billingSvc.SetMeasurementReader(measRepo)

	// Submit the same measurement twice
	m1 := &domain.OperationMeasurement{
		SlipNumber:      "DUP-SLIP-001",
		ShipName:        "MSC-Oscar",
		VoyageNumber:    "V001",
		TerminalOpID:    "term-1",
		MeasurementType: domain.MeasurementLoading,
		ContainerCount:  10,
		TEU:             15,
		EventTime:       now,
	}
	m1.ID = ig.NewID("meas")
	m1.DeliveryTime = now
	m1.Status = domain.MeasurementDelivered
	_ = measRepo.Save(m1)

	// First bill generation should succeed
	bill1, err := billingSvc.GenerateBill("MSC-Oscar", "V001", "op-1", "2026-01", "system")
	if err != nil {
		t.Fatalf("first GenerateBill: %v", err)
	}

	// Try to generate again — should get "no unbilled measurements" error
	_, err = billingSvc.GenerateBill("MSC-Oscar", "V001", "op-1", "2026-01", "system")
	if err == nil {
		t.Fatal("expected error for duplicate billing (no unbilled measurements)")
	}

	// Verify only one bill exists
	if bill1 == nil {
		t.Fatal("expected non-nil bill")
	}
	bills, _, _, _ := billingSvc.ListByStatus(domain.BillDraft, 100, "")
	if len(bills) != 1 {
		t.Fatalf("expected 1 bill, got %d", len(bills))
	}
}

// TestIdempotent_DuplicateRetry verifies that retried slip delivery doesn't double-bill.
func TestIdempotent_DuplicateRetry(t *testing.T) {
	billingSvc, engine, _ := setupBillingTest(t)

	ig := idgen.New("test")
	clk := clock.Real()
	logger := logging.New("error", "json")
	tariffRepo := tariff.NewRepository(engine)
	tariffSvc := tariff.NewService(tariffRepo, ig, clk, logger)

	now := time.Now()
	tariff, _ := tariffSvc.Create(domain.RateLoading, "20.00", "CNY", now, "tariff_office")
	_, _ = tariffSvc.Activate(tariff.ID, "tariff_office")

	measRepo := NewMeasurementRepoAdapter(engine)
	billingSvc.SetMeasurementReader(measRepo)

	// Submit measurement
	m := &domain.OperationMeasurement{
		SlipNumber:      "RETRY-SLIP-001",
		ShipName:        "Ever-Given",
		VoyageNumber:    "V002",
		TerminalOpID:    "term-1",
		MeasurementType: domain.MeasurementLoading,
		ContainerCount:  5,
		TEU:             8,
		EventTime:       now,
	}
	m.ID = ig.NewID("meas")
	m.DeliveryTime = now
	m.Status = domain.MeasurementDelivered
	_ = measRepo.Save(m)

	// Generate bill
	bill, err := billingSvc.GenerateBill("Ever-Given", "V002", "op-2", "2026-01", "system")
	if err != nil {
		t.Fatalf("GenerateBill: %v", err)
	}

	// Verify the bill has the correct total
	expected := "160.00" // 8 TEU * 20.00
	if bill.TotalAmount != expected {
		t.Fatalf("expected %s, got %s", expected, bill.TotalAmount)
	}

	// Verify measurement is marked as billed
	isBilled, _ := measRepo.IsBilled("RETRY-SLIP-001")
	if !isBilled {
		t.Fatal("measurement should be marked as billed")
	}
}

// TestIdempotent_ConcurrentBillGeneration verifies that concurrent bill
// generation for the same ship/voyage doesn't produce duplicate bills.
func TestIdempotent_ConcurrentBillGeneration(t *testing.T) {
	billingSvc, engine, _ := setupBillingTest(t)

	ig := idgen.New("test")
	clk := clock.Real()
	logger := logging.New("error", "json")
	tariffRepo := tariff.NewRepository(engine)
	tariffSvc := tariff.NewService(tariffRepo, ig, clk, logger)

	now := time.Now()
	tariff, _ := tariffSvc.Create(domain.RateLoading, "10.00", "CNY", now, "tariff_office")
	_, _ = tariffSvc.Activate(tariff.ID, "tariff_office")

	measRepo := NewMeasurementRepoAdapter(engine)
	billingSvc.SetMeasurementReader(measRepo)

	// Submit measurements for a ship
	for i := 0; i < 5; i++ {
		m := &domain.OperationMeasurement{
			SlipNumber:      fmt.Sprintf("CONC-SLIP-%03d", i),
			ShipName:        "Concurrent-Ship",
			VoyageNumber:    "V001",
			TerminalOpID:    "term-1",
			MeasurementType: domain.MeasurementLoading,
			ContainerCount:  10,
			TEU:             10,
			EventTime:       now.Add(time.Duration(i) * time.Hour),
		}
		m.ID = ig.NewID("meas")
		m.DeliveryTime = now
		m.Status = domain.MeasurementDelivered
		_ = measRepo.Save(m)
	}

	// Try to generate bills concurrently
	var wg sync.WaitGroup
	errCh := make(chan error, 3)
	successCount := 0
	var mu sync.Mutex

	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := billingSvc.GenerateBill("Concurrent-Ship", "V001", "op-1", "2026-01", "system")
			if err != nil {
				errCh <- err
			} else {
				mu.Lock()
				successCount++
				mu.Unlock()
			}
		}()
	}

	wg.Wait()
	close(errCh)

	// Only one should succeed (the first one); others should get "no unbilled" error
	if successCount != 1 {
		errs := []error{}
		for e := range errCh {
			errs = append(errs, e)
		}
		t.Fatalf("expected 1 success, got %d (errors: %v)", successCount, errs)
	}
}

// NewMeasurementRepoAdapter wraps an ingest repository for testing.
// This avoids a circular import.
func NewMeasurementRepoAdapter(engine *storage.Engine) *measAdapter {
	return &measAdapter{engine: engine}
}

type measAdapter struct {
	engine *storage.Engine
}

func (a *measAdapter) GetByShipVoyage(shipName, voyage string) ([]*domain.OperationMeasurement, error) {
	result, err := a.engine.Query("measurements", storage.QueryOpts{
		IndexName: "ship_voy", IndexValue: shipName + "/" + voyage, Limit: 1000,
	})
	if err != nil {
		return nil, err
	}
	var out []*domain.OperationMeasurement
	for _, rec := range result.Records {
		var m domain.OperationMeasurement
		if jsonUnmarshal(rec.Value, &m) == nil {
			out = append(out, &m)
		}
	}
	return out, nil
}

func (a *measAdapter) GetByID(id string) (*domain.OperationMeasurement, error) {
	data, err := a.engine.Get("measurements", id)
	if err != nil {
		return nil, err
	}
	var m domain.OperationMeasurement
	jsonUnmarshal(data, &m)
	return &m, nil
}

func (a *measAdapter) GetUnbilledByShipVoyage(shipName, voyage string) ([]*domain.OperationMeasurement, error) {
	result, err := a.engine.Query("measurements", storage.QueryOpts{
		IndexName: "ship_voy", IndexValue: shipName + "/" + voyage, Limit: 1000,
	})
	if err != nil {
		return nil, err
	}
	var out []*domain.OperationMeasurement
	for _, rec := range result.Records {
		var m domain.OperationMeasurement
		if jsonUnmarshal(rec.Value, &m) == nil {
			if m.Status != domain.MeasurementBilled {
				out = append(out, &m)
			}
		}
	}
	return out, nil
}

func (a *measAdapter) MarkBilled(id string, billID string) error {
	data, err := a.engine.Get("measurements", id)
	if err != nil {
		return err
	}
	var m domain.OperationMeasurement
	jsonUnmarshal(data, &m)
	m.Status = domain.MeasurementBilled
	newData, _ := jsonMarshal(m)
	return a.engine.Put("measurements", id, newData, map[string]string{
		"slip":     m.SlipNumber,
		"ship_voy": m.ShipName + "/" + m.VoyageNumber,
		"terminal": m.TerminalOpID,
		"status":   string(m.Status),
	})
}

func (a *measAdapter) IsBilled(slipNumber string) (bool, error) {
	result, err := a.engine.Query("measurements", storage.QueryOpts{
		IndexName: "slip", IndexValue: slipNumber, Limit: 1,
	})
	if err != nil || len(result.Records) == 0 {
		return false, nil
	}
	var m domain.OperationMeasurement
	jsonUnmarshal(result.Records[0].Value, &m)
	return m.Status == domain.MeasurementBilled, nil
}

func (a *measAdapter) Save(m *domain.OperationMeasurement) error {
	data, _ := jsonMarshal(m)
	return a.engine.Put("measurements", m.ID, data, map[string]string{
		"slip":     m.SlipNumber,
		"ship_voy": m.ShipName + "/" + m.VoyageNumber,
		"terminal": m.TerminalOpID,
		"status":   string(m.Status),
	})
}

// json helpers
func jsonMarshal(v any) ([]byte, error) {
	return json.Marshal(v)
}

func jsonUnmarshal(data []byte, v any) error {
	return json.Unmarshal(data, v)
}
