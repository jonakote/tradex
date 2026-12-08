package features

import (
	"errors"
	"time"

	"tradex/internal/domain"
)

const SessionBreakoutSpecVersion = "session-breakout-0.1.0"

// SessionBreakoutConfig is a fixed-UTC-hour session-range breakout,
// deliberately simpler than AsianRangeBreakout (asian_range.go): no ADR
// filter, no NY-local-time conversion, and a full-opposite-side stop
// instead of a midpoint stop. This is the exact rule backtested
// 2026-12-08 on EURUSD/GBPUSD/XAUUSD 1h data with real bid/ask spread,
// both halves positive at a 2023-11-10 split -- see
// docs/STRATEGY_SUITE.md. Mirrors a commonly-published "London
// breakout"/ORB rule set, not this project's own invention.
type SessionBreakoutConfig struct {
	RangeStartHour int `json:"range_start_hour_utc"`
	RangeEndHour   int `json:"range_end_hour_utc"`
	EntryEndHour   int `json:"entry_end_hour_utc"`
	ExitHour       int `json:"exit_hour_utc"`
}

func DefaultSessionBreakoutConfig() SessionBreakoutConfig {
	return SessionBreakoutConfig{RangeStartHour: 0, RangeEndHour: 8, EntryEndHour: 12, ExitHour: 16}
}

func (c SessionBreakoutConfig) Validate() error {
	if c.RangeStartHour < 0 || c.RangeStartHour > 23 || c.RangeEndHour <= c.RangeStartHour || c.RangeEndHour > 23 {
		return errors.New("session-breakout range hours must be an increasing 0..23 UTC window on the same day")
	}
	if c.EntryEndHour <= c.RangeEndHour || c.EntryEndHour > 24 {
		return errors.New("session-breakout entry-end hour must be after the range end")
	}
	if c.ExitHour <= c.EntryEndHour || c.ExitHour > 24 {
		return errors.New("session-breakout exit hour must be after the entry window")
	}
	return nil
}

func (c SessionBreakoutConfig) RequiredBars() int {
	return 24 + c.RangeEndHour // today's range plus one full prior day of margin
}

type SessionBreakoutKind string

const (
	SessionBreakoutBullish SessionBreakoutKind = "SESSION_BREAKOUT_BULLISH"
	SessionBreakoutBearish SessionBreakoutKind = "SESSION_BREAKOUT_BEARISH"
)

type SessionBreakoutSetup struct {
	Kind       SessionBreakoutKind
	Entry      domain.Price
	Stop       domain.Price
	Target     domain.Price
	RangeHigh  domain.Price
	RangeLow   domain.Price
	RiskTicks  int64
	DetectedAt time.Time
	TimeExitAt time.Time
}

// DetectSessionBreakout uses only closed 1h bars, same UTC day's range as
// the breakout bar. Entry is the first bar (within [RangeEndHour,
// EntryEndHour)) whose high/low breaks the range; a bar that breaks BOTH
// sides is ambiguous and skipped (hourly bars can't say which side broke
// first -- matches the published London-breakout convention). Stop is the
// OPPOSITE side of the range (not the midpoint); target is exactly one
// range-width beyond entry. One attempt per UTC day.
func DetectSessionBreakout(window []domain.Candle, config SessionBreakoutConfig) (SessionBreakoutSetup, bool) {
	if config.Validate() != nil || len(window) < config.RequiredBars() {
		return SessionBreakoutSetup{}, false
	}
	last := window[len(window)-1]
	if last.Timeframe != time.Hour {
		return SessionBreakoutSetup{}, false
	}
	for i := 1; i < len(window); i++ {
		if !window[i].OpenTime.After(window[i-1].OpenTime) || window[i].Symbol != last.Symbol || window[i].Timeframe != time.Hour {
			return SessionBreakoutSetup{}, false
		}
	}

	h := last.CloseTime.Hour()
	if h < config.RangeEndHour || h >= config.EntryEndHour {
		return SessionBreakoutSetup{}, false
	}
	today := time.Date(last.CloseTime.Year(), last.CloseTime.Month(), last.CloseTime.Day(), 0, 0, 0, 0, time.UTC)

	var rangeHigh, rangeLow domain.Price
	rangeBars := 0
	for _, bar := range window {
		if bar.OpenTime.After(last.OpenTime) {
			continue
		}
		barDay := time.Date(bar.OpenTime.Year(), bar.OpenTime.Month(), bar.OpenTime.Day(), 0, 0, 0, 0, time.UTC)
		if !barDay.Equal(today) {
			continue
		}
		bh := bar.OpenTime.Hour()
		if bh < config.RangeStartHour || bh >= config.RangeEndHour {
			continue
		}
		if rangeBars == 0 || bar.High > rangeHigh {
			rangeHigh = bar.High
		}
		if rangeBars == 0 || bar.Low < rangeLow {
			rangeLow = bar.Low
		}
		rangeBars++
	}
	minRangeBars := config.RangeEndHour - config.RangeStartHour
	if rangeBars < minRangeBars || rangeHigh <= rangeLow {
		return SessionBreakoutSetup{}, false
	}

	// One attempt per UTC day: if an earlier bar in today's entry window
	// already broke the range, this later bar doesn't get a fresh signal.
	for _, bar := range window[:len(window)-1] {
		barDay := time.Date(bar.OpenTime.Year(), bar.OpenTime.Month(), bar.OpenTime.Day(), 0, 0, 0, 0, time.UTC)
		if !barDay.Equal(today) {
			continue
		}
		bh := bar.CloseTime.Hour()
		if bh < config.RangeEndHour || bh >= config.EntryEndHour {
			continue
		}
		if bar.High > rangeHigh || bar.Low < rangeLow {
			return SessionBreakoutSetup{}, false
		}
	}

	brokeUp := last.High > rangeHigh
	brokeDown := last.Low < rangeLow
	if brokeUp == brokeDown { // neither, or both (ambiguous) -- no signal
		return SessionBreakoutSetup{}, false
	}
	width := int64(rangeHigh - rangeLow)
	var kind SessionBreakoutKind
	var entry, stop, target domain.Price
	if brokeUp {
		kind = SessionBreakoutBullish
		entry, stop, target = rangeHigh, rangeLow, domain.Price(int64(rangeHigh)+width)
	} else {
		kind = SessionBreakoutBearish
		entry, stop, target = rangeLow, rangeHigh, domain.Price(int64(rangeLow)-width)
	}
	risk := int64(entry) - int64(stop)
	if risk < 0 {
		risk = -risk
	}
	if risk == 0 {
		return SessionBreakoutSetup{}, false
	}
	exitAt := time.Date(last.CloseTime.Year(), last.CloseTime.Month(), last.CloseTime.Day(), config.ExitHour, 0, 0, 0, time.UTC)
	if !last.CloseTime.Before(exitAt) {
		return SessionBreakoutSetup{}, false
	}
	return SessionBreakoutSetup{
		Kind: kind, Entry: entry, Stop: stop, Target: target,
		RangeHigh: rangeHigh, RangeLow: rangeLow, RiskTicks: risk,
		DetectedAt: last.CloseTime, TimeExitAt: exitAt,
	}, true
}
