package features

import (
	"errors"
	"time"

	"tradex/internal/domain"
)

// TrendlineBreakBounceSpecVersion is stamped on emitted setups.
const TrendlineBreakBounceSpecVersion = "trendline-break-bounce-0.1.0"

// TrendlineMode selects which of the two predeclared trendline rules a
// detector tests. Each is a SEPARATE, independently measured hypothesis --
// never blended -- per ClickUp 1an339rmnfh.
type TrendlineMode string

const (
	// TrendlineModeBreak enters on a confirmed close THROUGH the line:
	// a close below a support line (sell) or above a resistance line
	// (buy). The trendline itself has already shown >=MinTouches holding
	// before this bar, so a break is a structure-invalidation signal.
	TrendlineModeBreak TrendlineMode = "BREAK"
	// TrendlineModeBounce enters on a third-or-later touch that HOLDS:
	// the bar's wick reaches the line (within tolerance) but the close
	// rejects away from it in the trend's own direction -- buy on a
	// held support, sell on a held resistance.
	TrendlineModeBounce TrendlineMode = "BOUNCE"
)

// TrendlineBreakBounceConfig wraps the trendline geometry (trendline.go)
// with the entry/stop/target construction this project's other detectors
// use (TriangleBreakout, Continuation): entry at the confirming close,
// stop at the worse of a recent-extreme lookback and the invalidated/
// touched line, target at a structural 1:2 reward:risk (per the task's
// "stops and targets as in the suite, with 1:2 RR where it applies").
type TrendlineBreakBounceConfig struct {
	// SwingLeft/SwingRight size the pivot window recomputed fresh over
	// the whole input window (features.NewSwingDetector(left, right)) --
	// reusing the existing swing detector, never reimplementing it.
	SwingLeft  int `json:"swing_left"`
	SwingRight int `json:"swing_right"`
	// Trendline controls the underlying line fit (trendline.go): N
	// touches (MinTouches), tolerance, and maximum age.
	Trendline TrendlineConfig `json:"trendline"`
	// Mode selects BREAK or BOUNCE; a detector instance tests exactly
	// one, never both at once (they are different hypotheses).
	Mode TrendlineMode `json:"mode"`
	// BreakoutBufferTicks is an additional close-through buffer in price
	// ticks (BREAK mode only), matching TriangleBreakout's convention.
	BreakoutBufferTicks int64 `json:"breakout_buffer_ticks"`
	// MinRewardRiskBps floors the reward:risk ratio; 20000 = 2.0 (the
	// task's 1:2 RR, matching TriangleBreakout's default floor).
	MinRewardRiskBps int64 `json:"min_reward_risk_bps"`
	// MinStopSpreadMultiple floors risk at this multiple of the measured
	// spread, matching Continuation/TriangleBreakout's cost floor.
	MinStopSpreadMultiple int64 `json:"min_stop_spread_multiple"`
}

// DefaultTrendlineBreakBounceConfig mirrors TriangleBreakout's own stated
// priors (MinRewardRiskBps 20000, MinStopSpreadMultiple 4, swing 3/2) --
// these are set before any measurement and were not adjusted after seeing
// results, per the project's standing anti-curve-fitting convention.
func DefaultTrendlineBreakBounceConfig(mode TrendlineMode) TrendlineBreakBounceConfig {
	return TrendlineBreakBounceConfig{
		SwingLeft:             3,
		SwingRight:            2,
		Trendline:             DefaultTrendlineConfig(),
		Mode:                  mode,
		BreakoutBufferTicks:   0,
		MinRewardRiskBps:      20000,
		MinStopSpreadMultiple: 4,
	}
}

