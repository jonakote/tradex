package features

import (
	"errors"
	"time"

	"tradex/internal/domain"
)

const VWAPBounceSpecVersion = "vwap-bounce-0.1.0"

type VWAPBounceKind string

const (
	VWAPBounceBullish VWAPBounceKind = "VWAP_BOUNCE_BULLISH"
	VWAPBounceBearish VWAPBounceKind = "VWAP_BOUNCE_BEARISH"
)

// VWAPBounceConfig defines a UTC intraday session and the prior swing window.
// The v0.1 rules are fixed to 15-minute candles.
type VWAPBounceConfig struct {
	SessionStartHourUTC   int   `json:"session_start_hour_utc"`
	SessionEndHourUTC     int   `json:"session_end_hour_utc"`
	SwingLookbackBars     int   `json:"swing_lookback_bars"`
	MinRiskSpreadMultiple int64 `json:"min_risk_spread_multiple"`
}

func DefaultVWAPBounceConfig() VWAPBounceConfig {
	return VWAPBounceConfig{SessionStartHourUTC: 7, SessionEndHourUTC: 21, SwingLookbackBars: 8, MinRiskSpreadMultiple: 3}
}

func (c VWAPBounceConfig) Validate() error {
	if c.SessionStartHourUTC < 0 || c.SessionStartHourUTC > 23 || c.SessionEndHourUTC < 1 || c.SessionEndHourUTC > 24 || c.SessionStartHourUTC >= c.SessionEndHourUTC {
		return errors.New("VWAP bounce UTC session hours must define an increasing window")
	}
	minutes := (c.SessionEndHourUTC - c.SessionStartHourUTC) * 60
	if minutes%15 != 0 || c.SwingLookbackBars < 2 || c.SwingLookbackBars >= minutes/15 {
		return errors.New("VWAP bounce swing lookback must fit the 15-minute session")
	}
	if c.MinRiskSpreadMultiple < 1 || c.MinRiskSpreadMultiple > 10 {
		return errors.New("VWAP bounce risk/spread multiple must be within 1..10")
	}
	return nil
}

func (c VWAPBounceConfig) RequiredBars() int {
	if c.Validate() != nil {
		return 0
	}
	return (c.SessionEndHourUTC - c.SessionStartHourUTC) * 4
}

type VWAPBouncePattern struct {
	Kind        VWAPBounceKind `json:"kind"`
	Entry       domain.Price   `json:"entry"`
	Stop        domain.Price   `json:"stop"`
	Target      domain.Price   `json:"target"`
	VWAP        domain.Price   `json:"session_vwap"`
	SwingTarget domain.Price   `json:"prior_swing_target"`
	RiskTicks   int64          `json:"risk_ticks"`
	DetectedAt  time.Time      `json:"detected_at"`
	TimeExitAt  time.Time      `json:"time_exit_at"`
	SpecVersion string         `json:"spec_version"`
}

