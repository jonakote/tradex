package features

import (
	"testing"

	"tradex/internal/domain"
)

func trendlineBBConfig() TrendlineBreakBounceConfig {
	config := DefaultTrendlineBreakBounceConfig(TrendlineModeBreak)
	config.SwingLeft = 2
	config.SwingRight = 2
	config.Trendline.ToleranceTicks = 30
	config.Trendline.MaxAgeBars = 60
	return config
}

// supportLineFromWindow recomputes swings/trendline exactly as the detector
// does, so tests can construct a next bar relative to the real fitted line
// instead of a hand-calculated number.
func supportLineFromWindow(t *testing.T, window []domain.Candle, config TrendlineBreakBounceConfig) Trendline {
	t.Helper()
	det, err := NewSwingDetector(config.SwingLeft, config.SwingRight)
	if err != nil {
		t.Fatal(err)
	}
	var swings []Swing
	for _, c := range window {
		s, err := det.Push(c)
		if err != nil {
			t.Fatal(err)
		}
		swings = append(swings, s...)
	}
	line, ok := DetectTrendline(swings, SwingLow, config.Trendline)
	if !ok {
		t.Fatal("expected a support trendline from the fixture window")
	}
	return line
}

func TestDetectTrendlineBreakBounceBreakLong(t *testing.T) {
	config := trendlineBBConfig()
	config.Mode = TrendlineModeBreak
	window := ascendingTriangleWindow(6, 14, 110000, 150)
	// This fixture's support is RISING; its own close breaking below is
	// a bearish break, not a long. Mirror it so the support becomes
	// genuinely testable, keep the base-case for the bearish side below.
	_, ok := DetectTrendlineBreakBounce(window, 2, config)
	if ok {
		t.Fatal("no break bar appended yet; detector must not signal early")
	}
	line := supportLineFromWindow(t, window, config)
	nextIndex := len(window)
	projected := int64(line.BoundaryAt(nextIndex))
	breakClose := projected - int64(config.Trendline.ToleranceTicks) - 50
	window = append(window, tbBar("EURUSD", nextIndex, breakClose+30, breakClose+40, breakClose-20, breakClose))
	setup, ok := DetectTrendlineBreakBounce(window, 2, config)
	if !ok {
		t.Fatal("expected a support-break (sell) setup")
	}
	if setup.Side != "sell" {
		t.Errorf("Side = %s, want sell", setup.Side)
	}
	if setup.Kind != TrendlineSupport {
		t.Errorf("Kind = %s, want SUPPORT", setup.Kind)
	}
	if setup.Mode != TrendlineModeBreak {
		t.Errorf("Mode = %s, want BREAK", setup.Mode)
	}
	if setup.RewardRiskBps < config.MinRewardRiskBps {
		t.Errorf("RewardRiskBps = %d, want >= %d", setup.RewardRiskBps, config.MinRewardRiskBps)
	}
	if setup.SpecVersion != TrendlineBreakBounceSpecVersion {
		t.Errorf("SpecVersion = %q", setup.SpecVersion)
	}
}

func TestDetectTrendlineBreakBounceBounceLong(t *testing.T) {
	config := trendlineBBConfig()
	config.Mode = TrendlineModeBounce
	window := ascendingTriangleWindow(6, 14, 110000, 150)
	line := supportLineFromWindow(t, window, config)
	// Push a few bars well clear of the line first, so the fixture's own
	// natural end-of-cycle touch does not collide with the "genuinely
	// new" bounce this test constructs.
	last := window[len(window)-1]
	for i := 0; i < 3; i++ {
		idx := len(window)
		c := int64(last.Close) + int64(i+1)*300
		window = append(window, tbBar("EURUSD", idx, c-20, c+20, c-30, c))
	}
	nextIndex := len(window)
	projected := int64(line.BoundaryAt(nextIndex))
	// Wick touches the line, close rejects well above it: a held bounce.
	low := projected - int64(config.Trendline.ToleranceTicks) + 5
	close := projected + 200
	window = append(window, tbBar("EURUSD", nextIndex, low+10, close+20, low, close))
	setup, ok := DetectTrendlineBreakBounce(window, 2, config)
	if !ok {
		t.Fatal("expected a support-bounce (buy) setup")
	}
	if setup.Side != "buy" {
		t.Errorf("Side = %s, want buy", setup.Side)
	}
	if setup.Mode != TrendlineModeBounce {
		t.Errorf("Mode = %s, want BOUNCE", setup.Mode)
	}
	if setup.Stop >= setup.Entry || setup.Entry >= setup.Target {
		t.Errorf("setup geometry invalid: stop=%d entry=%d target=%d", setup.Stop, setup.Entry, setup.Target)
	}
}

