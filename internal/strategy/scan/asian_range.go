package scan

import (
	"fmt"

	"tradex/internal/domain"
	"tradex/internal/features"
	"tradex/internal/instrument"
)

// AsianRangeBreakout adapts the XAUUSD research detector to the shared scan
// engine. It remains unvalidated and is not enabled by any live configuration.
type AsianRangeBreakout struct {
	Config features.AsianRangeBreakoutConfig
}

func (AsianRangeBreakout) Name() string    { return "AsianRangeBreakout" }
func (AsianRangeBreakout) Spec() string    { return features.AsianRangeBreakoutSpecVersion }
func (AsianRangeBreakout) Validated() bool { return false }
func (d AsianRangeBreakout) RequiredBars() int {
	return d.Config.RequiredBars()
}

func (d AsianRangeBreakout) Detect(spec instrument.Spec, window []domain.Candle, _ int64) (Setup, bool) {
	if spec.Symbol != "XAUUSD" {
		return Setup{}, false
	}
	p, ok := features.DetectAsianRangeBreakout(window, d.Config)
	if !ok {
		return Setup{}, false
	}
	side := "buy"
	if p.Kind == features.AsianRangeBearish {
		side = "sell"
	}
	reward := int64(p.Target) - int64(p.Entry)
	if reward < 0 {
		reward = -reward
	}
	return Setup{
		Side: side, EntryType: "MARKET", Entry: p.Entry, Stop: p.Stop, Target: p.Target,
		DetectedAt: p.DetectedAt, TimeExitAt: p.TimeExitAt, RiskTicks: p.RiskTicks, Reward: reward,
		Reason: fmt.Sprintf("first hourly close outside a %d-tick Asian range (%d bps of ADR%d)", p.RangeWidthTicks, p.RangeADRBps, p.ADRDays),
		Diagnostics: map[string]any{
			"range_high": p.RangeHigh, "range_low": p.RangeLow, "range_width_ticks": p.RangeWidthTicks,
			"adr_ticks": p.ADRTicks, "adr_days": p.ADRDays, "range_adr_bps": p.RangeADRBps,
			"time_exit_at": p.TimeExitAt, "spec_version": p.SpecVersion,
		},
	}, true
}
