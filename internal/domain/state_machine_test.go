package domain

import (
	"testing"
)

// TestStateMachine_LegalTransitions verifies that legal transitions succeed.
func TestStateMachine_LegalTransitions(t *testing.T) {
	sm := NewBillStateMachine()

	tests := []struct {
		from, to BillStatus
	}{
		{BillDraft, BillPendingReview},
		{BillDraft, BillReversed},
		{BillPendingReview, BillConfirmed},
		{BillPendingReview, BillDisputed},
		{BillPendingReview, BillDraft},
		{BillDisputed, BillAdjudicated},
		{BillDisputed, BillConfirmed},
		{BillDisputed, BillReversed},
		{BillAdjudicated, BillConfirmed},
		{BillAdjudicated, BillReversed},
		{BillConfirmed, BillReversed},
	}

	for _, tt := range tests {
		action, err := sm.Transition(tt.from, tt.to)
		if err != nil {
			t.Errorf("expected legal transition %s→%s to succeed: %v", tt.from, tt.to, err)
		}
		if action == "" {
			t.Errorf("expected non-empty action for %s→%s", tt.from, tt.to)
		}
	}
}

// TestStateMachine_IllegalTransitionReject verifies that illegal transitions are rejected.
func TestStateMachine_IllegalTransitionReject(t *testing.T) {
	sm := NewBillStateMachine()

	tests := []struct {
		from, to BillStatus
	}{
		{BillDraft, BillConfirmed},         // must go through pending_review
		{BillDraft, BillDisputed},          // must go through pending_review
		{BillConfirmed, BillDraft},         // confirmed is terminal (except reverse)
		{BillConfirmed, BillPendingReview}, // can't go back to review
		{BillConfirmed, BillDisputed},      // can't dispute a confirmed bill
		{BillReversed, BillConfirmed},      // reversed is terminal
		{BillReversed, BillDraft},          // reversed is terminal
		{BillPendingReview, BillReversed},  // can't reverse directly from review
		{BillAdjudicated, BillDisputed},    // can't re-dispute after adjudication
		{BillAdjudicated, BillDraft},       // can't go back to draft
	}

	for _, tt := range tests {
		_, err := sm.Transition(tt.from, tt.to)
		if err == nil {
			t.Errorf("expected illegal transition %s→%s to be rejected", tt.from, tt.to)
		}
	}
}

// TestStateMachine_CanTransition verifies the CanTransition method.
func TestStateMachine_CanTransition(t *testing.T) {
	sm := NewBillStateMachine()

	if !sm.CanTransition(BillDraft, BillPendingReview) {
		t.Error("draft→pending_review should be allowed")
	}
	if sm.CanTransition(BillDraft, BillConfirmed) {
		t.Error("draft→confirmed should be rejected")
	}
	if !sm.CanTransition(BillConfirmed, BillReversed) {
		t.Error("confirmed→reversed should be allowed")
	}
	if sm.CanTransition(BillReversed, BillConfirmed) {
		t.Error("reversed→confirmed should be rejected")
	}
}

// TestStateMachine_LegalTransitionsList verifies LegalTransitions returns correct set.
func TestStateMachine_LegalTransitionsList(t *testing.T) {
	sm := NewBillStateMachine()

	transitions := sm.LegalTransitions(BillPendingReview)
	expected := map[BillStatus]bool{
		BillConfirmed: true,
		BillDisputed:  true,
		BillDraft:     true,
	}

	if len(transitions) != len(expected) {
		t.Fatalf("expected %d legal transitions from pending_review, got %d",
			len(expected), len(transitions))
	}

	for _, to := range transitions {
		if !expected[to] {
			t.Errorf("unexpected transition target: %s", to)
		}
	}
}

// TestStateMachine_ReversedIsTerminal verifies that reversed has no legal transitions.
func TestStateMachine_ReversedIsTerminal(t *testing.T) {
	sm := NewBillStateMachine()

	transitions := sm.LegalTransitions(BillReversed)
	if len(transitions) != 0 {
		t.Fatalf("reversed should be terminal, but has %d transitions", len(transitions))
	}
}

// TestStateMachine_AllTransitionsCovered verifies the transition table is complete.
func TestStateMachine_AllTransitionsCovered(t *testing.T) {
	all := AllTransitions()
	if len(all) == 0 {
		t.Fatal("expected non-empty transition list")
	}

	// Verify each transition is valid
	sm := NewBillStateMachine()
	for _, tr := range all {
		if !sm.CanTransition(tr.From, tr.To) {
			t.Errorf("transition %s→%s in AllTransitions but not in table", tr.From, tr.To)
		}
		if tr.Action == "" {
			t.Errorf("transition %s→%s has empty action", tr.From, tr.To)
		}
	}
}

// TestStateMachine_UnknownSourceRejects verifies unknown source states are rejected.
func TestStateMachine_UnknownSourceRejects(t *testing.T) {
	sm := NewBillStateMachine()

	// Use an invalid status
	_, err := sm.Transition(BillStatus("unknown"), BillConfirmed)
	if err == nil {
		t.Fatal("expected error for unknown source status")
	}
}

// TestStateMachine_DisputeFlow verifies the full dispute lifecycle.
func TestStateMachine_DisputeFlow(t *testing.T) {
	sm := NewBillStateMachine()

	// Draft → PendingReview → Disputed → Adjudicated → Confirmed
	_, err := sm.Transition(BillDraft, BillPendingReview)
	if err != nil {
		t.Fatalf("draft→pending_review: %v", err)
	}

	_, err = sm.Transition(BillPendingReview, BillDisputed)
	if err != nil {
		t.Fatalf("pending_review→disputed: %v", err)
	}

	_, err = sm.Transition(BillDisputed, BillAdjudicated)
	if err != nil {
		t.Fatalf("disputed→adjudicated: %v", err)
	}

	_, err = sm.Transition(BillAdjudicated, BillConfirmed)
	if err != nil {
		t.Fatalf("adjudicated→confirmed: %v", err)
	}
}

// TestStateMachine_ReverseFlow verifies the reversal lifecycle.
func TestStateMachine_ReverseFlow(t *testing.T) {
	sm := NewBillStateMachine()

	// Draft → PendingReview → Confirmed → Reversed
	_, err := sm.Transition(BillDraft, BillPendingReview)
	if err != nil {
		t.Fatalf("draft→pending_review: %v", err)
	}

	_, err = sm.Transition(BillPendingReview, BillConfirmed)
	if err != nil {
		t.Fatalf("pending_review→confirmed: %v", err)
	}

	_, err = sm.Transition(BillConfirmed, BillReversed)
	if err != nil {
		t.Fatalf("confirmed→reversed: %v", err)
	}

	// Reversed is terminal
	_, err = sm.Transition(BillReversed, BillConfirmed)
	if err == nil {
		t.Fatal("reversed→confirmed should be rejected")
	}
}