func (c TrendlineBreakBounceConfig) Validate() error {
	if c.SwingLeft <= 0 || c.SwingRight <= 0 {
		return errors.New("trendline swing left/right windows must be positive")
	}
	if err := c.Trendline.Validate(); err != nil {
		return err
	}
	if c.Mode != TrendlineModeBreak && c.Mode != TrendlineModeBounce {
		return errors.New("trendline mode must be BREAK or BOUNCE")
	}
	if c.BreakoutBufferTicks < 0 {
		return errors.New("trendline breakout buffer cannot be negative")
	}
	if c.MinRewardRiskBps <= 0 {
		return errors.New("trendline reward/risk floor must be positive")
	}
	if c.MinStopSpreadMultiple < 0 {
		return errors.New("trendline stop spread multiple cannot be negative")
	}
	return nil
}

// RequiredBars is how much trailing history the detector needs to recompute
// swings and a trendline fresh and still have trailing bars to test for a
// genuinely new break/bounce. A stated prior: enough pivot windows to
// plausibly confirm MaxAgeBars worth of touches, floored the same way
// TriangleBreakout is.
func (c TrendlineBreakBounceConfig) RequiredBars() int {
	pivot := c.SwingLeft + c.SwingRight + 1
	required := c.Trendline.MaxAgeBars + pivot*4
	if required < 80 {
		required = 80
	}
	return required
}

// TrendlineSetup is a detected setup. It is evidence, not an executable
// trade: fill and exit adjudication belong to the research/backtest harness.
type TrendlineSetup struct {
	Mode       TrendlineMode `json:"mode"`
	Kind       TrendlineKind `json:"kind"`
	Symbol     string        `json:"symbol"`
	Side       string        `json:"side"` // "buy" or "sell"
	Entry      domain.Price  `json:"entry"`
	Stop       domain.Price  `json:"stop"`
	Target     domain.Price  `json:"target"`
	DetectedAt time.Time     `json:"detected_at"`

	Touches       int    `json:"touches"`
	RiskTicks     int64  `json:"risk_ticks"`
	RewardTicks   int64  `json:"reward_ticks"`
	SpreadTicks   int64  `json:"spread_ticks"`
	RewardRiskBps int64  `json:"reward_risk_bps"`
	SpecVersion   string `json:"spec_version"`
}

// DetectTrendlineBreakBounce evaluates the trailing window of CLOSED
// candles for exactly one predeclared rule (config.Mode).
//
// window must be ordered oldest to newest and contain at least
// config.RequiredBars() bars. Swings and the trendline(s) are recomputed
// fresh from only this window via a brand-new SwingDetector -- no
// cross-call state, matching TriangleBreakout's design. Both a candidate
// support line (for a long-side signal) and a candidate resistance line
// (for a short-side signal) are checked; if both fire on the same bar the
// setup is ambiguous and rejected rather than guessed.
func DetectTrendlineBreakBounce(window []domain.Candle, spreadTicks int64,
	config TrendlineBreakBounceConfig) (TrendlineSetup, bool) {

	if err := config.Validate(); err != nil {
		return TrendlineSetup{}, false
	}
	if len(window) < config.RequiredBars() {
		return TrendlineSetup{}, false
	}
	if spreadTicks < 0 {
		return TrendlineSetup{}, false
	}

	swingDet, err := NewSwingDetector(config.SwingLeft, config.SwingRight)
	if err != nil {
		return TrendlineSetup{}, false
	}
	var swings []Swing
	for _, candle := range window {
		newSwings, err := swingDet.Push(candle)
		if err != nil {
			return TrendlineSetup{}, false
		}
		swings = append(swings, newSwings...)
	}

	size := len(window)
	lastIndex := size - 1
	last := window[lastIndex]

	support, hasSupport := DetectTrendline(swings, SwingLow, config.Trendline)
	if hasSupport && !support.ValidBetweenTouches(window) {
		hasSupport = false
	}
	resistance, hasResistance := DetectTrendline(swings, SwingHigh, config.Trendline)
	if hasResistance && !resistance.ValidBetweenTouches(window) {
		hasResistance = false
	}

	var (
		candidate TrendlineSetup
		found     bool
	)

	tryLine := func(line Trendline) (TrendlineSetup, bool) {
		switch config.Mode {
		case TrendlineModeBreak:
			return detectBreak(window, lastIndex, line, spreadTicks, config)
		case TrendlineModeBounce:
			return detectBounce(window, lastIndex, line, spreadTicks, config)
		default:
			return TrendlineSetup{}, false
		}
	}

	if hasSupport {
		if setup, ok := tryLine(support); ok {
			candidate, found = setup, true
		}
	}
	if hasResistance {
		if setup, ok := tryLine(resistance); ok {
			if found {
				// Both a support and a resistance line fired on the same
				// bar: ambiguous geometry, never guess which to trade.
				return TrendlineSetup{}, false
			}
			candidate, found = setup, true
		}
	}
	if !found {
		return TrendlineSetup{}, false
	}
	candidate.Symbol = last.Symbol
	candidate.DetectedAt = last.CloseTime
	candidate.SpecVersion = TrendlineBreakBounceSpecVersion
	candidate.SpreadTicks = spreadTicks
	return candidate, true
}

