package billing

import (
	"testing"
	"time"

	"portops/internal/domain"
)

func TestPricer_PriceLine_Loading(t *testing.T) {
	pricer := NewPricer()

	m := &domain.OperationMeasurement{
		SlipNumber:      "SLIP-001",
		MeasurementType: domain.MeasurementLoading,
		ContainerCount:  10,
		TEU:             15,
		EventTime:       time.Now(),
	}

	tariff := &domain.TariffVersion{
		ID:            "tariff-1",
		VersionNumber: 1,
		RateType:      domain.RateLoading,
		UnitPrice:     "25.50",
		Currency:      "CNY",
		Status:        domain.TariffActive,
	}

	line, err := pricer.PriceLine(m, tariff)
	if err != nil {
		t.Fatalf("PriceLine: %v", err)
	}

	if line.LineTotal != "382.50" {
		t.Fatalf("expected 382.50 (15 * 25.50), got %s", line.LineTotal)
	}
	if line.UnitPrice != "25.50" {
		t.Fatalf("expected unit price 25.50, got %s", line.UnitPrice)
	}
}

func TestPricer_PriceLine_WithDiscount(t *testing.T) {
	pricer := NewPricer()

	m := &domain.OperationMeasurement{
		SlipNumber:      "SLIP-002",
		MeasurementType: domain.MeasurementLoading,
		ContainerCount:  100,
		TEU:             150,
		EventTime:       time.Now(),
	}

	tariff := &domain.TariffVersion{
		ID:            "tariff-2",
		VersionNumber: 2,
		RateType:      domain.RateLoading,
		UnitPrice:     "10.00",
		Currency:      "CNY",
		Status:        domain.TariffActive,
		DiscountRules: []domain.DiscountRule{
			{Name: "bulk", MinTEU: 100, Percentage: "10"},
		},
	}

	line, err := pricer.PriceLine(m, tariff)
	if err != nil {
		t.Fatalf("PriceLine: %v", err)
	}

	// 150 * 10.00 = 1500.00, with 10% discount = 1350.00
	if line.LineTotal != "1350.00" {
		t.Fatalf("expected 1350.00, got %s", line.LineTotal)
	}
}

func TestPricer_SumLines(t *testing.T) {
	pricer := NewPricer()

	lines := []domain.BillLineItem{
		{LineTotal: "100.00"},
		{LineTotal: "200.50"},
		{LineTotal: "50.25"},
	}

	total, err := pricer.SumLines(lines)
	if err != nil {
		t.Fatalf("SumLines: %v", err)
	}

	if total != "350.75" {
		t.Fatalf("expected 350.75, got %s", total)
	}
}

func TestPricer_ReverseTotal(t *testing.T) {
	pricer := NewPricer()

	reversed, err := pricer.ReverseTotal("100.00")
	if err != nil {
		t.Fatalf("ReverseTotal: %v", err)
	}

	if reversed != "-100.00" {
		t.Fatalf("expected -100.00, got %s", reversed)
	}
}

func TestPricer_RateTypeMismatch(t *testing.T) {
	pricer := NewPricer()

	m := &domain.OperationMeasurement{
		MeasurementType: domain.MeasurementLoading,
		ContainerCount:  10,
		EventTime:       time.Now(),
	}

	tariff := &domain.TariffVersion{
		RateType:  domain.RateStorage, // Wrong rate type
		UnitPrice: "10.00",
		Currency:  "CNY",
	}

	_, err := pricer.PriceLine(m, tariff)
	if err == nil {
		t.Fatal("expected error for rate type mismatch")
	}
}

func TestPricer_InvalidUnitPrice(t *testing.T) {
	pricer := NewPricer()

	m := &domain.OperationMeasurement{
		MeasurementType: domain.MeasurementLoading,
		ContainerCount:  10,
		EventTime:       time.Now(),
	}

	tariff := &domain.TariffVersion{
		RateType:  domain.RateLoading,
		UnitPrice: "invalid",
		Currency:  "CNY",
	}

	_, err := pricer.PriceLine(m, tariff)
	if err == nil {
		t.Fatal("expected error for invalid unit price")
	}
}

