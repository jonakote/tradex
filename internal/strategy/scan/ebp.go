package scan

import (
	"fmt"

	"tradex/internal/domain"
	"tradex/internal/features"
	"tradex/internal/instrument"
)

// EBP is an unvalidated, 4h research adaptation for FX, metals and spot crypto.
// The common stream/backtest engine owns fills, sequencing and exits.
type EBP struct {
	Config features.EBPConfig
}

func (EBP) Name() string        { return "EBP" }
func (EBP) Spec() string        { return features.EBPResearchSpecVersion }
func (EBP) Validated() bool     { return false }
func (d EBP) RequiredBars() int { return d.Config.RequiredBars() }

func (d EBP) Detect(spec instrument.Spec, window []domain.Candle, spreadTicks int64) (Setup, bool) {
	if spec.Symbol == "" || len(window) == 0 || spec.Symbol != window[len(window)-1].Symbol {
		return Setup{}, false
	}
	if spec.Class != instrument.ClassFX && spec.Class != instrument.ClassMetal && spec.Class != instrument.ClassCrypto {
		return Setup{}, false
	}
	pattern, ok := features.DetectEBP(window, d.Config)
	if !ok {
		return Setup{}, false
	}
	// Do not arm structures whose stop risk is less than three assumed spreads.
	if spreadTicks > 0 && pattern.RiskTicks < 3*spreadTicks {
		return Setup{}, false
	}
	side := "buy"
	if pattern.Side == features.EBPBearish {
		side = "sell"
	}
	return Setup{
		Side: side, EntryType: "LIMIT", Entry: pattern.Entry, Stop: pattern.Stop,
		Target: pattern.Target, RiskTicks: pattern.RiskTicks, Reward: pattern.RewardTicks,
		DetectedAt: pattern.DetectedAt, SkipFillBarExit: true,
		Reason: fmt.Sprintf("4h sweep/reclaim; %d bps retrace, %d bps ATR buffer", d.Config.EntryRetracementBps, d.Config.StopBufferATRBps),
		Diagnostics: map[string]any{
			"side": pattern.Side, "atr_ticks": pattern.ATR14Ticks,
			"risk_ticks": pattern.RiskTicks, "reward_ticks": pattern.RewardTicks,
			"entry_retracement_bps": d.Config.EntryRetracementBps,
			"stop_buffer_atr_bps":   d.Config.StopBufferATRBps,
			"spec_version":          pattern.SpecVersion,
		},
	}, true
}
