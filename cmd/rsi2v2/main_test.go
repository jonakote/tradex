package main

import (
	"testing"
	"time"
)

func TestTradeInWindowUsesHalfOpenUTCDateBounds(t *testing.T) {
	start := time.Date(2022, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		at   time.Time
		want bool
	}{
		{"before start", start.Add(-time.Nanosecond), false},
		{"at start", start, true},
		{"before end", end.Add(-time.Nanosecond), true},
		{"at end", end, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tradeInWindow(tc.at, start, end); got != tc.want {
				t.Errorf("tradeInWindow() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSelectSequentialKeepsOnlyTradesAfterPriorExit(t *testing.T) {
	candidates := []trade{
		{entryIdx: 10, exitIdx: 15},
		{entryIdx: 12, exitIdx: 14},
		{entryIdx: 16, exitIdx: 18},
		{entryIdx: 19, exitIdx: 20},
	}
	got := selectSequential(candidates)
	if len(got) != 3 {
		t.Fatalf("got %d trades, want 3", len(got))
	}
	wantEntries := []int{10, 16, 19}
	for i, want := range wantEntries {
		if got[i].entryIdx != want {
			t.Errorf("trade %d entryIdx = %d, want %d", i, got[i].entryIdx, want)
		}
	}
}