// DetectVWAPBounce requires a prior close on one side of the UTC-session VWAP,
// then a current candle that touches VWAP and closes back on that side with a
// directional body. Entry is at the confirmation close. The stop is the touch
// candle's extreme; the target is the prior swing extreme over SwingLookbackBars.
func DetectVWAPBounce(window []domain.Candle, config VWAPBounceConfig, spreadTicks int64) (VWAPBouncePattern, bool) {
	if config.Validate() != nil || len(window) < config.RequiredBars() || spreadTicks < 0 {
		return VWAPBouncePattern{}, false
	}
	last := window[len(window)-1]
	if last.Timeframe != 15*time.Minute || last.OpenTime.IsZero() || last.CloseTime != last.OpenTime.Add(15*time.Minute) {
		return VWAPBouncePattern{}, false
	}
	for i := 1; i < len(window); i++ {
		if window[i].Symbol != last.Symbol || window[i].Timeframe != last.Timeframe || !window[i].OpenTime.After(window[i-1].OpenTime) {
			return VWAPBouncePattern{}, false
		}
	}

	utc := last.OpenTime.UTC()
	start := time.Date(utc.Year(), utc.Month(), utc.Day(), config.SessionStartHourUTC, 0, 0, 0, time.UTC)
	endHour := config.SessionEndHourUTC
	end := time.Date(utc.Year(), utc.Month(), utc.Day(), endHour%24, 0, 0, 0, time.UTC)
	if endHour == 24 {
		end = end.Add(24 * time.Hour)
	}
	if last.OpenTime.Before(start) || !last.CloseTime.Before(end) {
		return VWAPBouncePattern{}, false
	}

	var session []domain.Candle
	for _, bar := range window {
		barTime := bar.OpenTime.UTC()
		if barTime.Year() == utc.Year() && barTime.YearDay() == utc.YearDay() && !bar.OpenTime.Before(start) && bar.OpenTime.Before(end) {
			session = append(session, bar)
		}
	}
	if len(session) < config.SwingLookbackBars+2 || session[len(session)-1].OpenTime != last.OpenTime {
		return VWAPBouncePattern{}, false
	}
	for i := 1; i < len(session); i++ {
		if !session[i].OpenTime.Equal(session[i-1].CloseTime) {
			return VWAPBouncePattern{}, false
		}
	}

	priorVWAP, ok := tickVWAP(session[:len(session)-1])
	if !ok {
		return VWAPBouncePattern{}, false
	}
	currentVWAP, ok := tickVWAP(session)
	if !ok {
		return VWAPBouncePattern{}, false
	}
	previous := session[len(session)-2]
	entry := last.Close
	var kind VWAPBounceKind
	var stop, target domain.Price
	if previous.Close > priorVWAP && last.Low <= currentVWAP && last.Close > currentVWAP && last.Close > last.Open {
		kind, stop = VWAPBounceBullish, last.Low
		target = priorSwingHigh(session[len(session)-1-config.SwingLookbackBars : len(session)-1])
	} else if previous.Close < priorVWAP && last.High >= currentVWAP && last.Close < currentVWAP && last.Close < last.Open {
		kind, stop = VWAPBounceBearish, last.High
		target = priorSwingLow(session[len(session)-1-config.SwingLookbackBars : len(session)-1])
	} else {
		return VWAPBouncePattern{}, false
	}

	risk := int64(entry) - int64(stop)
	if kind == VWAPBounceBearish {
		risk = int64(stop) - int64(entry)
	}
	if risk <= 0 || target <= 0 ||
		(kind == VWAPBounceBullish && target <= entry) ||
		(kind == VWAPBounceBearish && target >= entry) {
		return VWAPBouncePattern{}, false
	}
	if spreadTicks > 0 && risk < spreadTicks*config.MinRiskSpreadMultiple {
		return VWAPBouncePattern{}, false
	}
	return VWAPBouncePattern{
		Kind: kind, Entry: entry, Stop: stop, Target: target, VWAP: currentVWAP,
		SwingTarget: target, RiskTicks: risk, DetectedAt: last.CloseTime,
		TimeExitAt: end, SpecVersion: VWAPBounceSpecVersion,
	}, true
}

func tickVWAP(bars []domain.Candle) (domain.Price, bool) {
	var pv, volume int64
	const maxInt64 = int64(^uint64(0) >> 1)
	for _, bar := range bars {
		if bar.TickCount == 0 || bar.TickCount > uint64(maxInt64) {
			return 0, false
		}
		v := int64(bar.TickCount)
		tp := (int64(bar.High) + int64(bar.Low) + int64(bar.Close)) / 3
		if tp <= 0 || v > maxInt64/tp || pv > maxInt64-tp*v || volume > maxInt64-v {
			return 0, false
		}
		pv += tp * v
		volume += v
	}
	if volume == 0 {
		return 0, false
	}
	return domain.Price(pv / volume), true
}

func priorSwingHigh(bars []domain.Candle) domain.Price {
	high := bars[0].High
	for _, bar := range bars[1:] {
		if bar.High > high {
			high = bar.High
		}
	}
	return high
}

func priorSwingLow(bars []domain.Candle) domain.Price {
	low := bars[0].Low
	for _, bar := range bars[1:] {
		if bar.Low < low {
			low = bar.Low
		}
	}
	return low
}
