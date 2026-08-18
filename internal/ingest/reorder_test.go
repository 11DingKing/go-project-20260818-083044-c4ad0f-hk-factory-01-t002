package ingest

import (
	"testing"
	"time"

	"portops/internal/domain"
)

// TestReorder_OutOfOrderByEventTime verifies that measurements are sorted
// by event time regardless of delivery order.
func TestReorder_OutOfOrderByEventTime(t *testing.T) {
	base := time.Date(2026, 3, 15, 10, 0, 0, 0, time.UTC)

	// Create measurements in wrong order (night shift before day shift)
	measurements := []*domain.OperationMeasurement{
		{SlipNumber: "S3", EventTime: base.Add(8 * time.Hour), DeliveryTime: base.Add(10 * time.Hour)},
		{SlipNumber: "S1", EventTime: base.Add(2 * time.Hour), DeliveryTime: base.Add(9 * time.Hour)},
		{SlipNumber: "S2", EventTime: base.Add(5 * time.Hour), DeliveryTime: base.Add(8 * time.Hour)},
	}

	result := Reorder(measurements, 72*time.Hour)

	if result.Order[0] != "S1" {
		t.Fatalf("expected S1 first, got %s", result.Order[0])
	}
	if result.Order[1] != "S2" {
		t.Fatalf("expected S2 second, got %s", result.Order[1])
	}
	if result.Order[2] != "S3" {
		t.Fatalf("expected S3 third, got %s", result.Order[2])
	}
}

// TestReorder_NightShiftBeforeDayShift verifies the specific scenario from
// the business requirement: night shift records arriving before day shift.
func TestReorder_NightShiftBeforeDayShift(t *testing.T) {
	day := time.Date(2026, 3, 15, 8, 0, 0, 0, time.UTC)
	night := time.Date(2026, 3, 15, 22, 0, 0, 0, time.UTC)
	nextDay := time.Date(2026, 3, 16, 6, 0, 0, 0, time.UTC)

	// Night shift delivered first, day shift second — should be reordered
	measurements := []*domain.OperationMeasurement{
		{SlipNumber: "NIGHT-1", EventTime: night, DeliveryTime: nextDay},
		{SlipNumber: "DAY-1", EventTime: day, DeliveryTime: nextDay.Add(1 * time.Hour)},
	}

	result := Reorder(measurements, 72*time.Hour)

	// Day should come before night (8:00 < 22:00)
	if result.Order[0] != "DAY-1" {
		t.Fatalf("expected DAY-1 first (earlier event time), got %s", result.Order[0])
	}
	if result.Order[1] != "NIGHT-1" {
		t.Fatalf("expected NIGHT-1 second, got %s", result.Order[1])
	}
}

// TestReorder_LateMeasurementsIdentified verifies that late measurements
// (delivery time >> event time) are correctly identified.
func TestReorder_LateMeasurementsIdentified(t *testing.T) {
	now := time.Now()

	measurements := []*domain.OperationMeasurement{
		{SlipNumber: "ON-TIME", EventTime: now.Add(-1 * time.Hour), DeliveryTime: now},
		{SlipNumber: "LATE", EventTime: now.Add(-200 * time.Hour), DeliveryTime: now},
	}

	result := Reorder(measurements, 72*time.Hour)

	if result.LateCount != 1 {
		t.Fatalf("expected 1 late measurement, got %d", result.LateCount)
	}
}

// TestReorder_StableResults verifies that the same input always produces
// the same output ordering, regardless of initial order.
func TestReorder_StableResults(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	// Same timestamps, different initial order
	set1 := []*domain.OperationMeasurement{
		{SlipNumber: "C", EventTime: base.Add(3 * time.Hour)},
		{SlipNumber: "A", EventTime: base.Add(1 * time.Hour)},
		{SlipNumber: "B", EventTime: base.Add(2 * time.Hour)},
	}
	set2 := []*domain.OperationMeasurement{
		{SlipNumber: "A", EventTime: base.Add(1 * time.Hour)},
		{SlipNumber: "B", EventTime: base.Add(2 * time.Hour)},
		{SlipNumber: "C", EventTime: base.Add(3 * time.Hour)},
	}
	set3 := []*domain.OperationMeasurement{
		{SlipNumber: "B", EventTime: base.Add(2 * time.Hour)},
		{SlipNumber: "C", EventTime: base.Add(3 * time.Hour)},
		{SlipNumber: "A", EventTime: base.Add(1 * time.Hour)},
	}

	r1 := Reorder(set1, 72*time.Hour)
	r2 := Reorder(set2, 72*time.Hour)
	r3 := Reorder(set3, 72*time.Hour)

	for i := 0; i < 3; i++ {
		if r1.Order[i] != r2.Order[i] || r2.Order[i] != r3.Order[i] {
			t.Fatalf("ordering not stable at index %d: %v vs %v vs %v",
				i, r1.Order, r2.Order, r3.Order)
		}
	}
}

