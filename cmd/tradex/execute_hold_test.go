package main

import (
	"testing"
	"time"

	"tradex/internal/domain"
)

// TestEvaluateHoldExit_LateEntryDoesNotExitOnEntryDayBarClose reproduces
// the real sequence recorded in data/demo_executions.jsonl 2026-12-20/21
// (ClickUp 1an339rm382): a daily IBS short on US100 entered at 23:15:36 UTC
// used the previous day's already-closed bar as its signal, then exited
// only 45 minutes later when THAT SAME trading day's own bar closed at UTC
// midnight -- a single IBS-confluence exit check mistaking "a bar closed"
// for "a full bar was held after entry".
func TestEvaluateHoldExit_LateEntryDoesNotExitOnEntryDayBarClose(t *testing.T) {
	day := func(y int, m time.Month, d int) time.Time {
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}

	// Signal bar: Dec 19 00:00 -> Dec 20 00:00, the one the entry's IBS
	// reading was computed from.
	signalBar := domain.Candle{
		OpenTime: day(2026, 12, 19), CloseTime: day(2026, 12, 20),
		Open: 2690000, High: 2700180, Low: 2579960, Close: 2581660,
	}
	trade := openTrade{
		Side: "sell", HoldExitRule: "confluence_strength_above",
		MaxHoldBars: 10,
		LastBarSeen: signalBar.CloseTime,
		OpenedAt:    day(2026, 12, 20).Add(23*time.Hour + 15*time.Minute + 36*time.Second),
	}

	// First management scan after entry, ~45 minutes later: the entry
	// day's OWN bar (Dec 20 00:00 -> Dec 21 00:00) has just closed. It
	// opened BEFORE the trade did, so it must not count as "held".
	entryDayBar := domain.Candle{
		OpenTime: day(2026, 12, 20), CloseTime: day(2026, 12, 21),
		Open: 2782410, High: 2791770, Low: 2780080, Close: 2789610, // IBS ~ 0.68 -> would exit under the old bug
	}
	window := []domain.Candle{signalBar, entryDayBar}

	got, exit := evaluateHoldExit(trade, window)
	if exit {
		t.Fatalf("exit = true on the entry day's own bar close; want false (no full bar held yet)")
	}
	if got.BarsHeld != 0 {
		t.Fatalf("BarsHeld = %d, want 0 (entryDayBar opened before OpenedAt, must not count)", got.BarsHeld)
	}
	if !got.LastBarSeen.Equal(entryDayBar.CloseTime) {
		t.Fatalf("LastBarSeen = %v, want %v (must still advance so we don't re-check forever)", got.LastBarSeen, entryDayBar.CloseTime)
	}

	// Second management scan, a genuinely new bar later: Dec 21 00:00 ->
	// Dec 22 00:00 opened AFTER entry, so it is the first bar that
	// legitimately counts, and the confluence rule may now fire.
	nextBar := domain.Candle{
		OpenTime: day(2026, 12, 21), CloseTime: day(2026, 12, 22),
		Open: 2789610, High: 2795000, Low: 2786000, Close: 2793000, // IBS high -> exits, correctly, after 1 real bar held
	}
	window = append(window, nextBar)
	got, exit = evaluateHoldExit(got, window)
	if got.BarsHeld != 1 {
		t.Fatalf("BarsHeld = %d, want 1 after the first bar that opened post-entry closes", got.BarsHeld)
	}
	if !exit {
		t.Fatalf("exit = false on a legitimate post-entry bar close with IBS over threshold; want true")
	}
}

// TestEvaluateHoldExit_NoNewBarIsANoOp guards the base case: nothing
// changes when the most recent bar is the same one already recorded.
func TestEvaluateHoldExit_NoNewBarIsANoOp(t *testing.T) {
	bar := domain.Candle{
		OpenTime:  time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		CloseTime: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC),
	}
	trade := openTrade{LastBarSeen: bar.CloseTime, OpenedAt: bar.OpenTime, MaxHoldBars: 10}
	got, exit := evaluateHoldExit(trade, []domain.Candle{bar})
	if exit || got.BarsHeld != 0 {
		t.Fatalf("got BarsHeld=%d exit=%v, want 0/false when no new bar has closed", got.BarsHeld, exit)
	}
}

// TestEvaluateHoldExit_MaxHoldBarsStillFires makes sure the fix didn't
// quietly disable the plain max-hold timeout once real bars accumulate.
func TestEvaluateHoldExit_MaxHoldBarsStillFires(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	trade := openTrade{MaxHoldBars: 2, LastBarSeen: day(10), OpenedAt: day(10)}
	window := []domain.Candle{{OpenTime: day(10), CloseTime: day(11)}}
	trade, exit := evaluateHoldExit(trade, window)
	if exit || trade.BarsHeld != 1 {
		t.Fatalf("after 1 bar: BarsHeld=%d exit=%v, want 1/false", trade.BarsHeld, exit)
	}
	window = append(window, domain.Candle{OpenTime: day(11), CloseTime: day(12)})
	trade, exit = evaluateHoldExit(trade, window)
	if !exit || trade.BarsHeld != 2 {
		t.Fatalf("after 2 bars: BarsHeld=%d exit=%v, want 2/true (MaxHoldBars reached)", trade.BarsHeld, exit)
	}
}

// TestOwnsSymbol reproduces ClickUp 1an339rmkna: a management loop must
// only touch symbols this process's own feed is configured for, so a
// 15m/1h scalp process never evaluates a daily strategy's hold-exit
// rule (or vice versa) against the wrong candle interval.
func TestOwnsSymbol(t *testing.T) {
	own := map[string]bool{"US100": true, "PLATINUM": true}
	if !ownsSymbol(own, "US100") {
		t.Fatalf("ownsSymbol(US100) = false, want true (in this process's own symbol set)")
	}
	if ownsSymbol(own, "EURUSD") {
		t.Fatalf("ownsSymbol(EURUSD) = true, want false (not this process's symbol)")
	}
}

// TestWeekendMarketClosed checks the FX/index weekend gate against the
// exact timetables observed in the real "currently closed" rejections
// (data/demo_executions.jsonl 2026-12-20, ClickUp 1an339rm382).
func TestWeekendMarketClosed(t *testing.T) {
	tests := []struct {
		name   string
		symbol string
		at     time.Time
		want   bool
	}{
		{"USDCAD Friday evening closed", "USDCAD", time.Date(2026, 12, 18, 22, 30, 0, 0, time.UTC), true},
		{"USDCAD Saturday closed", "USDCAD", time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC), true},
		{"USDCAD Sunday before reopen closed", "USDCAD", time.Date(2026, 12, 20, 21, 0, 0, 0, time.UTC), true},
		{"USDCAD Sunday after reopen open", "USDCAD", time.Date(2026, 12, 20, 22, 30, 0, 0, time.UTC), false},
		{"USDCAD weekday open", "USDCAD", time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC), false},
		{"US100 Sunday 22:30 still closed (reopens 23:00)", "US100", time.Date(2026, 12, 20, 22, 30, 0, 0, time.UTC), true},
		{"US100 Sunday after reopen open", "US100", time.Date(2026, 12, 20, 23, 30, 0, 0, time.UTC), false},
		{"NATGAS (energy, not covered here) never gated", "NATGAS", time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := weekendMarketClosed(tt.symbol, tt.at); got != tt.want {
				t.Fatalf("weekendMarketClosed(%q, %v) = %v, want %v", tt.symbol, tt.at, got, tt.want)
			}
		})
	}
}
