package features

import (
	"testing"
	"time"

	"tradex/internal/domain"
	"tradex/internal/instrument"
)

func TestTradewinkVWAPSessionUsesLondonDSTAndUTCForBTC(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	winter := time.Date(2026, time.January, 15, 7, 0, 0, 0, london).UTC()
	summer := time.Date(2026, time.July, 15, 7, 0, 0, 0, london).UTC()
	for _, tc := range []struct {
		symbol             string
		at                 time.Time
		wantStart, wantEnd time.Time
	}{
		{"EURUSD", winter, time.Date(2026, 1, 15, 7, 0, 0, 0, time.UTC), time.Date(2026, 1, 15, 16, 0, 0, 0, time.UTC)},
		{"GBPUSD", summer, time.Date(2026, 7, 15, 6, 0, 0, 0, time.UTC), time.Date(2026, 7, 15, 15, 0, 0, 0, time.UTC)},
		{"BTCUSD", time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 16, 0, 0, 0, 0, time.UTC)},
	} {
		start, end, ok := TradewinkVWAPSession(tc.symbol, tc.at)
		if !ok || !start.Equal(tc.wantStart) || !end.Equal(tc.wantEnd) {
			t.Fatalf("%s: got %v..%v ok=%v", tc.symbol, start, end, ok)
		}
	}
}

func TestDetectTradewinkVWAPBounceCanSignalBeforeSessionEnd(t *testing.T) {
	spec, ok := instrument.Lookup("EURUSD")
	if !ok {
		t.Fatal("EURUSD spec missing")
	}
	start := time.Date(2026, time.January, 15, 7, 0, 0, 0, time.UTC)
	bars := make([]domain.Candle, 0, 13)
	appendBar := func(i int, o, h, l, c domain.Price, volume uint64) {
		open := start.Add(time.Duration(i) * 15 * time.Minute)
		bars = append(bars, domain.Candle{Source: "fixture", Symbol: "EURUSD", Timeframe: 15 * time.Minute,
			OpenTime: open, CloseTime: open.Add(15 * time.Minute), Open: o, High: h, Low: l, Close: c, TickCount: volume})
	}
	for i := 0; i < 8; i++ {
		high := domain.Price(100000)
		if i == 7 {
			high = 100500
		}
		appendBar(i, 100000, high, 100000, 100000, 10)
	}
	appendBar(8, 100030, 100040, 100020, 100035, 10)
	appendBar(9, 100050, 100070, 100040, 100060, 10)
	appendBar(10, 100080, 100100, 100070, 100090, 10)
	appendBar(11, 100050, 100070, 100035, 100060, 1)  // low-volume VWAP test
	appendBar(12, 100060, 100100, 100050, 100090, 20) // confirmation with volume pickup

	pattern, found := DetectTradewinkVWAPBounce(spec, bars, 1)
	if !found {
		t.Fatal("expected a valid confirmed VWAP bounce before the London session ends")
	}
	if pattern.Kind != VWAPBounceBullish || pattern.Entry != bars[12].Close || pattern.Target <= pattern.Entry || pattern.TimeExitAt.IsZero() {
		t.Fatalf("unexpected pattern: %+v", pattern)
	}
}

func TestFilterCompleteTradewinkVWAPSessionsDropsPartialSession(t *testing.T) {
	start := time.Date(2026, time.January, 15, 7, 0, 0, 0, time.UTC)
	var bars []domain.Candle
	for day := 0; day < 2; day++ {
		dayStart := start.Add(time.Duration(day) * 24 * time.Hour)
		for i := 0; i < 36; i++ {
			if day == 1 && i == 17 {
				continue
			}
			open := dayStart.Add(time.Duration(i) * 15 * time.Minute)
			bars = append(bars, domain.Candle{Source: "fixture", Symbol: "EURUSD", Timeframe: 15 * time.Minute,
				OpenTime: open, CloseTime: open.Add(15 * time.Minute), Open: 100000, High: 100010, Low: 99990, Close: 100000, TickCount: 10})
		}
	}
	filtered, dropped, err := FilterCompleteTradewinkVWAPSessions("EURUSD", bars)
	if err != nil {
		t.Fatal(err)
	}
	if dropped != 1 || len(filtered) != 36 {
		t.Fatalf("got %d bars and %d dropped sessions, want 36 bars and 1 dropped session", len(filtered), dropped)
	}
}
