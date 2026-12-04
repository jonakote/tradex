package scan

import (
	"testing"
	"time"

	"tradex/internal/domain"
	"tradex/internal/features"
	"tradex/internal/instrument"
)

func TestSessionOpenMomentumDetectorAdaptsFeatureSetup(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2024, time.January, 2, 4, 0, 0, 0, loc)
	bars := make([]domain.Candle, 69)
	for i := range bars {
		open := start.Add(time.Duration(i) * 5 * time.Minute)
		h, l, close := domain.Price(10010), domain.Price(9990), domain.Price(10000)
		if i == 64 {
			l = 9965
		}
		if i == 65 {
			h = 10035
		}
		if i == 66 {
			h, l, close = 10015, 10000, 10010
		}
		if i == 67 {
			h, l, close = 10022, 10005, 10018
		}
		if i == 68 {
			h, l, close = 10030, 10008, 10025
		}
		barOpen := domain.Price(10000)
		if i == 67 {
			barOpen = 10010
		}
		if i == 68 {
			barOpen = 10018
		}
		bars[i] = domain.Candle{Symbol: "USATECHMID", Timeframe: 5 * time.Minute,
			OpenTime: open, CloseTime: open.Add(5 * time.Minute), Open: barOpen,
			High: h, Low: l, Close: close, TickCount: 1}
	}
	det := SessionOpenMomentum{Config: features.DefaultSessionOpenMomentumConfig()}
	setup, ok := det.Detect(mustUSATECHMIDSpec(t), bars, 1)
	if !ok {
		t.Fatal("expected wrapped setup")
	}
	if det.Name() != "SessionOpenMomentum" || det.Spec() != features.SessionOpenMomentumSpecVersion || det.Validated() {
		t.Fatalf("unexpected identity: %s %s validated=%t", det.Name(), det.Spec(), det.Validated())
	}
	if setup.Side != "buy" || setup.Entry != 10025 || setup.RiskTicks != 25 || setup.Target <= setup.Entry {
		t.Fatalf("unexpected adapted setup: %+v", setup)
	}
}

func mustUSATECHMIDSpec(t *testing.T) instrument.Spec {
	t.Helper()
	spec, ok := instrument.Lookup("USATECHMID")
	if !ok {
		t.Fatal("USATECHMID instrument missing")
	}
	return spec
}