// alreadyTrueBefore recomputes, statelessly, whether the same condition
// (break or bounce, for the same line) was already true one bar earlier --
// the "genuinely new" check TriangleBreakout also applies, so a real
// break/bounce does not re-signal on every subsequent bar.
func alreadyTrueBefore(window []domain.Candle, lastIndex int, line Trendline,
	spreadTicks int64, config TrendlineBreakBounceConfig) bool {
	if lastIndex-1 <= line.EndIndex {
		return false
	}
	var ok bool
	switch config.Mode {
	case TrendlineModeBreak:
		_, ok = detectBreak(window, lastIndex-1, line, spreadTicks, config)
	case TrendlineModeBounce:
		_, ok = detectBounce(window, lastIndex-1, line, spreadTicks, config)
	}
	return ok
}

func detectBreak(window []domain.Candle, lastIndex int, line Trendline,
	spreadTicks int64, config TrendlineBreakBounceConfig) (TrendlineSetup, bool) {
	if lastIndex <= line.EndIndex {
		return TrendlineSetup{}, false
	}
	last := window[lastIndex]
	buffer := domain.Price(config.BreakoutBufferTicks)
	lineAtLast := line.BoundaryAt(lastIndex)

	var side string
	switch line.Kind {
	case TrendlineSupport:
		if last.Close >= lineAtLast-buffer {
			return TrendlineSetup{}, false
		}
		side = "sell"
	case TrendlineResistance:
		if last.Close <= lineAtLast+buffer {
			return TrendlineSetup{}, false
		}
		side = "buy"
	default:
		return TrendlineSetup{}, false
	}
	if alreadyTrueBefore(window, lastIndex, line, spreadTicks, config) {
		return TrendlineSetup{}, false
	}
	return buildStopTarget(window, lastIndex, line, side, TrendlineModeBreak, spreadTicks, config)
}

func detectBounce(window []domain.Candle, lastIndex int, line Trendline,
	spreadTicks int64, config TrendlineBreakBounceConfig) (TrendlineSetup, bool) {
	// A bounce only occurs strictly after the line's own touches were
	// confirmed -- otherwise the "touch" the bounce uses would be one of
	// the very touches that built the line, not a genuinely new one.
	if lastIndex <= line.EndIndex {
		return TrendlineSetup{}, false
	}
	last := window[lastIndex]
	tol := domain.Price(line.ToleranceTicks)
	lineAtLast := line.BoundaryAt(lastIndex)

	var side string
	switch line.Kind {
	case TrendlineSupport:
		touched := last.Low <= lineAtLast+tol
		rejected := last.Close > lineAtLast
		if !touched || !rejected {
			return TrendlineSetup{}, false
		}
		side = "buy"
	case TrendlineResistance:
		touched := last.High >= lineAtLast-tol
		rejected := last.Close < lineAtLast
		if !touched || !rejected {
			return TrendlineSetup{}, false
		}
		side = "sell"
	default:
		return TrendlineSetup{}, false
	}
	if alreadyTrueBefore(window, lastIndex, line, spreadTicks, config) {
		return TrendlineSetup{}, false
	}
	return buildStopTarget(window, lastIndex, line, side, TrendlineModeBounce, spreadTicks, config)
}

