package account

import (
	"errors"
	"sync"
	"testing"
)

func TestChart_DefaultAccountsRegistered(t *testing.T) {
	c := NewChart()
	for _, code := range []string{CodeAR, CodeRevenueLoading, CodeRevenueUnload, CodeRevenueStorage, CodeRevenueNight} {
		if !c.Has(code) {
			t.Fatalf("default chart missing %s", code)
		}
	}
	if got := len(c.Codes()); got < 6 {
		t.Fatalf("expected >=6 accounts, got %d", got)
	}
}

func TestChart_RegisterDuplicateRejected(t *testing.T) {
	c := NewChart()
	err := c.Register(Account{Code: CodeAR, Name: "dup", Type: TypeAsset})
	if !errors.Is(err, ErrDuplicateAccount) {
		t.Fatalf("expected ErrDuplicateAccount, got %v", err)
	}
}

func TestChart_RegisterEmptyCodeRejected(t *testing.T) {
	c := NewChart()
	if err := c.Register(Account{Name: "no code", Type: TypeAsset}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation, got %v", err)
	}
}

func TestChart_RegisterNewSucceeds(t *testing.T) {
	c := NewChart()
	a := Account{Code: "9999", Name: "Sundry", Type: TypeLiability}
	if err := c.Register(a); err != nil {
		t.Fatalf("register: %v", err)
	}
	got, err := c.Get("9999")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != "Sundry" {
		t.Fatalf("got name %s", got.Name)
	}
}

func TestChart_UnknownAccountRejected(t *testing.T) {
	c := NewChart()
	if _, err := c.Get("nope"); !errors.Is(err, ErrUnknownAccount) {
		t.Fatalf("expected ErrUnknownAccount, got %v", err)
	}
}

func TestChart_NormalBalance(t *testing.T) {
	if (Account{Type: TypeAsset}).NormalBalance() != SideDebit {
		t.Fatal("asset should be debit-normal")
	}
	if (Account{Type: TypeRevenue}).NormalBalance() != SideCredit {
		t.Fatal("revenue should be credit-normal")
	}
}

func TestChart_ValidateLine_BothSidesRejected(t *testing.T) {
	c := NewChart()
	err := c.ValidateLine(CodeAR, "10.00", "5.00")
	if !errors.Is(err, ErrUnbalancedLine) {
		t.Fatalf("expected ErrUnbalancedLine, got %v", err)
	}
}

func TestChart_ValidateLine_BothZeroRejected(t *testing.T) {
	c := NewChart()
	if err := c.ValidateLine(CodeAR, "0", "0"); !errors.Is(err, ErrUnbalancedLine) {
		t.Fatalf("expected ErrUnbalancedLine, got %v", err)
	}
}

func TestChart_ValidateLine_UnknownCodeRejected(t *testing.T) {
	c := NewChart()
	if err := c.ValidateLine("0000", "10.00", "0"); !errors.Is(err, ErrUnknownAccount) {
		t.Fatalf("expected ErrUnknownAccount, got %v", err)
	}
}

func TestChart_ValidateLine_Valid(t *testing.T) {
	c := NewChart()
	if err := c.ValidateLine(CodeAR, "10.00", "0"); err != nil {
		t.Fatalf("valid line rejected: %v", err)
	}
	if err := c.ValidateLine(CodeRevenueLoading, "0", "10.00"); err != nil {
		t.Fatalf("valid credit line rejected: %v", err)
	}
}

func TestChart_RateTypeToRevenue(t *testing.T) {
	cases := map[string]string{
		"loading":        CodeRevenueLoading,
		"unloading":      CodeRevenueUnload,
		"storage":        CodeRevenueStorage,
		"night_overtime": CodeRevenueNight,
		"unknown":        CodePeriodRevenue,
	}
	for in, want := range cases {
		if got := RateTypeToRevenue(in); got != want {
			t.Fatalf("RateTypeToRevenue(%q)=%s want %s", in, got, want)
		}
	}
}

func TestChart_ConcurrentRegister(t *testing.T) {
	c := NewChart()
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			code := "6" + itoa(i)
			_ = c.Register(Account{Code: code, Name: "x", Type: TypeRevenue})
		}(i)
	}
	wg.Wait()
	// Each unique code should register exactly once.
	for i := 0; i < 50; i++ {
		code := "6" + itoa(i)
		if !c.Has(code) {
			t.Fatalf("missing registered code %s", code)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	buf := make([]byte, 0, 4)
	for n > 0 {
		buf = append([]byte{byte('0' + n%10)}, buf...)
		n /= 10
	}
	return string(buf)
}
