package features

import (
	"errors"
	"sort"
	"time"

	"tradex/internal/domain"
)

const AsianRangeBreakoutSpecVersion = "asian-range-breakout-0.1.0"

var asianRangeNY, asianRangeNYErr = time.LoadLocation("America/New_York")

type AsianRangeKind string

const (
	AsianRangeBullish AsianRangeKind = "ASIAN_RANGE_BULLISH"
	AsianRangeBearish AsianRangeKind = "ASIAN_RANGE_BEARISH"
)

// AsianRangeBreakoutConfig is a fixed, testable hourly proxy of a session
// breakout. Hours are New York local time and the ADR filter is measured only
// from completed prior New York dates.
type AsianRangeBreakoutConfig struct {
	ADRDays        int   `json:"adr_days"`
	MinRangeADRBps int64 `json:"min_range_adr_bps"`
	MaxRangeADRBps int64 `json:"max_range_adr_bps"`
	RangeStartHour int   `json:"range_start_hour_ny"`
	RangeEndHour   int   `json:"range_end_hour_ny"`
	TradeStartHour int   `json:"trade_start_hour_ny"`
	TradeEndHour   int   `json:"trade_end_hour_ny"`
	TargetRangeBps int64 `json:"target_range_bps"`
	ExitHour       int   `json:"exit_hour_ny"`
	MinDailyBars   int   `json:"min_daily_bars"`
}

func DefaultAsianRangeBreakoutConfig() AsianRangeBreakoutConfig {
	return AsianRangeBreakoutConfig{
		ADRDays: 14, MinRangeADRBps: 2500, MaxRangeADRBps: 4500,
		RangeStartHour: 19, RangeEndHour: 2, TradeStartHour: 2, TradeEndHour: 5,
		TargetRangeBps: 10000, ExitHour: 12, MinDailyBars: 18,
	}
}

func (c AsianRangeBreakoutConfig) Validate() error {
	if c.ADRDays < 1 || c.ADRDays > 30 {
		return errors.New("asian-range ADR days must be within 1..30")
	}
	if c.MinRangeADRBps <= 0 || c.MaxRangeADRBps < c.MinRangeADRBps {
		return errors.New("asian-range ADR bounds must be positive and ordered")
	}
	if c.RangeStartHour < 0 || c.RangeStartHour > 23 || c.RangeEndHour < 0 || c.RangeEndHour > 23 || c.RangeStartHour == c.RangeEndHour {
		return errors.New("asian-range hours must define a non-empty local-time window")
	}
	if c.TradeStartHour < 0 || c.TradeStartHour > 23 || c.TradeEndHour < 1 || c.TradeEndHour > 24 || c.TradeStartHour >= c.TradeEndHour {
		return errors.New("asian-range trade hours must define an increasing local-time window")
	}
	if c.TargetRangeBps <= 0 || c.ExitHour < 1 || c.ExitHour > 23 || c.MinDailyBars < 1 || c.MinDailyBars > 24 {
		return errors.New("asian-range target, exit hour or daily-bar minimum is invalid")
	}
	return nil
}

func (c AsianRangeBreakoutConfig) RequiredBars() int {
	// An ADR trading day spans roughly 36 calendar-hour bars after weekends,
	// plus the current day and the overnight range.
	return c.ADRDays*36 + 8
}

// AsianRangeSetup is a single confirmed close outside the normal-sized Asian
// range. Entry is at the signal close; exit geometry is fixed from that bar.
type AsianRangeSetup struct {
	Kind            AsianRangeKind `json:"kind"`
	Entry           domain.Price   `json:"entry"`
	Stop            domain.Price   `json:"stop"`
	Target          domain.Price   `json:"target"`
	RangeHigh       domain.Price   `json:"range_high"`
	RangeLow        domain.Price   `json:"range_low"`
	RangeWidthTicks int64          `json:"range_width_ticks"`
	ADRTicks        int64          `json:"adr_ticks"`
	ADRDays         int            `json:"adr_days"`
	RangeADRBps     int64          `json:"range_adr_bps"`
	RiskTicks       int64          `json:"risk_ticks"`
	DetectedAt      time.Time      `json:"detected_at"`
	TimeExitAt      time.Time      `json:"time_exit_at"`
	SpecVersion     string         `json:"spec_version"`
}

type asianDailyRange struct {
	date  time.Time
	high  domain.Price
	low   domain.Price
	count int
}

