package settlement

import (
	"fmt"
	"sync"
	"time"
)

// CycleStatus is the lifecycle state of a settlement cycle.
type CycleStatus string

const (
	StatusOpen        CycleStatus = "open"
	StatusReconciling CycleStatus = "reconciling"
	StatusReconciled  CycleStatus = "reconciled"
	StatusClosed      CycleStatus = "closed"
)

// cycleTable is the explicit transition table. Any transition not listed
// here is rejected as illegal — this is a second, independent state machine
// in the codebase (the bill state machine lives in internal/domain).
var cycleTable = map[CycleStatus]map[CycleStatus]string{
	StatusOpen: {
		StatusReconciling: "start_reconcile",
		StatusClosed:      "abandon",
	},
	StatusReconciling: {
		StatusReconciled: "reconcile_ok",
		StatusOpen:       "reconcile_failed",
	},
	StatusReconciled: {
		StatusClosed: "close",
	},
}

// CanTransition reports whether a transition is legal.
func CanTransition(from, to CycleStatus) bool {
	targets, ok := cycleTable[from]
	if !ok {
		return false
	}
	_, ok = targets[to]
	return ok
}

// transitionAction returns the action name for a legal transition or an error.
func transitionAction(from, to CycleStatus) (string, error) {
	targets, ok := cycleTable[from]
	if !ok {
		return "", fmt.Errorf("%w: unknown source status %s", ErrIllegalCycleTransition, from)
	}
	action, ok := targets[to]
	if !ok {
		return "", fmt.Errorf("%w: %s→%s not allowed", ErrIllegalCycleTransition, from, to)
	}
	return action, nil
}

// ErrIllegalCycleTransition is returned for an illegal settlement-cycle
// transition. Wrapped with %w so callers can branch via errors.Is.
var ErrIllegalCycleTransition = cycleErr("ILLEGAL_CYCLE_TRANSITION")

// ErrCycleNotFound is returned when a cycle lookup fails.
var ErrCycleNotFound = cycleErr("CYCLE_NOT_FOUND")

// ErrReconciliationMismatch is returned when the confirmed-bill total does
// not equal the posted journal total for a period — a real financial
// discrepancy that blocks closing the cycle.
var ErrReconciliationMismatch = cycleErr("RECONCILIATION_MISMATCH")

type cycleErr string

func (c cycleErr) Error() string { return string(c) }
func (c cycleErr) Is(target error) bool {
	o, ok := target.(cycleErr)
	return ok && o == c
}

// Cycle is a settlement period's reconciliation record.
type Cycle struct {
	ID            string      `json:"id"`
	CycleNumber   string      `json:"cycle_number"`
	Period        string      `json:"period"`
	Status        CycleStatus `json:"status"`
	BillsCount    int         `json:"bills_count"`
	BillsTotal    string      `json:"bills_total"`
	JournalTotal  string      `json:"journal_total"`
	Currency      string      `json:"currency"`
	Discrepancy   string      `json:"discrepancy,omitempty"`
	ReconciledBy  string      `json:"reconciled_by,omitempty"`
	SchemaVersion int         `json:"schema_version"`
	CreatedAt     time.Time   `json:"created_at"`
	ReconciledAt  *time.Time  `json:"reconciled_at,omitempty"`
	ClosedAt      *time.Time  `json:"closed_at,omitempty"`
}

// IsTerminal reports whether the cycle can no longer transition.
func (c *Cycle) IsTerminal() bool { return c.Status == StatusClosed }

// transition moves the cycle to a new status, enforcing the table.
func (c *Cycle) transition(to CycleStatus) error {
	if _, err := transitionAction(c.Status, to); err != nil {
		return err
	}
	c.Status = to
	return nil
}

// cycleMachineLock guards the static transition table (read-only, but kept
// for symmetry with the bill state machine).
var cycleMachineLock sync.RWMutex

// LegalCycleTransitions returns the legal next statuses from a given status.
func LegalCycleTransitions(from CycleStatus) []CycleStatus {
	cycleMachineLock.RLock()
	defer cycleMachineLock.RUnlock()
	targets, ok := cycleTable[from]
	if !ok {
		return nil
	}
	out := make([]CycleStatus, 0, len(targets))
	for to := range targets {
		out = append(out, to)
	}
	return out
}

// AllCycleTransitions returns every legal transition (for documentation/tests).
func AllCycleTransitions() []struct{ From, To CycleStatus } {
	var out []struct{ From, To CycleStatus }
	for from, targets := range cycleTable {
		for to := range targets {
			out = append(out, struct{ From, To CycleStatus }{from, to})
		}
	}
	return out
}
