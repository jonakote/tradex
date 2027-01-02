package features

import (
	"testing"
	"time"

	"tradex/internal/domain"
)

func trendlineSwing(kind SwingKind, index int, price domain.Price) Swing {
	pivot := time.Date(2026, 8, 20, 8+index, 0, 0, 0, time.UTC)
	return Swing{
		Kind: kind, Symbol: "EURUSD", Timeframe: time.Hour, Price: price,
		PivotTime: pivot, ConfirmedAt: pivot.Add(time.Hour), PivotIndex: index,
	}
}

func TestDetectTrendlineSupportRisingLows(t *testing.T) {
	swings := []Swing{
		trendlineSwing(SwingLow, 0, 800),
		trendlineSwing(SwingLow, 10, 900),
		trendlineSwing(SwingLow, 20, 1000),
	}
	config := DefaultTrendlineConfig()
	line, ok := DetectTrendline(swings, SwingLow, config)
	if !ok {
		t.Fatal("expected a support trendline through rising lows")
	}
	if line.Kind != TrendlineSupport {
		t.Errorf("Kind = %s, want SUPPORT", line.Kind)
	}
	if line.Touches != 3 {
		t.Errorf("Touches = %d, want 3", line.Touches)
	}
	if got := line.BoundaryAt(20); got != 1000 {
		t.Errorf("BoundaryAt(20) = %d, want 1000", got)
	}
	if got := line.BoundaryAt(30); got != 1100 {
		t.Errorf("BoundaryAt(30) = %d, want 1100 (extrapolated)", got)
	}
}

func TestDetectTrendlineResistanceFallingHighs(t *testing.T) {
	swings := []Swing{
		trendlineSwing(SwingHigh, 0, 1200),
		trendlineSwing(SwingHigh, 10, 1100),
		trendlineSwing(SwingHigh, 20, 1000),
	}
	line, ok := DetectTrendline(swings, SwingHigh, DefaultTrendlineConfig())
	if !ok {
		t.Fatal("expected a resistance trendline through falling highs")
	}
	if line.Kind != TrendlineResistance {
		t.Errorf("Kind = %s, want RESISTANCE", line.Kind)
	}
}

func TestDetectTrendlineRejectsWrongSlope(t *testing.T) {
	// A support line requires RISING lows; falling/flat lows are not an
	// uptrend support and must be rejected, not reinterpreted.
	swings := []Swing{
		trendlineSwing(SwingLow, 0, 1000),
		trendlineSwing(SwingLow, 10, 900),
		trendlineSwing(SwingLow, 20, 800),
	}
	if _, ok := DetectTrendline(swings, SwingLow, DefaultTrendlineConfig()); ok {
		t.Error("falling lows must not produce a support trendline")
	}
}

func TestDetectTrendlineRejectsOutsideTolerance(t *testing.T) {
	swings := []Swing{
		trendlineSwing(SwingLow, 0, 800),
		trendlineSwing(SwingLow, 10, 950), // far off the 800->1000 line (expected 900)
		trendlineSwing(SwingLow, 20, 1000),
	}
	config := DefaultTrendlineConfig()
	config.ToleranceTicks = 15
	if _, ok := DetectTrendline(swings, SwingLow, config); ok {
		t.Error("a touch outside tolerance must reject the line")
	}
}

func TestDetectTrendlineRequiresMinTouches(t *testing.T) {
	swings := []Swing{
		trendlineSwing(SwingLow, 0, 800),
		trendlineSwing(SwingLow, 10, 900),
	}
	if _, ok := DetectTrendline(swings, SwingLow, DefaultTrendlineConfig()); ok {
		t.Error("two touches must not satisfy a >=3-touch requirement")
	}
}

func TestDetectTrendlineRejectsUnconfirmedSwing(t *testing.T) {
	swings := []Swing{
		trendlineSwing(SwingLow, 0, 800),
		trendlineSwing(SwingLow, 10, 900),
		trendlineSwing(SwingLow, 20, 1000),
	}
	swings[2].ConfirmedAt = time.Time{}
	if _, ok := DetectTrendline(swings, SwingLow, DefaultTrendlineConfig()); ok {
		t.Error("an unconfirmed swing must not contribute to a trendline")
	}
}

func TestDetectTrendlineRejectsMaxAge(t *testing.T) {
	swings := []Swing{
		trendlineSwing(SwingLow, 0, 800),
		trendlineSwing(SwingLow, 10, 900),
		trendlineSwing(SwingLow, 220, 1000),
	}
	config := DefaultTrendlineConfig()
	config.MaxAgeBars = 200
	if _, ok := DetectTrendline(swings, SwingLow, config); ok {
		t.Error("a touch span exceeding MaxAgeBars must reject the line")
	}
}

func TestTrendlineValidBetweenTouches(t *testing.T) {
	line := Trendline{Kind: TrendlineSupport, StartIndex: 0, EndIndex: 10,
		StartPrice: 800, EndPrice: 1000, ToleranceTicks: 15}
	window := make([]domain.Candle, 11)
	for i := range window {
		expected := line.at(i)
		window[i] = tbBar("EURUSD", i, int64(expected), int64(expected)+5, int64(expected)-5, int64(expected))
	}
	if !line.ValidBetweenTouches(window) {
		t.Error("closes tracking the line exactly must be valid")
	}
	// A deep close below the support between touches invalidates it.
	window[5].Close = domain.Price(int64(line.at(5)) - 100)
	if line.ValidBetweenTouches(window) {
		t.Error("a close far beyond the line between touches must invalidate it")
	}
}

func TestTrendlineConfigValidate(t *testing.T) {
	if err := DefaultTrendlineConfig().Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
	cases := map[string]func(*TrendlineConfig){
		"too few touches":    func(c *TrendlineConfig) { c.MinTouches = 2 },
		"negative tolerance": func(c *TrendlineConfig) { c.ToleranceTicks = -1 },
		"zero max age":       func(c *TrendlineConfig) { c.MaxAgeBars = 0 },
	}
	for name, mutate := range cases {
		config := DefaultTrendlineConfig()
		mutate(&config)
		if err := config.Validate(); err == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}
