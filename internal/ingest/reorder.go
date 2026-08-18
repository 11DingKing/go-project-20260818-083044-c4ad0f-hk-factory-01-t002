package ingest

import (
	"fmt"
	"sort"
	"time"

	"portops/internal/domain"
)

// ReorderResult summarises the reordering of out-of-order measurements.
type ReorderResult struct {
	Total     int
	Reordered int
	LateCount int
	Order     []string // slip numbers in correct event-time order
}

// Reorder sorts measurements by event time (not delivery time).
// Late measurements (delivery time >> event time) are identified and
// re-sorted so that the final ordering is stable and deterministic.
//
// Key invariant: the same set of inputs always produces the same output
// ordering, regardless of arrival order. This guarantees "重排后结论稳定"
// (stable conclusions after reordering).
func Reorder(measurements []*domain.OperationMeasurement, lateThreshold time.Duration) *ReorderResult {
	result := &ReorderResult{Total: len(measurements)}

	// Sort by event time, breaking ties by slip number (stable)
	sort.SliceStable(measurements, func(i, j int) bool {
		if !measurements[i].EventTime.Equal(measurements[j].EventTime) {
			return measurements[i].EventTime.Before(measurements[j].EventTime)
		}
		return measurements[i].SlipNumber < measurements[j].SlipNumber
	})

	// Identify late measurements
	for _, m := range measurements {
		if m.IsLate(lateThreshold) {
			result.LateCount++
		}
	}

	// Mark reordered if delivery order differs from event order
	for i, m := range measurements {
		if i > 0 && m.DeliveryTime.Before(measurements[i-1].DeliveryTime) {
			result.Reordered++
		}
	}

	// Build the ordered slip list
	result.Order = make([]string, len(measurements))
	for i, m := range measurements {
		result.Order[i] = m.SlipNumber
	}

	return result
}

// ValidateOrder checks that a list of measurements is in correct event-time order.
func ValidateOrder(measurements []*domain.OperationMeasurement) error {
	for i := 1; i < len(measurements); i++ {
		if measurements[i].EventTime.Before(measurements[i-1].EventTime) {
			return fmt.Errorf("order violation at index %d: %s after %s",
				i, measurements[i].SlipNumber, measurements[i-1].SlipNumber)
		}
	}
	return nil
}

// MergeMeasurements merges two sorted lists of measurements by event time,
// deduplicating by slip number. The first occurrence wins (idempotency).
func MergeMeasurements(existing, incoming []*domain.OperationMeasurement) []*domain.OperationMeasurement {
	seen := make(map[string]bool)
	var result []*domain.OperationMeasurement

	// Add existing first
	for _, m := range existing {
		if !seen[m.SlipNumber] {
			seen[m.SlipNumber] = true
			result = append(result, m)
		}
	}

	// Add incoming (skip duplicates)
	for _, m := range incoming {
		if !seen[m.SlipNumber] {
			seen[m.SlipNumber] = true
			result = append(result, m)
		}
	}

	// Sort the merged result by event time
	sort.SliceStable(result, func(i, j int) bool {
		if !result[i].EventTime.Equal(result[j].EventTime) {
			return result[i].EventTime.Before(result[j].EventTime)
		}
		return result[i].SlipNumber < result[j].SlipNumber
	})

	return result
}

// DetectDuplicates finds slip numbers that appear more than once.
func DetectDuplicates(measurements []*domain.OperationMeasurement) []string {
	counts := make(map[string]int)
	for _, m := range measurements {
		counts[m.SlipNumber]++
	}
	var dups []string
	for slip, count := range counts {
		if count > 1 {
			dups = append(dups, slip)
		}
	}
	sort.Strings(dups)
	return dups
}

// NightShiftDetected reports whether any measurement's event time falls in
// night hours (22:00-06:00), which is relevant for overtime billing.
func NightShiftDetected(measurements []*domain.OperationMeasurement) bool {
	for _, m := range measurements {
		hour := m.EventTime.Hour()
		if hour >= 22 || hour < 6 {
			return true
		}
	}
	return false
}
