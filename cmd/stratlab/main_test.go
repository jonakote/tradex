package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"tradex/internal/domain"
	"tradex/internal/strategy/scan"
)

func TestSignalWindowAdmitUsesHalfOpenBounds(t *testing.T) {
	from := time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	admit := signalWindowAdmit(from, to)
	cases := []struct {
		at   time.Time
		want bool
	}{
		{from.Add(-time.Nanosecond), false},
		{from, true},
		{to.Add(-time.Nanosecond), true},
		{to, false},
	}
	for _, tc := range cases {
		got, err := admit(scan.Setup{DetectedAt: tc.at})
		if err != nil || got != tc.want {
			t.Errorf("admit(%s)=%t, err=%v; want %t", tc.at, got, err, tc.want)
		}
	}
}

func TestParseSignalTimeAcceptsUTCDateAndRFC3339(t *testing.T) {
	date, err := parseSignalTime("2025-01-01")
	if err != nil || !date.Equal(time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("date parse=%s err=%v", date, err)
	}
	timeValue, err := parseSignalTime("2025-01-01T03:00:00+03:00")
	if err != nil || !timeValue.Equal(date) {
		t.Fatalf("RFC3339 parse=%s err=%v", timeValue, err)
	}
}

func TestStratlabBuildsEBPAsUnvalidated(t *testing.T) {
	detector, err := buildDetector("ebp", 1, 2000, 0, 0, 0, 10, 5, 90)
	if err != nil {
		t.Fatal(err)
	}
	if detector.Name() != "EBP" || detector.Validated() {
		t.Fatalf("unexpected detector: name=%s validated=%t", detector.Name(), detector.Validated())
	}
}

func TestConfigureEBPRejectsInvalidParameters(t *testing.T) {
	detector, err := buildDetector("ebp", 1, 2000, 0, 0, 0, 10, 5, 90)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := configureEBP(detector, 10000, 2500); err == nil {
		t.Fatal("accepted a 100% entry retracement")
	}
}

func TestConfigureEBPChangesOnlyEBPDetector(t *testing.T) {
	detector, err := buildDetector("ebp", 1, 2000, 0, 0, 0, 10, 5, 90)
	if err != nil {
		t.Fatal(err)
	}
	configured, err := configureEBP(detector, 2500, 5000)
	if err != nil {
		t.Fatal(err)
	}
	ebp, ok := configured.(scan.EBP)
	if !ok || ebp.Config.EntryRetracementBps != 2500 || ebp.Config.StopBufferATRBps != 5000 {
		t.Fatalf("unexpected EBP configuration: %#v", configured)
	}
	other, err := buildDetector("ibs", 1, 2000, 0, 0, 0, 10, 5, 90)
	if err != nil {
		t.Fatal(err)
	}
	unchanged, err := configureEBP(other, 2500, 5000)
	if err != nil || unchanged.Name() != "IBS" {
		t.Fatalf("non-EBP detector was changed: detector=%v err=%v", unchanged, err)
	}
}

func TestStratlabBuildsVWAPBounceAsUnvalidated(t *testing.T) {
	detector, err := buildDetector("vwapbounce", 1, 2000, 0, 0, 0, 10, 5, 90)
	if err != nil {
		t.Fatal(err)
	}
	if detector.Name() != "VWAPBounce" || detector.Validated() {
		t.Fatalf("unexpected detector: name=%s validated=%t", detector.Name(), detector.Validated())
	}
}

func TestStratlabBuildsBreakoutWithFlagsAndUnvalidated(t *testing.T) {
	detector, err := buildDetector("breakout", 1, 2000, 0, 0, 0, 15, 7, 45)
	if err != nil {
		t.Fatal(err)
	}
	if detector.Name() != "Breakout" || detector.Validated() {
		t.Fatalf("unexpected detector: name=%s validated=%t", detector.Name(), detector.Validated())
	}
	bo, ok := detector.(scan.Breakout)
	if !ok || bo.EntryWindow != 15 || bo.ExitWindow != 7 || bo.MaxHoldBars != 45 {
		t.Fatalf("breakout flags not applied: %#v", detector)
	}
}

func TestFilterForStrategyDropsIncompleteSessionOpenMomentumSessions(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	var bars []domain.Candle
	for day := 2; day <= 3; day++ {
		start := time.Date(2024, time.January, day, 9, 30, 0, 0, loc)
		for i := 0; i < 78; i++ {
			if day == 3 && i == 5 {
				continue
			}
			open := start.Add(time.Duration(i) * 5 * time.Minute)
			bars = append(bars, domain.Candle{Symbol: "USATECH", Timeframe: 5 * time.Minute,
				OpenTime: open, CloseTime: open.Add(5 * time.Minute), Open: 10000, High: 10010,
				Low: 9990, Close: 10000, TickCount: 1})
		}
	}
	filtered, dropped, err := filterCandlesForStrategy("sessionopenmomentum", "USATECH", bars)
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 78 || dropped != 1 {
		t.Fatalf("got %d retained bars and %d dropped sessions, want 78 and 1", len(filtered), dropped)
	}
}

func TestStratlabBuildsSessionOpenMomentumAsUnvalidated(t *testing.T) {
	detector, err := buildDetector("sessionopenmomentum", 1, 2000, 0, 0, 0, 10, 5, 90)
	if err != nil {
		t.Fatal(err)
	}
	if detector.Name() != "SessionOpenMomentum" || detector.Validated() {
		t.Fatalf("unexpected detector: name=%s validated=%t", detector.Name(), detector.Validated())
	}
}

func TestReadCandlesPreservesExportedTickVolume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "candles.csv")
	data := "open_time_ms,open,high,low,close,volume\n" +
		"1790946000000,1.10000,1.10100,1.09900,1.10050,321\n"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	candles, err := readCandles(path, 100000, "EURUSD", 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(candles) != 1 || candles[0].TickCount != 321 {
		t.Fatalf("volume not preserved: %+v", candles)
	}
}

func TestFilterForStrategyDropsIncompleteTradewinkSessions(t *testing.T) {
	start := time.Date(2026, time.January, 15, 7, 0, 0, 0, time.UTC)
	var bars []domain.Candle
	for day := 0; day < 2; day++ {
		for i := 0; i < 36; i++ {
			if day == 1 && i == 10 {
				continue
			}
			open := start.Add(time.Duration(day)*24*time.Hour + time.Duration(i)*15*time.Minute)
			bars = append(bars, domain.Candle{Symbol: "EURUSD", Timeframe: 15 * time.Minute,
				OpenTime: open, CloseTime: open.Add(15 * time.Minute), Open: 100000, High: 100010, Low: 99990, Close: 100000, TickCount: 10})
		}
	}
	filtered, dropped, err := filterCandlesForStrategy("tradewinkvwapbounce", "EURUSD", bars)
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 36 || dropped != 1 {
		t.Fatalf("got %d retained bars and %d dropped sessions, want 36 and 1", len(filtered), dropped)
	}
	unchanged, dropped, err := filterCandlesForStrategy("vwapbounce", "EURUSD", bars)
	if err != nil || len(unchanged) != len(bars) || dropped != 0 {
		t.Fatalf("legacy strategy data changed: bars=%d dropped=%d err=%v", len(unchanged), dropped, err)
	}
}
