package billing

import (
	"fmt"
	"strconv"

	"portops/internal/domain"

	"github.com/shopspring/decimal"
)

// Pricer calculates line totals from measurements and tariff versions.
type Pricer struct{}

func NewPricer() *Pricer { return &Pricer{} }

// PriceLine calculates the total for a single measurement line.
// Uses the tariff's unit price and the measurement's container/TEU count.
func (p *Pricer) PriceLine(m *domain.OperationMeasurement, tariff *domain.TariffVersion) (*domain.BillLineItem, error) {
	if !tariff.AppliesTo(m.MeasurementType) {
		return nil, fmt.Errorf("tariff %s does not apply to %s",
			tariff.RateType, m.MeasurementType)
	}

	unitPrice, err := decimal.NewFromString(tariff.UnitPrice)
	if err != nil {
		return nil, fmt.Errorf("parse unit price %s: %w", tariff.UnitPrice, err)
	}

	// Use TEU if available, otherwise container count
	qty := m.TEU
	if qty == 0 {
		qty = m.ContainerCount
	}
	if qty <= 0 {
		qty = m.ContainerCount
	}

	lineTotal := unitPrice.Mul(decimal.NewFromInt(int64(qty)))

	// Apply discount rules
	for _, rule := range tariff.DiscountRules {
		if rule.MinTEU > 0 && qty >= rule.MinTEU {
			pct, err := decimal.NewFromString(rule.Percentage)
			if err != nil {
				continue
			}
			discount := lineTotal.Mul(pct).Div(decimal.NewFromInt(100))
			lineTotal = lineTotal.Sub(discount)
		}
	}

	line := &domain.BillLineItem{
		SlipNumber:      m.SlipNumber,
		MeasurementID:   m.ID,
		MeasurementType: m.MeasurementType,
		ContainerCount:  m.ContainerCount,
		TEU:             qty,
		UnitPrice:       tariff.UnitPrice,
		LineTotal:       lineTotal.StringFixed(2),
		IsNightOvertime: m.IsNightOvertime,
		EventTime:       m.EventTime,
	}
	return line, nil
}

// SumLines calculates the total from multiple line items.
func (p *Pricer) SumLines(lines []domain.BillLineItem) (string, error) {
	total := decimal.Zero
	for _, line := range lines {
		lt, err := decimal.NewFromString(line.LineTotal)
		if err != nil {
			return "", fmt.Errorf("parse line total %s: %w", line.LineTotal, err)
		}
		total = total.Add(lt)
	}
	return total.StringFixed(2), nil
}

// ReverseTotal negates a total string (for reversal/offset bills).
func (p *Pricer) ReverseTotal(total string) (string, error) {
	t, err := decimal.NewFromString(total)
	if err != nil {
		return "", fmt.Errorf("parse total %s: %w", total, err)
	}
	return t.Neg().StringFixed(2), nil
}

// FormatAmount formats a decimal string to fixed 2 decimal places.
func FormatAmount(s string) string {
	d, err := decimal.NewFromString(s)
	if err != nil {
		return s
	}
	return d.StringFixed(2)
}

// ParseAmount parses a decimal string to cents (int64).
func ParseAmount(s string) (int64, error) {
	d, err := decimal.NewFromString(s)
	if err != nil {
		return 0, err
	}
	cents := d.Mul(decimal.NewFromInt(100))
	return cents.IntPart(), nil
}

// AmountToCents converts a decimal amount string to cents.
func AmountToCents(s string) int64 {
	c, err := ParseAmount(s)
	if err != nil {
		return 0
	}
	return c
}

// CentsToString converts cents to a decimal amount string.
func CentsToString(cents int64) string {
	d := decimal.NewFromInt(cents).Div(decimal.NewFromInt(100))
	return d.StringFixed(2)
}

// ValidateAmount checks that a string is a valid decimal.
func ValidateAmount(s string) error {
	_, err := decimal.NewFromString(s)
	if err != nil {
		return fmt.Errorf("invalid amount %q: %w", s, err)
	}
	return nil
}

// LineCount returns the number of billable lines (non-zero total).
func LineCount(lines []domain.BillLineItem) int {
	count := 0
	for _, l := range lines {
		if l.LineTotal != "" && l.LineTotal != "0.00" {
			count++
		}
	}
	return count
}

// TotalTEU sums the TEU across all line items.
func TotalTEU(lines []domain.BillLineItem) int {
	total := 0
	for _, l := range lines {
		total += l.TEU
	}
	return total
}

// SlipNumbers extracts all slip numbers from line items.
func SlipNumbers(lines []domain.BillLineItem) []string {
	nums := make([]string, 0, len(lines))
	for _, l := range lines {
		nums = append(nums, l.SlipNumber)
	}
	return nums
}

// HasNightOvertime reports whether any line item is a night overtime charge.
func HasNightOvertime(lines []domain.BillLineItem) bool {
	for _, l := range lines {
		if l.IsNightOvertime {
			return true
		}
	}
	return false
}

// FormatInt is a helper to format integers.
func FormatInt(n int) string {
	return strconv.Itoa(n)
}
