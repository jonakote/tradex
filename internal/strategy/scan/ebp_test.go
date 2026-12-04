package scan

import (
	"testing"
	"time"

	"tradex/internal/domain"
	"tradex/internal/features"
	"tradex/internal/instrument"
)

func ebpScanWindow() []domain.Candle {
	start := time.Date(2023, 1, 2, 0, 0, 0, 0, time.UTC)
	bars := make([]domain.Candle, 15)
	for i := range bars {
		open := start.Add(time.Duration(i) * 4 * time.Hour)
		bars[i] = domain.Candle{Source: "test", Symbol: "EURUSD", Timeframe: 4 * time.Hour,
			OpenTime: open, CloseTime: open.Add(4 * time.Hour), Open: 1000, High: 1010, Low: 990, Close: 1000, TickCount: 1}
	}
	bars[14].High, bars[14].Low, bars[14].Close = 1030, 980, 1015
	return bars
}

func TestEBPDetectorCreatesUnvalidatedLimitSetup(t *testing.T) {
	spec, ok := instrument.Lookup("EURUSD")
	if !ok {
		t.Fatal("missing EURUSD spec")
	}
	det := EBP{Config: features.DefaultEBPConfig()}
	if det.Validated() || det.Spec() != features.EBPResearchSpecVersion || det.RequiredBars() != 15 {
		t.Fatalf("unexpected detector metadata: %+v", det)
	}
	setup, found := det.Detect(spec, ebpScanWindow(), 0)
	if !found {
		t.Fatal("expected a setup")
	}
	if setup.Side != "buy" || setup.EntryType != "LIMIT" || setup.Entry != 1005 || setup.Stop != 974 || setup.Target != 1030 || setup.RiskTicks != 31 || setup.Reward != 25 || !setup.SkipFillBarExit {
		t.Fatalf("unexpected setup: %+v", setup)
	}
}

func TestEBPDetectorAppliesThreeSpreadRiskFloor(t *testing.T) {
	spec, _ := instrument.Lookup("EURUSD")
	det := EBP{Config: features.DefaultEBPConfig()}
	if _, found := det.Detect(spec, ebpScanWindow(), 11); found {
		t.Fatal("accepted 31 ticks of risk against an assumed 11-tick spread; minimum is 33")
	}
	if _, found := det.Detect(spec, ebpScanWindow(), 10); !found {
		t.Fatal("rejected risk equal to the 3x spread floor")
	}
}

func TestEBPBacktestArmsAndBooksQualifyingSignal(t *testing.T) {
	bars := ebpScanWindow()
	for _, next := range []struct{ high, low, close int64 }{{1020, 1000, 1010}, {1030, 1005, 1025}} {
		open := bars[len(bars)-1].OpenTime.Add(4 * time.Hour)
		bars = append(bars, domain.Candle{Source: "test", Symbol: "EURUSD", Timeframe: 4 * time.Hour,
			OpenTime: open, CloseTime: open.Add(4 * time.Hour), Open: 1015,
			High: domain.Price(next.high), Low: domain.Price(next.low), Close: domain.Price(next.close), TickCount: 1})
	}
	spec, _ := instrument.Lookup("EURUSD")
	params := DefaultBTParams()
	params.Costs = Costs{}
	params.SpreadTicks = 0
	params.ExpiryBars = 1
	params.MaxHoldBars = 12
	result, _, err := Backtest("EURUSD", spec, 4*time.Hour, bars, EBP{Config: features.DefaultEBPConfig()}, params)
	if err != nil {
		t.Fatal(err)
	}
	if result.Armed != 1 || result.Filled != 1 || result.Report.Trades != 1 || result.TargetExits != 1 {
		t.Fatalf("expected one armed, filled, targeted trade; got %+v", result)
	}
}