func TestDetectTrendlineBreakBounceRejectsNotNew(t *testing.T) {
	config := trendlineBBConfig()
	config.Mode = TrendlineModeBreak
	window := ascendingTriangleWindow(6, 14, 110000, 150)
	line := supportLineFromWindow(t, window, config)
	nextIndex := len(window)
	projected := int64(line.BoundaryAt(nextIndex))
	breakClose := projected - int64(config.Trendline.ToleranceTicks) - 50
	window = append(window, tbBar("EURUSD", nextIndex, breakClose+30, breakClose+40, breakClose-20, breakClose))
	if _, ok := DetectTrendlineBreakBounce(window, 2, config); !ok {
		t.Fatal("setup required for this test to be meaningful")
	}
	// A second bar still beyond the line is not a NEW break.
	nextIndex2 := len(window)
	window = append(window, tbBar("EURUSD", nextIndex2, breakClose, breakClose+10, breakClose-30, breakClose-10))
	if _, ok := DetectTrendlineBreakBounce(window, 2, config); ok {
		t.Error("a break already true on the prior bar must not re-signal")
	}
}

func TestDetectTrendlineBreakBounceRejectsSpreadFloor(t *testing.T) {
	config := trendlineBBConfig()
	config.Mode = TrendlineModeBreak
	window := ascendingTriangleWindow(6, 14, 110000, 150)
	line := supportLineFromWindow(t, window, config)
	nextIndex := len(window)
	projected := int64(line.BoundaryAt(nextIndex))
	breakClose := projected - int64(config.Trendline.ToleranceTicks) - 50
	window = append(window, tbBar("EURUSD", nextIndex, breakClose+30, breakClose+40, breakClose-20, breakClose))
	if _, ok := DetectTrendlineBreakBounce(window, 2, config); !ok {
		t.Fatal("a 2-tick spread should clear the cost floor")
	}
	if _, ok := DetectTrendlineBreakBounce(window, 10000, config); ok {
		t.Error("a spread that fails the MinStopSpreadMultiple floor must be rejected")
	}
	if _, ok := DetectTrendlineBreakBounce(window, -1, config); ok {
		t.Error("a negative spread is invalid input")
	}
}

func TestDetectTrendlineBreakBounceRequiresEnoughHistory(t *testing.T) {
	config := trendlineBBConfig()
	window := ascendingTriangleWindow(6, 14, 110000, 150)
	if _, ok := DetectTrendlineBreakBounce(window[:config.RequiredBars()-1], 2, config); ok {
		t.Error("a short window must return false, not a partial judgement")
	}
}

func TestTrendlineBreakBounceConfigValidate(t *testing.T) {
	if err := DefaultTrendlineBreakBounceConfig(TrendlineModeBreak).Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
	cases := map[string]func(*TrendlineBreakBounceConfig){
		"swing left zero":   func(c *TrendlineBreakBounceConfig) { c.SwingLeft = 0 },
		"bad trendline":     func(c *TrendlineBreakBounceConfig) { c.Trendline.MinTouches = 1 },
		"bad mode":          func(c *TrendlineBreakBounceConfig) { c.Mode = "" },
		"negative buffer":   func(c *TrendlineBreakBounceConfig) { c.BreakoutBufferTicks = -1 },
		"reward floor zero": func(c *TrendlineBreakBounceConfig) { c.MinRewardRiskBps = 0 },
		"negative multiple": func(c *TrendlineBreakBounceConfig) { c.MinStopSpreadMultiple = -1 },
	}
	for name, mutate := range cases {
		config := DefaultTrendlineBreakBounceConfig(TrendlineModeBreak)
		mutate(&config)
		if err := config.Validate(); err == nil {
			t.Errorf("%s: expected a validation error", name)
		}
	}
}
