package journal

import (
	"context"
	"fmt"

	"github.com/shopspring/decimal"
)

// PeriodTotals computes per-account debit/credit sums for a period by summing
// the stored decimal strings in Go, preserving full precision.
func (s *Store) periodTotalsGo(ctx context.Context, period string) (*PeriodTotals, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	pt := &PeriodTotals{Period: period}
	totalDebit := decimal.Zero
	totalCredit := decimal.Zero
	byAccount := make(map[string]*AccountTotal)

	rows, err := s.db.QueryContext(ctx,
		`SELECT l.account_code, l.debit, l.credit
		 FROM journal_lines l
		 JOIN journal_entries e ON l.entry_id = e.id
		 WHERE e.billing_period = ? AND e.status = ?
		 ORDER BY l.account_code`, period, string(StatusPosted))
	if err != nil {
		return nil, fmt.Errorf("period totals query: %w", err)
	}
	defer rows.Close()

	count := 0
	seen := make(map[string]struct{})
	for rows.Next() {
		var code, debitStr, creditStr string
		if err := rows.Scan(&code, &debitStr, &creditStr); err != nil {
			return nil, fmt.Errorf("scan totals row: %w", err)
		}
		debit, err := decimal.NewFromString(nonZero(debitStr))
		if err != nil {
			return nil, fmt.Errorf("parse debit %q: %w", debitStr, err)
		}
		credit, err := decimal.NewFromString(nonZero(creditStr))
		if err != nil {
			return nil, fmt.Errorf("parse credit %q: %w", creditStr, err)
		}
		totalDebit = totalDebit.Add(debit)
		totalCredit = totalCredit.Add(credit)

		at, ok := byAccount[code]
		if !ok {
			at = &AccountTotal{AccountCode: code}
			byAccount[code] = at
			seen[code] = struct{}{}
		}
		at.Debit = decimalSum(at.Debit, debit).String()
		at.Credit = decimalSum(at.Credit, credit).String()
		count++
	}
	pt.EntryCount = len(seen)
	pt.TotalDebit = totalDebit.String()
	pt.TotalCredit = totalCredit.String()
	for code := range byAccount {
		pt.NetPerPeriod = append(pt.NetPerPeriod, *byAccount[code])
	}
	return pt, nil
}

// nonZero normalises an empty string to "0" so decimal parsing never fails.
func nonZero(s string) string {
	if s == "" {
		return "0"
	}
	return s
}

// decimalSum parses an existing amount string and adds a decimal to it.
func decimalSum(existing string, add decimal.Decimal) decimal.Decimal {
	d, err := decimal.NewFromString(nonZero(existing))
	if err != nil {
		return add
	}
	return d.Add(add)
}
