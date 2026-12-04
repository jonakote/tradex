package main

import (
	"testing"
	"time"

	"tradex/internal/features"
	"tradex/internal/instrument"
	"tradex/internal/strategy/scan"
)

func TestPrintSOMFullResults(t *testing.T) {
	root := "/home/jonakote/.hermes/profiles/cybertrades/cache/scratch/session_open_momentum/validated_v0_1/"
	for _, name := range []string{"USATECHMID_m5_2022_2024.csv", "USATECHMID_m5_2025_2026_through_2026-11.csv"} {
		candles, err := readCandles(root+name, 2000, "USATECHMID", 5*time.Minute)
		if err != nil { t.Fatal(err) }
		candles, dropped, err := features.FilterCompleteSessionOpenMomentumDays(candles)
		if err != nil { t.Fatal(err) }
		cfg := features.DefaultSessionOpenMomentumConfig()
		det := scan.SessionOpenMomentum{Config: cfg}
		spec, ok := instrument.Lookup("USATECHMID")
		if !ok { t.Fatal("missing instrument") }
		params := scan.BTParams{Costs:scan.Costs{SpreadTicks:2588, SlippageTicks:1000}, SpreadTicks:2588, ExpiryBars:8, MaxHoldBars:48, RiskUnitTicks:100, RiskMinorPerTrade:10000, InitialEquityMinor:1000000}
		r, _, err := scan.Backtest("USATECHMID", spec, 5*time.Minute, candles, det, params)
		if err != nil { t.Fatal(err) }
		t.Logf("file=%s candles=%d dropped=%d full=%+v", name, len(candles), dropped, r)
	}
}
