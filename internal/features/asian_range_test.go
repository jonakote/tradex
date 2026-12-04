package features

import (
	"testing"
	"time"

	"tradex/internal/domain"
)

func asianRangeFixture(signalHour int) []domain.Candle {
	loc, _ := time.LoadLocation("America/New_York")
	start := time.Date(2026, time.October, 1, 0, 0, 0, 0, loc)
	bars := make([]domain.Candle, 0, 30*24)
	for day := 0; day < 30; day++ {
		date := start.AddDate(0, 0, day)
		for hour := 0; hour < 24; hour++ {
			openTime := time.Date(date.Year(), date.Month(), date.Day(), hour, 0, 0, 0, loc).UTC()
			open, high, low, close := domain.Price(1_000_000), domain.Price(1_001_000), domain.Price(999_000), domain.Price(1_000_000)
			if hour == 10 {
				high, low = 1_010_000, 990_000 // $20 ADR14
			}
			if hour >= 19 || hour < 2 {
				high, low = 1_003_000, 997_000 // $6 Asian range = 30% ADR14
			}
			if day == 29 && hour == signalHour {
				high, low, close = 1_004_000, 999_000, 1_003_001
			}
			bars = append(bars, domain.Candle{
				Source: "test", Symbol: "XAUUSD", Timeframe: time.Hour,
				OpenTime: openTime, CloseTime: openTime.Add(time.Hour),
				Open: open, High: high, Low: low, Close: close, TickCount: 1,
			})
		}
	}
	return bars
}

func TestDetectAsianRangeBreakoutUsesNormalRangeAndFirstClose(t *testing.T) {
	bars := asianRangeFixture(2)
	window := bars[:29*24+3]
	setup, ok := DetectAsianRangeBreakout(window, DefaultAsianRangeBreakoutConfig())
	if !ok {
		t.Fatal("expected a normal-range bullish breakout")
	}
	if setup.Kind != AsianRangeBullish || setup.Entry != 1_003_001 || setup.Stop != 1_000_000 || setup.Target != 1_009_000 {
		t.Fatalf("unexpected setup geometry: %+v", setup)
	}
	if setup.RiskTicks != 3_001 || setup.RangeWidthTicks != 6_000 || setup.RangeADRBps != 3_000 {
		t.Fatalf("unexpected diagnostics: %+v", setup)
	}
}

func TestDetectAsianRangeBreakoutSetsNewYorkNoonExit(t *testing.T) {
	bars := asianRangeFixture(2)
	window := bars[:29*24+3]
	setup, ok := DetectAsianRangeBreakout(window, DefaultAsianRangeBreakoutConfig())
	if !ok {
		t.Fatal("expected breakout")
	}
	loc, _ := time.LoadLocation("America/New_York")
	want := time.Date(2026, time.October, 30, 12, 0, 0, 0, loc)
	if !setup.TimeExitAt.Equal(want) {
		t.Fatalf("TimeExitAt = %s, want %s", setup.TimeExitAt, want)
	}
}

func TestDetectAsianRangeBreakoutAllowsOnlyFirstBreakPerDay(t *testing.T) {
	bars := asianRangeFixture(2)
	// Add a second close beyond the range; an already-triggered day must not re-arm.
	second := bars[29*24+3]
	second.High, second.Low, second.Close = 1_004_000, 999_000, 1_003_002
	bars[29*24+3] = second
	window := bars[:29*24+4]
	if _, ok := DetectAsianRangeBreakout(window, DefaultAsianRangeBreakoutConfig()); ok {
		t.Fatal("a second breakout on the same NY day was re-armed")
	}
}

func TestDetectAsianRangeBreakoutRejectsWickOnlyAndOutOfBandRange(t *testing.T) {
	bars := asianRangeFixture(2)
	window := bars[:29*24+3]
	wickOnly := append([]domain.Candle(nil), window...)
	wickOnly[len(wickOnly)-1].High = 1_004_000
	wickOnly[len(wickOnly)-1].Close = 1_002_000
	if _, ok := DetectAsianRangeBreakout(wickOnly, DefaultAsianRangeBreakoutConfig()); ok {
		t.Fatal("wick beyond the range counted as a close breakout")
	}

	tooLarge := append([]domain.Candle(nil), window...)
	for i := range tooLarge {
		local := tooLarge[i].OpenTime.In(mustNYLocation())
		if local.Year() == 2026 && local.Month() == time.October && local.Day() == 29 && local.Hour() >= 19 ||
			local.Year() == 2026 && local.Month() == time.October && local.Day() == 30 && local.Hour() < 2 {
			tooLarge[i].High = 1_006_000
			tooLarge[i].Low = 994_000
		}
	}
	if _, ok := DetectAsianRangeBreakout(tooLarge, DefaultAsianRangeBreakoutConfig()); ok {
		t.Fatal("range wider than the ADR filter was accepted")
	}
}

func TestDetectAsianRangeBreakoutRejectsIncompleteHistory(t *testing.T) {
	bars := asianRangeFixture(2)
	if _, ok := DetectAsianRangeBreakout(bars[:300], DefaultAsianRangeBreakoutConfig()); ok {
		t.Fatal("accepted history shorter than required")
	}
}

func mustNYLocation() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		panic(err)
	}
	return loc
}