// DetectAsianRangeBreakout uses only the supplied closed hourly bars. The
// Asian box is the previous NY date 19:00–24:00 plus the current NY date
// 00:00–02:00. Signals require the first close outside that box during bars
// opened from 02:00 through 04:00 NY. One attempt is allowed per NY date.
func DetectAsianRangeBreakout(window []domain.Candle, config AsianRangeBreakoutConfig) (AsianRangeSetup, bool) {
	if config.Validate() != nil || asianRangeNYErr != nil || len(window) < config.RequiredBars() {
		return AsianRangeSetup{}, false
	}
	last := window[len(window)-1]
	if last.Symbol != "XAUUSD" || last.Timeframe != time.Hour {
		return AsianRangeSetup{}, false
	}
	for i := 1; i < len(window); i++ {
		if !window[i].OpenTime.After(window[i-1].OpenTime) || window[i].Symbol != last.Symbol || window[i].Timeframe != time.Hour {
			return AsianRangeSetup{}, false
		}
	}

	localLast := last.OpenTime.In(asianRangeNY)
	if localLast.Hour() < config.TradeStartHour || localLast.Hour() >= config.TradeEndHour {
		return AsianRangeSetup{}, false
	}
	day := localMidnight(localLast, asianRangeNY)
	priorDay := day.AddDate(0, 0, -1)
	var rangeHigh, rangeLow domain.Price
	rangeBars := 0
	for _, bar := range window {
		local := bar.OpenTime.In(asianRangeNY)
		barDay := localMidnight(local, asianRangeNY)
		inRange := sameDate(barDay, priorDay) && local.Hour() >= config.RangeStartHour ||
			sameDate(barDay, day) && local.Hour() < config.RangeEndHour
		if !inRange || bar.OpenTime.After(last.OpenTime) {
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
	if rangeBars < 5 || rangeHigh <= rangeLow {
		return AsianRangeSetup{}, false
	}

	adr, ok := asianADR(window, day, config)
	if !ok || adr <= 0 {
		return AsianRangeSetup{}, false
	}
	rangeWidth := int64(rangeHigh - rangeLow)
	rangeADRBps := rangeWidth * 10000 / adr
	if rangeADRBps < config.MinRangeADRBps || rangeADRBps > config.MaxRangeADRBps {
		return AsianRangeSetup{}, false
	}

	// Any earlier qualifying close on this NY date consumes the one daily
	// attempt, even if its resulting position has since exited.
	for _, bar := range window[:len(window)-1] {
		local := bar.OpenTime.In(asianRangeNY)
		if !sameDate(localMidnight(local, asianRangeNY), day) || local.Hour() < config.TradeStartHour || local.Hour() >= config.TradeEndHour {
			continue
		}
		if bar.Close > rangeHigh || bar.Close < rangeLow {
			return AsianRangeSetup{}, false
		}
	}

	lastClose := last.Close
	mid := domain.Price((int64(rangeHigh) + int64(rangeLow)) / 2)
	var kind AsianRangeKind
	var target domain.Price
	if lastClose > rangeHigh {
		kind = AsianRangeBullish
		target = domain.Price(int64(rangeHigh) + rangeWidth*config.TargetRangeBps/10000)
	} else if lastClose < rangeLow {
		kind = AsianRangeBearish
		target = domain.Price(int64(rangeLow) - rangeWidth*config.TargetRangeBps/10000)
	} else {
		return AsianRangeSetup{}, false // wicks do not trigger
	}
	stop := mid
	if kind == AsianRangeBullish && target <= lastClose || kind == AsianRangeBearish && target >= lastClose {
		return AsianRangeSetup{}, false
	}
	risk := int64(lastClose) - int64(stop)
	if risk < 0 {
		risk = -risk
	}
	if risk == 0 {
		return AsianRangeSetup{}, false
	}
	localDate := localLast
	exitAt := time.Date(localDate.Year(), localDate.Month(), localDate.Day(), config.ExitHour, 0, 0, 0, asianRangeNY)
	if !last.CloseTime.Before(exitAt) {
		return AsianRangeSetup{}, false
	}
	return AsianRangeSetup{
		Kind: kind, Entry: lastClose, Stop: stop, Target: target,
		RangeHigh: rangeHigh, RangeLow: rangeLow, RangeWidthTicks: rangeWidth,
		ADRTicks: adr, ADRDays: config.ADRDays, RangeADRBps: rangeADRBps, RiskTicks: risk,
		DetectedAt: last.CloseTime, TimeExitAt: exitAt,
		SpecVersion: AsianRangeBreakoutSpecVersion,
	}, true
}

func asianADR(window []domain.Candle, currentDay time.Time, config AsianRangeBreakoutConfig) (int64, bool) {
	groups := make(map[string]*asianDailyRange)
	for _, bar := range window {
		local := bar.OpenTime.In(asianRangeNY)
		date := localMidnight(local, asianRangeNY)
		if !date.Before(currentDay) {
			continue
		}
		key := date.Format("2006-01-02")
		group := groups[key]
		if group == nil {
			group = &asianDailyRange{date: date, high: bar.High, low: bar.Low}
			groups[key] = group
		}
		if bar.High > group.high {
			group.high = bar.High
		}
		if bar.Low < group.low {
			group.low = bar.Low
		}
		group.count++
	}
	days := make([]asianDailyRange, 0, len(groups))
	for _, group := range groups {
		if group.count >= config.MinDailyBars && group.high > group.low {
			days = append(days, *group)
		}
	}
	sort.Slice(days, func(i, j int) bool { return days[i].date.After(days[j].date) })
	if len(days) < config.ADRDays {
		return 0, false
	}
	var total int64
	for _, day := range days[:config.ADRDays] {
		total += int64(day.high - day.low)
	}
	return total / int64(config.ADRDays), true
}

func localMidnight(t time.Time, loc *time.Location) time.Time {
	local := t.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
}

func sameDate(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}
