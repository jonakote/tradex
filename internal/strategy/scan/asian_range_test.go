package scan

import (
	"testing"
	"time"

	"tradex/internal/domain"
	"tradex/internal/features"
	"tradex/internal/instrument"
)

func adapterAsianBars(close domain.Price) []domain.Candle {
	loc, _ := time.LoadLocation("America/New_York")
	start := time.Date(2026, time.October, 1, 0, 0, 0, 0, loc)
	bars := make([]domain.Candle, 0, 30*24)
	for day := 0; day < 30; day++ {
		date := start.AddDate(0, 0, day)
		for hour := 0; hour < 24; hour++ {
			openTime := time.Date(date.Year(), date.Month(), date.Day(), hour, 0, 0, 0, loc).UTC()
			high, low := domain.Price(1_001_000), domain.Price(999_000)
			if hour == 10 {
				high, low = 1_010_000, 990_000
			}
			if hour >= 19 || hour < 2 {
				high, low = 1_003_000, 997_000
			}
			barClose := domain.Price(1_000_000)
			if day == 29 && hour == 2 {
				barClose = close
				if close < 997_000 {
					high, low = 1_001_000, 996_000
				} else {
					high, low = 1_004_000, 999_000
				}
			}
			bars = append(bars, domain.Candle{
				Source: "test", Symbol: "XAUUSD", Timeframe: time.Hour,
				OpenTime: openTime, CloseTime: openTime.Add(time.Hour),
				Open: 1_000_000, High: high, Low: low, Close: barClose, TickCount: 1,
			})
		}
	}
	return bars[:29*24+3]
}

func TestAsianRangeBreakoutAdapterMapsBothDirectionsAndStaysUnvalidated(t *testing.T) {
	spec, ok := instrument.Lookup("XAUUSD")
	if !ok {
		t.Fatal("missing verified XAUUSD instrument")
	}
	detector := AsianRangeBreakout{Config: features.DefaultAsianRangeBreakoutConfig()}
	if detector.Name() != "AsianRangeBreakout" || detector.Spec() != features.AsianRangeBreakoutSpecVersion || detector.Validated() {
		t.Fatalf("unexpected detector metadata: name=%s spec=%s validated=%t", detector.Name(), detector.Spec(), detector.Validated())
	}
	if detector.RequiredBars() != 512 {
		t.Fatalf("RequiredBars = %d, want 512", detector.RequiredBars())
	}
	for _, tc := range []struct {
		name  string
		close domain.Price
		side  string
	}{
		{"bullish", 1_003_001, "buy"},
		{"bearish", 996_999, "sell"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup, found := detector.Detect(spec, adapterAsianBars(tc.close), 0)
			if !found {
				t.Fatal("expected a setup")
			}
			if setup.Side != tc.side || setup.EntryType != "MARKET" || setup.Entry != tc.close || setup.TimeExitAt.IsZero() {
				t.Fatalf("incorrect mapped setup: %+v", setup)
			}
			if err := ValidateSetup(setup, setup.DetectedAt); err != nil {
				t.Fatalf("mapped setup invalid: %v", err)
			}
		})
	}
}

func TestAsianRangeBreakoutAdapterRejectsOtherInstruments(t *testing.T) {
	eur, _ := instrument.Lookup("EURUSD")
	detector := AsianRangeBreakout{Config: features.DefaultAsianRangeBreakoutConfig()}
	if _, ok := detector.Detect(eur, adapterAsianBars(1_003_001), 0); ok {
		t.Fatal("XAUUSD-only detector accepted EURUSD")
	}
}