// TestReorder_TieBreakBySlipNumber verifies that equal event times are
// broken by slip number.
func TestReorder_TieBreakBySlipNumber(t *testing.T) {
	ts := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	measurements := []*domain.OperationMeasurement{
		{SlipNumber: "Z-001", EventTime: ts},
		{SlipNumber: "A-001", EventTime: ts},
		{SlipNumber: "M-001", EventTime: ts},
	}

	result := Reorder(measurements, 72*time.Hour)

	if result.Order[0] != "A-001" {
		t.Fatalf("expected A-001 first, got %s", result.Order[0])
	}
	if result.Order[1] != "M-001" {
		t.Fatalf("expected M-001 second, got %s", result.Order[1])
	}
	if result.Order[2] != "Z-001" {
		t.Fatalf("expected Z-001 third, got %s", result.Order[2])
	}
}

// TestValidateOrder verifies that order validation detects violations.
func TestValidateOrder(t *testing.T) {
	base := time.Now()

	ordered := []*domain.OperationMeasurement{
		{SlipNumber: "A", EventTime: base.Add(1 * time.Hour)},
		{SlipNumber: "B", EventTime: base.Add(2 * time.Hour)},
		{SlipNumber: "C", EventTime: base.Add(3 * time.Hour)},
	}
	if err := ValidateOrder(ordered); err != nil {
		t.Fatalf("valid order rejected: %v", err)
	}

	unordered := []*domain.OperationMeasurement{
		{SlipNumber: "A", EventTime: base.Add(2 * time.Hour)},
		{SlipNumber: "B", EventTime: base.Add(1 * time.Hour)},
	}
	if err := ValidateOrder(unordered); err == nil {
		t.Fatal("expected error for unordered measurements")
	}
}

// TestMergeMeasurements_DedupBySlipNumber verifies that merging deduplicates
// by slip number.
func TestMergeMeasurements_DedupBySlipNumber(t *testing.T) {
	base := time.Now()

	existing := []*domain.OperationMeasurement{
		{SlipNumber: "S1", EventTime: base.Add(1 * time.Hour)},
		{SlipNumber: "S2", EventTime: base.Add(2 * time.Hour)},
	}
	incoming := []*domain.OperationMeasurement{
		{SlipNumber: "S2", EventTime: base.Add(2 * time.Hour)}, // duplicate
		{SlipNumber: "S3", EventTime: base.Add(3 * time.Hour)}, // new
	}

	merged := MergeMeasurements(existing, incoming)

	if len(merged) != 3 {
		t.Fatalf("expected 3 merged (S1, S2, S3), got %d", len(merged))
	}

	// Should be sorted by event time
	if merged[0].SlipNumber != "S1" {
		t.Fatalf("expected S1 first, got %s", merged[0].SlipNumber)
	}
	if merged[2].SlipNumber != "S3" {
		t.Fatalf("expected S3 last, got %s", merged[2].SlipNumber)
	}
}

// TestDetectDuplicates finds slip numbers appearing more than once.
func TestDetectDuplicates(t *testing.T) {
	measurements := []*domain.OperationMeasurement{
		{SlipNumber: "S1"},
		{SlipNumber: "S2"},
		{SlipNumber: "S1"}, // duplicate
		{SlipNumber: "S3"},
		{SlipNumber: "S2"}, // duplicate
	}

	dups := DetectDuplicates(measurements)

	if len(dups) != 2 {
		t.Fatalf("expected 2 duplicate slip numbers, got %d", len(dups))
	}
}

// TestNightShiftDetected checks if night hours are detected.
func TestNightShiftDetected(t *testing.T) {
	day := []*domain.OperationMeasurement{
		{EventTime: time.Date(2026, 1, 1, 14, 0, 0, 0, time.UTC)},
	}
	if NightShiftDetected(day) {
		t.Fatal("expected no night shift for daytime measurement")
	}

	night := []*domain.OperationMeasurement{
		{EventTime: time.Date(2026, 1, 1, 23, 0, 0, 0, time.UTC)},
	}
	if !NightShiftDetected(night) {
		t.Fatal("expected night shift for 23:00 measurement")
	}

	earlyMorning := []*domain.OperationMeasurement{
		{EventTime: time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC)},
	}
	if !NightShiftDetected(earlyMorning) {
		t.Fatal("expected night shift for 03:00 measurement")
	}
}

// TestReorder_EmptyInput handles empty input gracefully.
func TestReorder_EmptyInput(t *testing.T) {
	result := Reorder(nil, 72*time.Hour)
	if result.Total != 0 {
		t.Fatalf("expected 0 total for empty input, got %d", result.Total)
	}
}

// TestReorder_SingleMeasurement handles single measurement.
func TestReorder_SingleMeasurement(t *testing.T) {
	now := time.Now()
	measurements := []*domain.OperationMeasurement{
		{SlipNumber: "ONLY", EventTime: now},
	}

	result := Reorder(measurements, 72*time.Hour)
	if len(result.Order) != 1 || result.Order[0] != "ONLY" {
		t.Fatalf("expected single item ONLY, got %v", result.Order)
	}
}
