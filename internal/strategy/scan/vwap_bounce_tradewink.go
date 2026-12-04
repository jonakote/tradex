package scan

import (
	"tradex/internal/domain"
	"tradex/internal/features"
	"tradex/internal/instrument"
)

type TradewinkVWAPBounce struct{}

func (TradewinkVWAPBounce) Name() string      { return "TradewinkVWAPBounce" }
func (TradewinkVWAPBounce) Spec() string      { return features.TradewinkVWAPBounceSpecVersion }
func (TradewinkVWAPBounce) Validated() bool   { return false }
func (TradewinkVWAPBounce) RequiredBars() int { return 96 }
func (TradewinkVWAPBounce) Detect(spec instrument.Spec, window []domain.Candle, spreadTicks int64) (Setup, bool) {
	p, ok := features.DetectTradewinkVWAPBounce(spec, window, spreadTicks)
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
	return Setup{Side: side, EntryType: "MARKET", Entry: p.Entry, Stop: p.Stop, Target: p.Target, DetectedAt: p.DetectedAt, TimeExitAt: p.TimeExitAt, RiskTicks: p.RiskTicks, Reward: reward, Reason: "Tradewink-inspired confirmed session VWAP pullback; TickCount activity proxy", Diagnostics: map[string]any{"session_vwap": p.VWAP, "spec_version": p.SpecVersion, "tickcount_is_volume_proxy": true}}, true
}
