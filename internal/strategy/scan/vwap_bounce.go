package scan

import (
	"tradex/internal/domain"
	"tradex/internal/features"
	"tradex/internal/instrument"
)

// VWAPBounce adapts the v0.1 session-anchored bounce hypothesis to the shared
// replay engine. It is research-only until it clears the promotion gates.
type VWAPBounce struct {
	Config features.VWAPBounceConfig
}

func (VWAPBounce) Name() string    { return "VWAPBounce" }
func (VWAPBounce) Spec() string    { return features.VWAPBounceSpecVersion }
func (VWAPBounce) Validated() bool { return false }
func (d VWAPBounce) RequiredBars() int {
	return d.Config.RequiredBars()
}

func (d VWAPBounce) Detect(_ instrument.Spec, window []domain.Candle, spreadTicks int64) (Setup, bool) {
	p, ok := features.DetectVWAPBounce(window, d.Config, spreadTicks)
	if !ok {
		return Setup{}, false
	}
	side := "buy"
	if p.Kind == features.VWAPBounceBearish {
		side = "sell"
	}
	reward := int64(p.Target) - int64(p.Entry)
	if reward < 0 {
		reward = -reward
	}
	return Setup{
		Side: side, EntryType: "MARKET", Entry: p.Entry, Stop: p.Stop, Target: p.Target,
		DetectedAt: p.DetectedAt, TimeExitAt: p.TimeExitAt, RiskTicks: p.RiskTicks, Reward: reward,
		Reason: "15m candle touched session VWAP and closed back beyond it; exit at prior swing or session close",
		Diagnostics: map[string]any{
			"session_vwap": p.VWAP, "prior_swing_target": p.SwingTarget,
			"time_exit_at": p.TimeExitAt, "spec_version": p.SpecVersion,
		},
	}, true
}
