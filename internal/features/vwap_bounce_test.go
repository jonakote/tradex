package features

import (
	"testing"
	"time"

	"tradex/internal/domain"
)

func vwapBounceFixture(mirror bool) []domain.Candle {
	base := time.Date(2026, time.June, 1, 20, 45, 0, 0, time.UTC)
	bars := []domain.Candle{{
		Source: "fixture", Symbol: "EURUSD", Timeframe: 15 * time.Minute,
		OpenTime: base, CloseTime: base.Add(15 * time.Minute),
		Open: 1001, High: 1006, Low: 995, Close: 1002, TickCount: 10,
	}}
	start := time.Date(2026, time.June, 2, 7, 0, 0, 0, time.UTC)
	for i := 0; i < 55; i++ {
		o, h, l, c := domain.Price(1001), domain.Price(1006), domain.Price(995), domain.Price(1002)
		if i == 54 {
			o, h, l, c = 1002, 1007, 1000, 1004
		}
		if mirror {
			o, h, l, c = 2000-o, 2000-l, 2000-h, 2000-c
		}
		open := start.Add(time.Duration(i) * 15 * time.Minute)
		bars = append(bars, domain.Candle{
			Source: "fixture", Symbol: "EURUSD", Timeframe: 15 * time.Minute,
			OpenTime: open, CloseTime: open.Add(15 * time.Minute),
			Open: o, High: h, Low: l, Close: c, TickCount: 10,
		})
	}
	return bars
}

func TestDetectVWAPBounceConfirmsLongAndMirroredShort(t *testing.T) {
	config := DefaultVWAPBounceConfig()
	for _, tc := range []struct {
		name   string
		mirror bool
		kind   VWAPBounceKind
		side   string
	}{
		{name: "long", kind: VWAPBounceBullish, side: "buy"},
		{name: "short mirror", mirror: true, kind: VWAPBounceBearish, side: "sell"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bars := vwapBounceFixture(tc.mirror)
			pattern, ok := DetectVWAPBounce(bars, config, 1)
			if !ok {
				t.Fatal("expected confirmed VWAP bounce")
			}
			if pattern.Kind != tc.kind || pattern.Entry != bars[len(bars)-1].Close || pattern.DetectedAt != bars[len(bars)-1].CloseTime {
				t.Fatalf("unexpected setup: %+v", pattern)
			}
			if pattern.SpecVersion != VWAPBounceSpecVersion || pattern.TimeExitAt.IsZero() {
				t.Fatalf("missing version or session exit: %+v", pattern)
			}
		})
	}
}

func TestDetectVWAPBounceRejectsOutsideSessionAndRiskBelowSpreadFloor(t *testing.T) {
	config := DefaultVWAPBounceConfig()
	bars := vwapBounceFixture(false)
	outside := bars[len(bars)-1]
	outside.OpenTime = time.Date(2026, time.June, 2, 20, 45, 0, 0, time.UTC)
	outside.CloseTime = outside.OpenTime.Add(15 * time.Minute)
	bars[len(bars)-1] = outside
	if _, ok := DetectVWAPBounce(bars, config, 1); ok {
		t.Fatal("accepted a bounce closing at session end")
	}

	bars = vwapBounceFixture(false)
	if _, ok := DetectVWAPBounce(bars, config, 2); ok {
		t.Fatal("accepted risk smaller than three times the spread")
	}
}
