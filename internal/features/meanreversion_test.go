package features

import (
	"testing"
	"time"

	"tradex/internal/domain"
)

func candle(hi, lo, cl int64) domain.Candle {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return domain.Candle{
		OpenTime: t0, CloseTime: t0.Add(time.Minute), Timeframe: time.Minute,
		Open: domain.Price(lo), High: domain.Price(hi), Low: domain.Price(lo), Close: domain.Price(cl),
	}
}

func TestStochasticKBps(t *testing.T) {
	window := []domain.Candle{
		candle(110, 90, 100),
		candle(120, 95, 118), // highest high 120, lowest low 90 across the 2-bar window
	}
	got, ok := StochasticKBps(window, 2)
	if !ok {
		t.Fatal("expected ok")
	}
	// close=118, lo=90, hi=120 -> (118-90)/(120-90)*10000 = 9333
	if got != 9333 {
		t.Fatalf("got %d, want 9333", got)
	}
}

func TestStochasticKBpsShortWindow(t *testing.T) {
	window := []domain.Candle{candle(110, 90, 100)}
	if _, ok := StochasticKBps(window, 2); ok {
		t.Fatal("expected not ok with too few candles")
	}
}

func TestStochasticKBpsZeroRange(t *testing.T) {
	window := []domain.Candle{candle(100, 100, 100), candle(100, 100, 100)}
	if _, ok := StochasticKBps(window, 2); ok {
		t.Fatal("expected not ok with zero range")
	}
}
