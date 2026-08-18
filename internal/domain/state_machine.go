package domain

import (
	"fmt"
	"sync"
)

// Transition defines a legal state change.
type Transition struct {
	From   BillStatus
	To     BillStatus
	Action string
}

// transitionTable enumerates every legal bill status transition.
// Any transition not in this table is rejected as illegal.
var transitionTable = map[BillStatus]map[BillStatus]string{
	BillDraft: {
		BillPendingReview: "submit",
		BillReversed:      "cancel",
	},
	BillPendingReview: {
		BillConfirmed: "confirm",
		BillDisputed:  "dispute",
		BillDraft:     "withdraw",
	},
	BillDisputed: {
		BillAdjudicated: "adjudicate",
		BillConfirmed:   "resolve_dispute_for",
		BillReversed:    "resolve_dispute_against",
	},
	BillAdjudicated: {
		BillConfirmed: "accept_adjudication",
		BillReversed:  "reject_adjudication",
	},
	BillConfirmed: {
		BillReversed: "reverse",
	},
}

// BillStateMachine enforces the transition table.
type BillStateMachine struct {
	mu sync.RWMutex
}

func NewBillStateMachine() *BillStateMachine {
	return &BillStateMachine{}
}

// CanTransition reports whether a transition is legal.
func (sm *BillStateMachine) CanTransition(from, to BillStatus) bool {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	targets, ok := transitionTable[from]
	if !ok {
		return false
	}
	_, ok = targets[to]
	return ok
}

// Transition attempts to move from one status to another.
// Returns the action name and nil on success, or an error if illegal.
func (sm *BillStateMachine) Transition(from, to BillStatus) (string, error) {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	targets, ok := transitionTable[from]
	if !ok {
		return "", fmt.Errorf("%w: unknown source status %s", ErrIllegalTransition, from)
	}
	action, ok := targets[to]
	if !ok {
		return "", fmt.Errorf("%w: %s→%s not allowed", ErrIllegalTransition, from, to)
	}
	return action, nil
}

// LegalTransitions returns all legal next statuses from the given one.
func (sm *BillStateMachine) LegalTransitions(from BillStatus) []BillStatus {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	targets, ok := transitionTable[from]
	if !ok {
		return nil
	}
	result := make([]BillStatus, 0, len(targets))
	for to := range targets {
		result = append(result, to)
	}
	return result
}

// AllTransitions returns a flat list of all legal transitions.
func AllTransitions() []Transition {
	var out []Transition
	for from, targets := range transitionTable {
		for to, action := range targets {
			out = append(out, Transition{From: from, To: to, Action: action})
		}
	}
	return out
}
