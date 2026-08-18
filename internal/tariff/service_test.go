package tariff

import (
	"testing"
	"time"

	"portops/internal/clock"
	"portops/internal/domain"
	"portops/internal/idgen"
	"portops/internal/logging"
	"portops/internal/storage"
)

func setupTariffTest(t *testing.T) (*Service, *storage.Engine) {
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
	repo := NewRepository(engine)
	svc := NewService(repo, ig, clk, logger)
	return svc, engine
}

func TestTariffService_Create(t *testing.T) {
	svc, _ := setupTariffTest(t)

	now := time.Now()
	tariff, err := svc.Create(domain.RateLoading, "25.00", "CNY", now, "tariff_office")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if tariff.ID == "" {
		t.Fatal("expected non-empty ID")
	}
	if tariff.Status != domain.TariffDraft {
		t.Fatalf("expected draft status, got %s", tariff.Status)
	}
	if tariff.VersionNumber != 1 {
		t.Fatalf("expected version 1, got %d", tariff.VersionNumber)
	}
	if tariff.SchemaVersion != 3 {
		t.Fatalf("expected schema version 3, got %d", tariff.SchemaVersion)
	}
}

func TestTariffService_Activate(t *testing.T) {
	svc, _ := setupTariffTest(t)

	now := time.Now()
	tariff, _ := svc.Create(domain.RateLoading, "25.00", "CNY", now, "tariff_office")

	activated, err := svc.Activate(tariff.ID, "tariff_office")
	if err != nil {
		t.Fatalf("Activate: %v", err)
	}

	if activated.Status != domain.TariffActive {
		t.Fatalf("expected active status, got %s", activated.Status)
	}
	if activated.ActivatedAt == nil {
		t.Fatal("expected non-nil ActivatedAt")
	}
}

func TestTariffService_ActivateSupersedes(t *testing.T) {
	svc, _ := setupTariffTest(t)

	now := time.Now()
	t1, _ := svc.Create(domain.RateLoading, "25.00", "CNY", now, "tariff_office")
	_, _ = svc.Activate(t1.ID, "tariff_office")

	// Create and activate v2 — should supersede v1
	t2, _ := svc.Create(domain.RateLoading, "30.00", "CNY", now.Add(1*time.Hour), "tariff_office")
	activated2, err := svc.Activate(t2.ID, "tariff_office")
	if err != nil {
		t.Fatalf("Activate v2: %v", err)
	}

	if activated2.Status != domain.TariffActive {
		t.Fatalf("expected v2 active, got %s", activated2.Status)
	}

	// Verify v1 is superseded
	t1Updated, _ := svc.GetByID(t1.ID)
	if t1Updated.Status != domain.TariffSuperseded {
		t.Fatalf("expected v1 superseded, got %s", t1Updated.Status)
	}
	if t1Updated.EffectiveTo == nil {
		t.Fatal("expected v1 to have effective_to set")
	}
}

