package features

import (
	"errors"
	"time"

	"tradex/internal/domain"
)

const EBPResearchSpecVersion = "ebp-4h-research-adaptation-0.1.0"

type EBPSide string

const (
	EBPBullish EBPSide = "BULLISH"
	EBPBearish EBPSide = "BEARISH"
)

// EBPConfig operationalizes a source-underspecified EBP pattern as a 4h limit
// trade. Entry is a retracement from the signal candle's directional extreme;
// the stop is beyond its sweep wick and the target is its opposite extreme.
type EBPConfig struct {
	EntryRetracementBps int64 `json:"entry_retracement_bps"`
	ATRPeriod           int   `json:"atr_period"`
	StopBufferATRBps    int64 `json:"stop_buffer_atr_bps"`
}

func DefaultEBPConfig() EBPConfig {
	return EBPConfig{EntryRetracementBps: 5000, ATRPeriod: 14, StopBufferATRBps: 2500}
}

func (c EBPConfig) Validate() error {
	if c.EntryRetracementBps <= 0 || c.EntryRetracementBps >= 10000 {
		return errors.New("EBP entry retracement must be within 1..9999 bps")
	}
	if c.ATRPeriod < 2 || c.ATRPeriod > 1000 {
		return errors.New("EBP ATR period must be within 2..1000")
	}
	if c.StopBufferATRBps < 0 || c.StopBufferATRBps > 50000 {
		return errors.New("EBP ATR stop buffer must be within 0..50000 bps")
	}
	return nil
}

func (c EBPConfig) RequiredBars() int {
	if c.Validate() != nil {
		return 0
	}
	// ATR true range for the oldest included candle needs its prior close.
	return c.ATRPeriod + 1
}

type EBPSetup struct {
	Side        EBPSide      `json:"side"`
	Entry       domain.Price `json:"entry"`
	Stop        domain.Price `json:"stop"`
	Target      domain.Price `json:"target"`
	ATR14Ticks  int64        `json:"atr14_ticks"`
	RiskTicks   int64        `json:"risk_ticks"`
	RewardTicks int64        `json:"reward_ticks"`
	DetectedAt  time.Time    `json:"detected_at"`
	SpecVersion string       `json:"spec_version"`
}

// DetectEBP detects only from complete, closed 4h bars. The candle-shape rule
// is the video's illustrated sweep/reclaim; all execution details are a
// separately named research adaptation, not a claim of source fidelity.
func DetectEBP(window []domain.Candle, config EBPConfig) (EBPSetup, bool) {
	if config.Validate() != nil || len(window) < config.RequiredBars() {
		return EBPSetup{}, false
	}
	last := window[len(window)-1]
	if last.Timeframe != 4*time.Hour || last.Symbol == "" {
		return EBPSetup{}, false
	}
	for i, bar := range window {
		if bar.Validate() != nil || bar.Symbol != last.Symbol || bar.Timeframe != last.Timeframe {
			return EBPSetup{}, false
		}
		if i > 0 && (!bar.OpenTime.After(window[i-1].OpenTime) || bar.OpenTime.Before(window[i-1].CloseTime)) {
			return EBPSetup{}, false
		}
	}

	previous := window[len(window)-2]
	bullish := last.Low < previous.Low && last.Close > previous.Open
	bearish := last.High > previous.High && last.Close < previous.Open
	if bullish == bearish {
		return EBPSetup{}, false
	}

	var trSum int64
	firstTR := len(window) - config.ATRPeriod
	for i := firstTR; i < len(window); i++ {
		bar, prior := window[i], window[i-1]
		tr := int64(bar.High - bar.Low)
		if gap := absPrice(int64(bar.High - prior.Close)); gap > tr {
			tr = gap
		}
		if gap := absPrice(int64(bar.Low - prior.Close)); gap > tr {
			tr = gap
		}
		trSum += tr
	}
	atr := trSum / int64(config.ATRPeriod)
	if atr <= 0 {
		return EBPSetup{}, false
	}
	buffer := (atr*config.StopBufferATRBps + 9999) / 10000
	rangeTicks := int64(last.High - last.Low)
	if rangeTicks <= 0 {
		return EBPSetup{}, false
	}
	retrace := (rangeTicks*config.EntryRetracementBps + 5000) / 10000
	var setup EBPSetup
	setup.ATR14Ticks = atr
	setup.DetectedAt = last.CloseTime
	setup.SpecVersion = EBPResearchSpecVersion
	if bullish {
		setup.Side = EBPBullish
		setup.Entry = last.High - domain.Price(retrace)
		setup.Stop = last.Low - domain.Price(buffer)
		setup.Target = last.High
	} else {
		setup.Side = EBPBearish
		setup.Entry = last.Low + domain.Price(retrace)
		setup.Stop = last.High + domain.Price(buffer)
		setup.Target = last.Low
	}
	setup.RiskTicks = absPrice(int64(setup.Entry - setup.Stop))
	setup.RewardTicks = absPrice(int64(setup.Target - setup.Entry))
	if setup.RiskTicks <= 0 || setup.RewardTicks <= 0 || setup.Entry <= 0 || setup.Stop <= 0 || setup.Target <= 0 {
		return EBPSetup{}, false
	}
	return setup, true
}

func absPrice(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