// buildStopTarget constructs entry/stop/target exactly as TriangleBreakout
// does: entry at the confirming close; stop at the worse of the recent
// extreme and the (now broken/touched) line; target at a structural
// MinRewardRiskBps multiple of risk, floored against the measured spread.
func buildStopTarget(window []domain.Candle, lastIndex int, line Trendline, side string,
	mode TrendlineMode, spreadTicks int64, config TrendlineBreakBounceConfig) (TrendlineSetup, bool) {
	size := lastIndex + 1
	last := window[lastIndex]
	entry := last.Close

	lookback := recentExtremeLookback
	if size < lookback {
		lookback = size
	}
	recent := window[size-lookback:]
	lineAtLast := line.BoundaryAt(lastIndex)

	setup := TrendlineSetup{
		Mode:    mode,
		Kind:    line.Kind,
		Side:    side,
		Touches: line.Touches,
		Entry:   entry,
	}

	switch side {
	case "buy":
		stop := lowestLow(recent)
		if mode == TrendlineModeBounce {
			// Bounce stop: below the touched line itself (the floor the
			// bounce is betting holds), not just a recent extreme.
			if below := lineAtLast - domain.Price(line.ToleranceTicks); below < stop {
				stop = below
			}
		}
		// BREAK mode's stop is the recent-extreme lookback alone: the
		// line just broken is the resistance side for this buy signal
		// (a resistance break), already behind price, not a usable stop.
		if stop >= entry {
			return TrendlineSetup{}, false
		}
		risk := int64(entry - stop)
		reward := mulBps(risk, config.MinRewardRiskBps)
		if risk <= 0 || reward <= 0 {
			return TrendlineSetup{}, false
		}
		setup.Stop = stop
		setup.Target = entry + domain.Price(reward)
		if !(setup.Stop < setup.Entry && setup.Entry < setup.Target) {
			return TrendlineSetup{}, false
		}
		setup.RiskTicks = risk
		setup.RewardTicks = reward
	case "sell":
		stop := highestHigh(recent)
		if mode == TrendlineModeBounce {
			if above := lineAtLast + domain.Price(line.ToleranceTicks); above > stop {
				stop = above
			}
		}
		if stop <= entry {
			return TrendlineSetup{}, false
		}
		risk := int64(stop - entry)
		reward := mulBps(risk, config.MinRewardRiskBps)
		if risk <= 0 || reward <= 0 {
			return TrendlineSetup{}, false
		}
		setup.Stop = stop
		setup.Target = entry - domain.Price(reward)
		if !(setup.Stop > setup.Entry && setup.Entry > setup.Target) {
			return TrendlineSetup{}, false
		}
		setup.RiskTicks = risk
		setup.RewardTicks = reward
	default:
		return TrendlineSetup{}, false
	}

	if setup.RiskTicks <= 0 || setup.RewardTicks <= 0 || setup.Stop <= 0 || setup.Target <= 0 {
		return TrendlineSetup{}, false
	}
	// Cost floor: the stop must be meaningfully wider than the spread,
	// matching Continuation/TriangleBreakout's cost control.
	if spreadTicks > 0 && setup.RiskTicks < spreadTicks*config.MinStopSpreadMultiple {
		return TrendlineSetup{}, false
	}
	setup.RewardRiskBps = setup.RewardTicks * 10000 / setup.RiskTicks
	if setup.RewardRiskBps < config.MinRewardRiskBps {
		return TrendlineSetup{}, false
	}
	return setup, true
}