func TestTariffService_GetByID(t *testing.T) {
	svc, _ := setupTariffTest(t)

	now := time.Now()
	tariff, _ := svc.Create(domain.RateUnloading, "15.00", "CNY", now, "tariff_office")

	retrieved, err := svc.GetByID(tariff.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if retrieved.UnitPrice != "15.00" {
		t.Fatalf("expected unit price 15.00, got %s", retrieved.UnitPrice)
	}
}

func TestTariffService_GetActiveForRateType(t *testing.T) {
	svc, _ := setupTariffTest(t)

	now := time.Now()
	tariff, _ := svc.Create(domain.RateLoading, "25.00", "CNY", now, "tariff_office")
	_, _ = svc.Activate(tariff.ID, "tariff_office")

	active, err := svc.GetActiveForRateType(domain.RateLoading)
	if err != nil {
		t.Fatalf("GetActiveForRateType: %v", err)
	}
	if active.ID != tariff.ID {
		t.Fatalf("expected active tariff ID %s, got %s", tariff.ID, active.ID)
	}
}

func TestTariffService_ListAll(t *testing.T) {
	svc, _ := setupTariffTest(t)

	now := time.Now()
	_, _ = svc.Create(domain.RateLoading, "25.00", "CNY", now, "tariff_office")
	_, _ = svc.Create(domain.RateUnloading, "15.00", "CNY", now, "tariff_office")

	all, err := svc.ListAll()
	if err != nil {
		t.Fatalf("ListAll: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("expected 2 tariffs, got %d", len(all))
	}
}

func TestTariffService_VersionEvolution(t *testing.T) {
	svc, _ := setupTariffTest(t)

	// Create v1, activate, then create v2 and activate
	now := time.Now()
	t1, _ := svc.Create(domain.RateStorage, "5.00", "CNY", now, "tariff_office")
	_, _ = svc.Activate(t1.ID, "tariff_office")

	t2, _ := svc.Create(domain.RateStorage, "7.00", "CNY", now.Add(24*time.Hour), "tariff_office")
	_, _ = svc.Activate(t2.ID, "tariff_office")

	// Active should be v2
	active, _ := svc.GetActiveForRateType(domain.RateStorage)
	if active.VersionNumber != 2 {
		t.Fatalf("expected active version 2, got %d", active.VersionNumber)
	}
	if active.UnitPrice != "7.00" {
		t.Fatalf("expected unit price 7.00, got %s", active.UnitPrice)
	}

	// v1 should be superseded
	t1Check, _ := svc.GetByID(t1.ID)
	if t1Check.Status != domain.TariffSuperseded {
		t.Fatalf("expected v1 superseded, got %s", t1Check.Status)
	}
}

func TestTariffService_IsEffectiveAt(t *testing.T) {
	now := time.Now()
	tariff := &domain.TariffVersion{
		RateType:      domain.RateLoading,
		EffectiveFrom: now.Add(-1 * time.Hour),
		Status:        domain.TariffActive,
	}

	if !tariff.IsEffectiveAt(now) {
		t.Fatal("expected tariff to be effective now")
	}

	past := now.Add(-2 * time.Hour)
	if tariff.IsEffectiveAt(past) {
		t.Fatal("expected tariff not effective before effective_from")
	}
}

func TestTariffService_AppliesTo(t *testing.T) {
	tests := []struct {
		rateType domain.RateType
		mType    domain.MeasurementType
		expected bool
	}{
		{domain.RateLoading, domain.MeasurementLoading, true},
		{domain.RateUnloading, domain.MeasurementUnloading, true},
		{domain.RateStorage, domain.MeasurementStorage, true},
		{domain.RateNightOvertime, domain.MeasurementNightOT, true},
		{domain.RateLoading, domain.MeasurementUnloading, false},
		{domain.RateStorage, domain.MeasurementLoading, false},
	}

	for _, tt := range tests {
		tariff := &domain.TariffVersion{RateType: tt.rateType}
		if tariff.AppliesTo(tt.mType) != tt.expected {
			t.Errorf("AppliesTo(%s, %s) = %v, want %v",
				tt.rateType, tt.mType, !tt.expected, tt.expected)
		}
	}
}

func TestTariffService_MigrateIfNeeded(t *testing.T) {
	svc, _ := setupTariffTest(t)

	// V1 data without currency
	v1Data := []byte(`{"id":"t1","unit_price":"10.00","schema_version":1}`)

	migrated, err := svc.MigrateIfNeeded(v1Data, 1)
	if err != nil {
		t.Fatalf("MigrateIfNeeded: %v", err)
	}

	// Should be at current version
	// The migration should have added currency field
	if string(migrated) == string(v1Data) {
		t.Fatal("expected data to be modified by migration")
	}
}

func TestTariffService_ActivateNonDraft(t *testing.T) {
	svc, _ := setupTariffTest(t)

	now := time.Now()
	tariff, _ := svc.Create(domain.RateLoading, "25.00", "CNY", now, "tariff_office")
	_, _ = svc.Activate(tariff.ID, "tariff_office")

	// Try to activate again — should fail
	_, err := svc.Activate(tariff.ID, "tariff_office")
	if err == nil {
		t.Fatal("expected error activating non-draft tariff")
	}
}
