package features

import (
	"errors"
	"time"

	"tradex/internal/domain"
)

const SessionOpenMomentumSpecVersion = "session-open-momentum-0.2.0"

var sessionOpenMomentumNY, sessionOpenMomentumNYErr = time.LoadLocation("America/New_York")

type SessionOpenMomentumKind string

const (
	SessionOpenMomentumBullish SessionOpenMomentumKind = "SESSION_OPEN_MOMENTUM_BULLISH"
	SessionOpenMomentumBearish SessionOpenMomentumKind = "SESSION_OPEN_MOMENTUM_BEARISH"
)

// SessionOpenMomentumConfig freezes a clearly labeled mechanical adaptation;
// the vendor's exact thresholds and order/stop rules are not publicly specified.
type SessionOpenMomentumConfig struct {
	ATRPeriod             int   `json:"atr_period_bars"`
	OpeningRangeBars      int   `json:"opening_range_bars"`
	PremarketStartHourNY  int   `json:"premarket_start_hour_ny"`
	MinMoveATRBps         int64 `json:"min_move_atr_bps"`
	MaxMoveATRBps         int64 `json:"max_move_atr_bps"`
	MinRiskSpreadMultiple int64 `json:"min_risk_spread_multiple"`
	ExitHourNY            int   `json:"exit_hour_ny"`
}

func DefaultSessionOpenMomentumConfig() SessionOpenMomentumConfig {
	return SessionOpenMomentumConfig{
		ATRPeriod: 14, OpeningRangeBars: 3, PremarketStartHourNY: 4,
		MinMoveATRBps: 2500, MaxMoveATRBps: 20000,
		MinRiskSpreadMultiple: 4, ExitHourNY: 16,
	}
}

func (c SessionOpenMomentumConfig) Validate() error {
	if c.ATRPeriod < c.OpeningRangeBars || c.ATRPeriod > 200 || c.OpeningRangeBars < 1 || c.OpeningRangeBars > 12 {
		return errors.New("session-open-momentum ATR/opening bars invalid")
	}
	if c.PremarketStartHourNY < 0 || c.PremarketStartHourNY >= 9 ||
		c.MinMoveATRBps <= 0 || c.MaxMoveATRBps < c.MinMoveATRBps || c.MinRiskSpreadMultiple < 0 {
		return errors.New("session-open-momentum premarket, move or spread floor invalid")
	}
	if c.ExitHourNY < 10 || c.ExitHourNY > 16 {
		return errors.New("session-open-momentum NY exit hour must be 10..16")
	}
	return nil
}

func (c SessionOpenMomentumConfig) RequiredBars() int {
	premarketBars := (9*60 + 30 - c.PremarketStartHourNY*60) / 5
	return premarketBars + c.OpeningRangeBars
}

type SessionOpenMomentumSetup struct {
	Kind        SessionOpenMomentumKind `json:"kind"`
	Entry       domain.Price            `json:"entry"`
	Stop        domain.Price            `json:"stop"`
	Target      domain.Price            `json:"target"`
	RiskTicks   int64                   `json:"risk_ticks"`
	ATRTicks    int64                   `json:"atr_ticks"`
	MoveTicks   int64                   `json:"move_ticks"`
	DetectedAt  time.Time               `json:"detected_at"`
	TimeExitAt  time.Time               `json:"time_exit_at"`
	SpecVersion string                  `json:"spec_version"`
}

