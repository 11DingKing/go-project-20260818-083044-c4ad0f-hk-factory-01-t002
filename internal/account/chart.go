package account

import (
	"fmt"
	"sort"
	"sync"
)

// AccountType classifies how an account behaves in double-entry bookkeeping.
type AccountType string

const (
	TypeAsset       AccountType = "asset"
	TypeLiability   AccountType = "liability"
	TypeRevenue     AccountType = "revenue"
	TypeContraAsset AccountType = "contra_asset"
)

// Side identifies the column a journal line touches.
type Side string

const (
	SideDebit  Side = "debit"
	SideCredit Side = "credit"
)

// Account is a single ledger account in the chart of accounts.
type Account struct {
	Code string      `json:"code"`
	Name string      `json:"name"`
	Type AccountType `json:"type"`
}

// NormalBalance reports whether the account grows on debit or credit.
// Assets grow on debit; liabilities, revenue and contra-assets grow on credit.
func (a Account) NormalBalance() Side {
	if a.Type == TypeAsset {
		return SideDebit
	}
	return SideCredit
}

// Sentinel errors for chart operations, checkable with errors.Is.
var (
	ErrUnknownAccount   = chartError{code: "UNKNOWN_ACCOUNT", message: "account code is not registered"}
	ErrDuplicateAccount = chartError{code: "DUPLICATE_ACCOUNT", message: "account code already registered"}
	ErrUnbalancedLine   = chartError{code: "UNBALANCED_LINE", message: "a line must debit or credit exactly one side"}
	ErrWrongSide        = chartError{code: "WRONG_SIDE", message: "amount posted on the wrong side for this account"}
)

type chartError struct {
	code    string
	message string
}

func (c chartError) Error() string { return c.code + ": " + c.message }

// Is makes each sentinel distinct by code so errors.Is can tell them apart.
func (c chartError) Is(target error) bool {
	o, ok := target.(chartError)
	return ok && o.code == c.code
}

// Chart is the registry of ledger accounts. It is concurrency-safe and
// validates journal lines before they reach the persistence layer.
type Chart struct {
	mu       sync.RWMutex
	accounts map[string]Account
}

// NewChart returns a chart seeded with the standard port-operations accounts.
func NewChart() *Chart {
	c := &Chart{accounts: make(map[string]Account)}
	for _, a := range defaultAccounts {
		c.accounts[a.Code] = a
	}
	return c
}

// Register adds a new account. Rejects duplicates and empty codes.
func (c *Chart) Register(a Account) error {
	if a.Code == "" {
		return fmt.Errorf("%w: empty code", ErrValidation)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.accounts[a.Code]; exists {
		return fmt.Errorf("%w: %s", ErrDuplicateAccount, a.Code)
	}
	c.accounts[a.Code] = a
	return nil
}

// Get retrieves an account by code.
func (c *Chart) Get(code string) (Account, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	a, ok := c.accounts[code]
	if !ok {
		return Account{}, fmt.Errorf("%w: %s", ErrUnknownAccount, code)
	}
	return a, nil
}

// Has reports whether a code is registered.
func (c *Chart) Has(code string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	_, ok := c.accounts[code]
	return ok
}

// Codes returns every registered code in sorted order.
func (c *Chart) Codes() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]string, 0, len(c.accounts))
	for k := range c.accounts {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ValidateLine checks that a journal line touches exactly one side and that
// the account exists and is posted on a side consistent with postings
// (both sides may carry a zero placeholder, but at most one side is non-zero).
func (c *Chart) ValidateLine(code string, debit, credit string) error {
	c.mu.RLock()
	_, ok := c.accounts[code]
	c.mu.RUnlock()
	if !ok {
		return fmt.Errorf("%w: %s", ErrUnknownAccount, code)
	}
	hasDebit := debit != "" && debit != "0"
	hasCredit := credit != "" && credit != "0"
	if hasDebit == hasCredit {
		// Either both empty/zero or both non-zero — invalid for a single leg.
		return fmt.Errorf("%w: code=%s debit=%s credit=%s", ErrUnbalancedLine, code, debit, credit)
	}
	return nil
}

// Standard account codes used by the journal when posting bills.
const (
	CodeAR             = "1201"
	CodeRevenueLoading = "5001"
	CodeRevenueUnload  = "5002"
	CodeRevenueStorage = "5003"
	CodeRevenueNight   = "5004"
	CodePeriodRevenue  = "5000"
)

var defaultAccounts = []Account{
	{Code: CodeAR, Name: "Accounts Receivable — Port Charges", Type: TypeAsset},
	{Code: CodePeriodRevenue, Name: "Port Operations Revenue", Type: TypeRevenue},
	{Code: CodeRevenueLoading, Name: "Loading Revenue", Type: TypeRevenue},
	{Code: CodeRevenueUnload, Name: "Unloading Revenue", Type: TypeRevenue},
	{Code: CodeRevenueStorage, Name: "Storage Revenue", Type: TypeRevenue},
	{Code: CodeRevenueNight, Name: "Night Overtime Revenue", Type: TypeRevenue},
}

// ErrValidation is returned for invalid chart input.
var ErrValidation = chartError{code: "VALIDATION_ERROR", message: "invalid account"}

// RateTypeToRevenue maps a domain rate type string to a revenue account code.
// Unknown rate types fall back to the generic period revenue account.
func RateTypeToRevenue(rateType string) string {
	switch rateType {
	case "loading":
		return CodeRevenueLoading
	case "unloading":
		return CodeRevenueUnload
	case "storage":
		return CodeRevenueStorage
	case "night_overtime":
		return CodeRevenueNight
	default:
		return CodePeriodRevenue
	}
}
