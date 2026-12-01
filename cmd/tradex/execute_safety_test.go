package main

import "testing"

func TestAccountEquityIncludesFloatingPnL(t *testing.T) {
	if got := accountEquity(1000, -125); got != 875 {
		t.Fatalf("accountEquity(1000, -125) = %v, want 875", got)
	}
}

func TestEntrySafetyBlockReason(t *testing.T) {
	tests := []struct {
		name                 string
		positionsErr         error
		hardCapErr           error
		hasOpenPositions     bool
		reconcileEquityKnown bool
		wantBlocked          bool
	}{
		{name: "all checks healthy", reconcileEquityKnown: true},
		{name: "positions unavailable", positionsErr: errTestSafety, reconcileEquityKnown: true, wantBlocked: true},
		{name: "hard loss check unavailable", hardCapErr: errTestSafety, reconcileEquityKnown: true, wantBlocked: true},
		{name: "open-position margin unknown", hasOpenPositions: true, wantBlocked: true},
		{name: "no open positions needs no reconciliation equity", wantBlocked: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := entrySafetyBlockReason(tt.positionsErr, tt.hardCapErr, tt.hasOpenPositions, tt.reconcileEquityKnown)
			if (got != "") != tt.wantBlocked {
				t.Fatalf("entrySafetyBlockReason() = %q, want blocked=%v", got, tt.wantBlocked)
			}
		})
	}
}

var errTestSafety = &testSafetyError{}

type testSafetyError struct{}

func (*testSafetyError) Error() string { return "simulated broker failure" }
