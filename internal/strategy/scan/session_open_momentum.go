package scan

import (
	"tradex/internal/domain"
	"tradex/internal/features"
	"tradex/internal/instrument"
)

// SessionOpenMomentum runs the research-only NY-open adaptation through the
// same lifecycle, cost and ambiguous-bar rules as other stratlab detectors.
type SessionOpenMomentum struct {
	Config features.SessionOpenMomentumConfig
}

func (SessionOpenMomentum) Name() string        { return "SessionOpenMomentum" }
func (SessionOpenMomentum) Spec() string        { return features.SessionOpenMomentumSpecVersion }
func (SessionOpenMomentum) Validated() bool     { return false }
func (d SessionOpenMomentum) RequiredBars() int { return d.Config.RequiredBars() }

func (d SessionOpenMomentum) Detect(spec instrument.Spec, window []domain.Candle, spreadTicks int64) (Setup, bool) {
	if spec.Symbol != "USATECHMID" {
		return Setup{}, false
	}
	p, ok := features.DetectSessionOpenMomentum(window, d.Config, spreadTicks)
	if !ok {
		return Setup{}, false
	}
	side := "buy"
	if p.Kind == features.SessionOpenMomentumBearish {
		side = "sell"
	}
	reward := int64(p.Target) - int64(p.Entry)
	if reward < 0 {
		reward = -reward
	}
	return Setup{
		Side: side, EntryType: "MARKET", Entry: p.Entry, Stop: p.Stop, Target: p.Target,
		DetectedAt: p.DetectedAt, TimeExitAt: p.TimeExitAt, RiskTicks: p.RiskTicks, Reward: reward,
		Reason: "first 15-minute NY cash-open displacement passed ATR bounds; stop at opposite opening-range extreme",
		Diagnostics: map[string]any{
			"atr_ticks": p.ATRTicks, "move_ticks": p.MoveTicks,
			"time_exit_at": p.TimeExitAt, "spec_version": p.SpecVersion,
		},
	}, true
}