func TestPricer_FallbackToContainerCount(t *testing.T) {
	pricer := NewPricer()

	m := &domain.OperationMeasurement{
		MeasurementType: domain.MeasurementLoading,
		ContainerCount:  20,
		TEU:             0, // no TEU, should use container count
		EventTime:       time.Now(),
	}

	tariff := &domain.TariffVersion{
		RateType:  domain.RateLoading,
		UnitPrice: "5.00",
		Currency:  "CNY",
		Status:    domain.TariffActive,
	}

	line, err := pricer.PriceLine(m, tariff)
	if err != nil {
		t.Fatalf("PriceLine: %v", err)
	}

	if line.LineTotal != "100.00" {
		t.Fatalf("expected 100.00 (20 * 5.00), got %s", line.LineTotal)
	}
}

func TestFormatAmount(t *testing.T) {
	tests := []struct {
		input, expected string
	}{
		{"100", "100.00"},
		{"100.5", "100.50"},
		{"100.567", "100.57"},
		{"0", "0.00"},
	}

	for _, tt := range tests {
		got := FormatAmount(tt.input)
		if got != tt.expected {
			t.Errorf("FormatAmount(%s) = %s, want %s", tt.input, got, tt.expected)
		}
	}
}

func TestParseAmount(t *testing.T) {
	cents, err := ParseAmount("100.50")
	if err != nil {
		t.Fatalf("ParseAmount: %v", err)
	}
	if cents != 10050 {
		t.Fatalf("expected 10050 cents, got %d", cents)
	}
}

func TestAmountToCents(t *testing.T) {
	if AmountToCents("50.00") != 5000 {
		t.Fatalf("expected 5000, got %d", AmountToCents("50.00"))
	}
	if AmountToCents("invalid") != 0 {
		t.Fatal("expected 0 for invalid input")
	}
}

func TestCentsToString(t *testing.T) {
	s := CentsToString(10050)
	if s != "100.50" {
		t.Fatalf("expected 100.50, got %s", s)
	}
}

func TestValidateAmount(t *testing.T) {
	if err := ValidateAmount("100.50"); err != nil {
		t.Fatalf("valid amount: %v", err)
	}
	if err := ValidateAmount("invalid"); err == nil {
		t.Fatal("expected error for invalid amount")
	}
}

func TestLineCount(t *testing.T) {
	lines := []domain.BillLineItem{
		{LineTotal: "100.00"},
		{LineTotal: "0.00"},
		{LineTotal: "50.00"},
	}

	if LineCount(lines) != 2 {
		t.Fatalf("expected 2 non-zero lines, got %d", LineCount(lines))
	}
}

func TestTotalTEU(t *testing.T) {
	lines := []domain.BillLineItem{
		{TEU: 10},
		{TEU: 20},
		{TEU: 5},
	}

	if TotalTEU(lines) != 35 {
		t.Fatalf("expected 35 TEU, got %d", TotalTEU(lines))
	}
}

func TestSlipNumbers(t *testing.T) {
	lines := []domain.BillLineItem{
		{SlipNumber: "S1"},
		{SlipNumber: "S2"},
	}

	nums := SlipNumbers(lines)
	if len(nums) != 2 || nums[0] != "S1" || nums[1] != "S2" {
		t.Fatalf("unexpected slip numbers: %v", nums)
	}
}

func TestHasNightOvertime(t *testing.T) {
	lines1 := []domain.BillLineItem{
		{IsNightOvertime: false},
		{IsNightOvertime: false},
	}
	if HasNightOvertime(lines1) {
		t.Fatal("expected false for no overtime")
	}

	lines2 := []domain.BillLineItem{
		{IsNightOvertime: false},
		{IsNightOvertime: true},
	}
	if !HasNightOvertime(lines2) {
		t.Fatal("expected true for overtime")
	}
}

func TestPeriodLabel(t *testing.T) {
	t1, _ := time.Parse("2006-01-02", "2026-03-15")
	if PeriodLabel(t1, "monthly") != "2026-03" {
		t.Fatalf("expected 2026-03, got %s", PeriodLabel(t1, "monthly"))
	}

	if PeriodLabel(t1, "quarterly") != "2026-Q1" {
		t.Fatalf("expected 2026-Q1, got %s", PeriodLabel(t1, "quarterly"))
	}
}
