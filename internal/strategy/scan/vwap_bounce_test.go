package scan

import (
	"testing"
	"time"

	"tradex/internal/domain"
	"tradex/internal/features"
	"tradex/internal/instrument"
)

func vwapScanFixture() []domain.Candle {
	base := time.Date(2026, time.June, 1, 20, 45, 0, 0, time.UTC)
	bars := []domain.Candle{{Source: "test", Symbol: "EURUSD", Timeframe: 15 * time.Minute,
		OpenTime: base, CloseTime: base.Add(15 * time.Minute), Open: 1001, High: 1006, Low: 995, Close: 1002, TickCount: 10}}
	start := time.Date(2026, time.June, 2, 7, 0, 0, 0, time.UTC)
	for i := 0; i < 55; i++ {
		o, h, l, c := domain.Price(1001), domain.Price(1006), domain.Price(995), domain.Price(1002)
		if i == 54 {
			o, h, l, c = 1002, 1007, 1000, 1004
		}
		open := start.Add(time.Duration(i) * 15 * time.Minute)
		bars = append(bars, domain.Candle{Source: "test", Symbol: "EURUSD", Timeframe: 15 * time.Minute,
			OpenTime: open, CloseTime: open.Add(15 * time.Minute), Open: o, High: h, Low: l, Close: c, TickCount: 10})
	}
	return bars
}

func TestVWAPBounceAdapterMapsSetupAndRemainsUnvalidated(t *testing.T) {
	spec, ok := instrument.Lookup("EURUSD")
	if !ok {
		t.Fatal("missing verified EURUSD spec")
	}
	detector := VWAPBounce{Config: features.DefaultVWAPBounceConfig()}
	if detector.Name() != "VWAPBounce" || detector.Spec() != features.VWAPBounceSpecVersion || detector.Validated() {
		t.Fatalf("unexpected detector metadata: %s %s validated=%t", detector.Name(), detector.Spec(), detector.Validated())
	}
	if detector.RequiredBars() != 56 {
		t.Fatalf("RequiredBars=%d, want 56", detector.RequiredBars())
	}
	setup, found := detector.Detect(spec, vwapScanFixture(), 1)
	if !found {
		t.Fatal("expected setup")
	}
	if setup.Side != "buy" || setup.EntryType != "MARKET" || setup.Entry != 1004 || setup.Stop != 1000 || setup.Target != 1006 {
		t.Fatalf("unexpected mapped setup: %+v", setup)
	}
	if err := ValidateSetup(setup, setup.DetectedAt); err != nil {
		t.Fatalf("invalid mapped setup: %v", err)
	}
}
