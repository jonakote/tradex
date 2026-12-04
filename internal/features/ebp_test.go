package features

import (
	"testing"
	"time"

	"tradex/internal/domain"
)

func ebpTestBars(current domain.Candle) []domain.Candle {
	base := time.Date(2023, 1, 2, 0, 0, 0, 0, time.UTC)
	bars := make([]domain.Candle, 15)
	for i := range bars {
		open := base.Add(time.Duration(i) * 4 * time.Hour)
		bars[i] = domain.Candle{Source: "test", Symbol: "EURUSD", Timeframe: 4 * time.Hour,
			OpenTime: open, CloseTime: open.Add(4 * time.Hour), Open: 1000, High: 1010, Low: 990, Close: 1000, TickCount: 1}
	}
	current.OpenTime = bars[14].OpenTime
	current.CloseTime = bars[14].CloseTime
	current.Source, current.Symbol, current.Timeframe, current.TickCount = "test", "EURUSD", 4*time.Hour, 1
	bars[14] = current
	return bars
}

func TestDetectEBPBuildsBullishLimitGeometry(t *testing.T) {
	bars := ebpTestBars(domain.Candle{Open: 1000, High: 1030, Low: 980, Close: 1015})
	got, ok := DetectEBP(bars, DefaultEBPConfig())
	if !ok {
		t.Fatal("expected bullish EBP setup")
	}
	if got.Side != EBPBullish || got.Entry != 1005 || got.Stop != 974 || got.Target != 1030 || got.RiskTicks != 31 || got.RewardTicks != 25 {
		t.Fatalf("unexpected geometry: %+v", got)
	}
	if !got.DetectedAt.Equal(bars[14].CloseTime) || got.ATR14Ticks != 22 {
		t.Fatalf("unexpected detection/ATR values: %+v", got)
	}
}

func TestDetectEBPMirrorsBearishGeometry(t *testing.T) {
	bullBars := ebpTestBars(domain.Candle{Open: 1000, High: 1030, Low: 980, Close: 1015})
	bearBars := make([]domain.Candle, len(bullBars))
	for i, bar := range bullBars {
		bearBars[i] = bar
		bearBars[i].Open = 4000 - bar.Open
		bearBars[i].High = 4000 - bar.Low
		bearBars[i].Low = 4000 - bar.High
		bearBars[i].Close = 4000 - bar.Close
	}
	bull, okBull := DetectEBP(bullBars, DefaultEBPConfig())
	bear, okBear := DetectEBP(bearBars, DefaultEBPConfig())
	if !okBull || !okBear || bear.Side != EBPBearish || int64(bull.Entry)+int64(bear.Entry) != 4000 || int64(bull.Stop)+int64(bear.Stop) != 4000 || int64(bull.Target)+int64(bear.Target) != 4000 || bull.RiskTicks != bear.RiskTicks || bull.RewardTicks != bear.RewardTicks {
		t.Fatalf("mirror mismatch: bull=%+v bear=%+v ok=%t/%t", bull, bear, okBull, okBear)
	}
}

func TestDetectEBPRejectsInsufficientHistoryAndWrongTimeframe(t *testing.T) {
	bars := ebpTestBars(domain.Candle{Open: 1000, High: 1030, Low: 980, Close: 1015})
	if _, ok := DetectEBP(bars[:14], DefaultEBPConfig()); ok {
		t.Fatal("detected with fewer than ATR lookback plus prior-close bars")
	}
	bars[14].Timeframe = time.Hour
	if _, ok := DetectEBP(bars, DefaultEBPConfig()); ok {
		t.Fatal("detected on a non-4h candle")
	}
}

func TestDetectEBPRejectsNonSignal(t *testing.T) {
	bars := ebpTestBars(domain.Candle{Open: 1000, High: 1020, Low: 995, Close: 1005})
	if _, ok := DetectEBP(bars, DefaultEBPConfig()); ok {
		t.Fatal("detected without sweeping the prior extreme")
	}
}

func TestEBPConfigRejectsOutOfRangeEntryAndBuffer(t *testing.T) {
	cfg := DefaultEBPConfig()
	cfg.EntryRetracementBps = 10000
	if err := cfg.Validate(); err == nil {
		t.Fatal("accepted 100% retracement entry")
	}
	cfg = DefaultEBPConfig()
	cfg.StopBufferATRBps = -1
	if err := cfg.Validate(); err == nil {
		t.Fatal("accepted negative ATR stop buffer")
	}
}
