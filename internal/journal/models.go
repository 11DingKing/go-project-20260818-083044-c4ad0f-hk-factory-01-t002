package journal

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

// EntryStatus reflects whether a journal entry is a normal posting or a reversal.
type EntryStatus string

const (
	StatusPosted   EntryStatus = "posted"
	StatusReversed EntryStatus = "reversed"
)

// Line is one debit or credit leg of a journal entry.
type Line struct {
	ID          string `json:"id"`
	EntryID     string `json:"entry_id"`
	AccountCode string `json:"account_code"`
	Description string `json:"description"`
	Debit       string `json:"debit"`
	Credit      string `json:"credit"`
	LineNo      int    `json:"line_no"`
}

// IsDebit reports whether this leg is a debit (non-zero debit, zero credit).
func (l Line) IsDebit() bool {
	return l.Debit != "" && l.Debit != "0" && (l.Credit == "" || l.Credit == "0")
}

// Amount returns the non-zero leg amount as a decimal.
func (l Line) Amount() (decimal.Decimal, error) {
	if l.IsDebit() {
		return decimal.NewFromString(l.Debit)
	}
	return decimal.NewFromString(l.Credit)
}

// Entry is a balanced double-entry journal posting.
type Entry struct {
	ID             string      `json:"id"`
	EntryNumber    string      `json:"entry_number"`
	BillID         string      `json:"bill_id"`
	BillingPeriod  string      `json:"billing_period"`
	ShipOperatorID string      `json:"ship_operator_id"`
	ReversalOf     string      `json:"reversal_of,omitempty"`
	Description    string      `json:"description"`
	TotalAmount    string      `json:"total_amount"`
	Currency       string      `json:"currency"`
	Status         EntryStatus `json:"status"`
	PostedBy       string      `json:"posted_by"`
	PostedAt       time.Time   `json:"posted_at"`
	SchemaVersion  int         `json:"schema_version"`
	Lines          []Line      `json:"lines"`
}

// IsReversal reports whether this entry reverses another.
func (e *Entry) IsReversal() bool { return e.ReversalOf != "" }

// SumDebits returns the total of all debit legs.
func (e *Entry) SumDebits() (decimal.Decimal, error) {
	sum := decimal.Zero
	for _, l := range e.Lines {
		if !l.IsDebit() {
			continue
		}
		d, err := decimal.NewFromString(l.Debit)
		if err != nil {
			return decimal.Zero, fmt.Errorf("parse debit %q: %w", l.Debit, err)
		}
		sum = sum.Add(d)
	}
	return sum, nil
}

// SumCredits returns the total of all credit legs.
func (e *Entry) SumCredits() (decimal.Decimal, error) {
	sum := decimal.Zero
	for _, l := range e.Lines {
		if l.IsDebit() {
			continue
		}
		d, err := decimal.NewFromString(l.Credit)
		if err != nil {
			return decimal.Zero, fmt.Errorf("parse credit %q: %w", l.Credit, err)
		}
		sum = sum.Add(d)
	}
	return sum, nil
}

// IsBalanced reports whether total debits equal total credits.
func (e *Entry) IsBalanced() (bool, error) {
	debits, err := e.SumDebits()
	if err != nil {
		return false, err
	}
	credits, err := e.SumCredits()
	if err != nil {
		return false, err
	}
	return debits.Equal(credits), nil
}

// BillLineSnapshot is one revenue line of a bill, mapped to an account.
type BillLineSnapshot struct {
	AccountCode string `json:"account_code"`
	Amount      string `json:"amount"`
	Description string `json:"description"`
}

// BillSnapshot is the bill data the journal needs to post an entry.
// It decouples the journal from the billing domain.
type BillSnapshot struct {
	BillID         string             `json:"bill_id"`
	BillNumber     string             `json:"bill_number"`
	ShipOperatorID string             `json:"ship_operator_id"`
	BillingPeriod  string             `json:"billing_period"`
	TotalAmount    string             `json:"total_amount"`
	Currency       string             `json:"currency"`
	Lines          []BillLineSnapshot `json:"lines"`
}

// PeriodTotals aggregates the journal for one billing period.
type PeriodTotals struct {
	Period       string         `json:"period"`
	EntryCount   int            `json:"entry_count"`
	TotalDebit   string         `json:"total_debit"`
	TotalCredit  string         `json:"total_credit"`
	Currency     string         `json:"currency"`
	NetPerPeriod []AccountTotal `json:"net_per_account"`
}

// AccountTotal is the net debit/credit balance for one account.
type AccountTotal struct {
	AccountCode string `json:"account_code"`
	Debit       string `json:"debit"`
	Credit      string `json:"credit"`
}
