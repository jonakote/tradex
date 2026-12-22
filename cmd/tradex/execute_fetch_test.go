package main

import "testing"

// MondayGap-only configs have maxRequired == 0; before this guard they
// requested an empty history window and could never trade.
func TestFetchLookbackBarsHasFloor(t *testing.T) {
	cases := map[int]int{0: minFetchBars, 1: minFetchBars, minFetchBars: minFetchBars, 50: 50, 200: 200}
	for in, want := range cases {
		if got := fetchLookbackBars(in); got != want {
			t.Errorf("fetchLookbackBars(%d) = %d, want %d", in, got, want)
		}
	}
}