// DetectSessionOpenMomentum emits at most one setup on the 09:40–09:45 NY
// confirmation bar. The premarket extreme is the target: it is a previously
// quoted level, not an assumed stop multiple. It only reads closed bars; entry
// is modeled at that bar's close and exits use stop/target or the NY cash close.
func DetectSessionOpenMomentum(window []domain.Candle, c SessionOpenMomentumConfig, spreadTicks int64) (SessionOpenMomentumSetup, bool) {
	if c.Validate() != nil || sessionOpenMomentumNYErr != nil || len(window) < c.RequiredBars() || spreadTicks < 0 {
		return SessionOpenMomentumSetup{}, false
	}
	last := window[len(window)-1]
	if last.Symbol != "USATECHMID" || last.Timeframe != 5*time.Minute {
		return SessionOpenMomentumSetup{}, false
	}
	for i := 1; i < len(window); i++ {
		if window[i].Symbol != last.Symbol || window[i].Timeframe != last.Timeframe || !window[i].OpenTime.Equal(window[i-1].CloseTime) {
			return SessionOpenMomentumSetup{}, false
		}
	}
	local := last.OpenTime.In(sessionOpenMomentumNY)
	localClose := last.CloseTime.In(sessionOpenMomentumNY)
	if local.Hour() != 9 || local.Minute() != 40 || localClose.Hour() != 9 || localClose.Minute() != 45 {
		return SessionOpenMomentumSetup{}, false
	}
	premarketStart := c.PremarketStartHourNY * 60
	expectedPremarketBars := (570 - premarketStart) / 5
	premarketCount := 0
	var premarketHigh, premarketLow domain.Price
	for _, bar := range window {
		barLocal := bar.OpenTime.In(sessionOpenMomentumNY)
		minute := barLocal.Hour()*60 + barLocal.Minute()
		if barLocal.Year() != local.Year() || barLocal.YearDay() != local.YearDay() || minute < premarketStart || minute >= 570 {
			continue
		}
		if premarketCount == 0 || bar.High > premarketHigh {
			premarketHigh = bar.High
		}
		if premarketCount == 0 || bar.Low < premarketLow {
			premarketLow = bar.Low
		}
		premarketCount++
	}
	if premarketCount != expectedPremarketBars {
		return SessionOpenMomentumSetup{}, false
	}
	start := len(window) - c.OpeningRangeBars
	first := window[start]
	firstLocal := first.OpenTime.In(sessionOpenMomentumNY)
	if firstLocal.Hour() != 9 || firstLocal.Minute() != 30 {
		return SessionOpenMomentumSetup{}, false
	}
	var rangeHigh, rangeLow domain.Price
	for i := start; i < len(window); i++ {
		if i == start || window[i].High > rangeHigh {
			rangeHigh = window[i].High
		}
		if i == start || window[i].Low < rangeLow {
			rangeLow = window[i].Low
		}
	}
	if rangeHigh <= rangeLow {
		return SessionOpenMomentumSetup{}, false
	}

	var totalTR int64
	atrStart := len(window) - c.ATRPeriod
	for i := atrStart; i < len(window); i++ {
		tr := int64(window[i].High - window[i].Low)
		if i > 0 {
			prevClose := int64(window[i-1].Close)
			if d := abs64(int64(window[i].High) - prevClose); d > tr {
				tr = d
			}
			if d := abs64(int64(window[i].Low) - prevClose); d > tr {
				tr = d
			}
		}
		totalTR += tr
	}
	atr := totalTR / int64(c.ATRPeriod)
	if atr <= 0 {
		return SessionOpenMomentumSetup{}, false
	}
	move := int64(last.Close) - int64(first.Open)
	absMove := abs64(move)
	if absMove*10000 < atr*c.MinMoveATRBps || absMove*10000 > atr*c.MaxMoveATRBps {
		return SessionOpenMomentumSetup{}, false
	}

	entry := last.Close
	var kind SessionOpenMomentumKind
	var stop, target domain.Price
	if move > 0 {
		kind, stop, target = SessionOpenMomentumBullish, rangeLow, premarketHigh
		if stop >= entry || target <= entry {
			return SessionOpenMomentumSetup{}, false
		}
	} else if move < 0 {
		kind, stop, target = SessionOpenMomentumBearish, rangeHigh, premarketLow
		if stop <= entry || target >= entry {
			return SessionOpenMomentumSetup{}, false
		}
	} else {
		return SessionOpenMomentumSetup{}, false
	}
	risk := abs64(int64(entry) - int64(stop))
	if risk <= 0 || (spreadTicks > 0 && risk < c.MinRiskSpreadMultiple*spreadTicks) {
		return SessionOpenMomentumSetup{}, false
	}
	exitAt := time.Date(local.Year(), local.Month(), local.Day(), c.ExitHourNY, 0, 0, 0, sessionOpenMomentumNY)
	if !last.CloseTime.Before(exitAt) {
		return SessionOpenMomentumSetup{}, false
	}
	return SessionOpenMomentumSetup{Kind: kind, Entry: entry, Stop: stop, Target: target, RiskTicks: risk,
		ATRTicks: atr, MoveTicks: move, DetectedAt: last.CloseTime, TimeExitAt: exitAt, SpecVersion: SessionOpenMomentumSpecVersion}, true
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// FilterCompleteSessionOpenMomentumDays removes every candle belonging to a
// New York date whose cash session is missing any of the 78 5-minute bars from
// 09:30 through 15:55. Pre/post-market bars on those dates are removed too so
// incomplete sessions cannot contaminate the detector's ATR warm-up.
func FilterCompleteSessionOpenMomentumDays(candles []domain.Candle) ([]domain.Candle, int, error) {
	if sessionOpenMomentumNYErr != nil {
		return nil, 0, sessionOpenMomentumNYErr
	}
	counts := make(map[string]map[int]bool)
	rthCount := make(map[string]int)
	for _, bar := range candles {
		local := bar.OpenTime.In(sessionOpenMomentumNY)
		minute := local.Hour()*60 + local.Minute()
		if minute < 570 || minute >= 960 {
			continue
		}
		key := local.Format("2006-01-02")
		rthCount[key]++
		if counts[key] == nil {
			counts[key] = make(map[int]bool)
		}
		counts[key][minute] = true
	}
	incomplete := make(map[string]bool)
	for day, minutes := range counts {
		if len(minutes) != 78 || rthCount[day] != 78 {
			incomplete[day] = true
			continue
		}
		for minute := 570; minute < 960; minute += 5 {
			if !minutes[minute] {
				incomplete[day] = true
				break
			}
		}
	}
	out := make([]domain.Candle, 0, len(candles))
	for _, bar := range candles {
		if !incomplete[bar.OpenTime.In(sessionOpenMomentumNY).Format("2006-01-02")] {
			out = append(out, bar)
		}
	}
	return out, len(incomplete), nil
}
