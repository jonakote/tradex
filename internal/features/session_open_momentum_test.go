package features

import (
	"testing"
	"time"

	"tradex/internal/domain"
)

func somFixture(t *testing.T, direction int64) []domain.Candle {
	t.Helper()
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2024, time.January, 2, 4, 0, 0, 0, loc)
	bars := make([]domain.Candle, 69) // complete 04:00–09:25 premarket plus 09:30–09:40 RTH
	for i := range bars {
		open := start.Add(time.Duration(i) * 5 * time.Minute)
		o, h, l, c := domain.Price(10000), domain.Price(10010), domain.Price(9990), domain.Price(10000)
		if i == 64 {
			l = 9965
		}
		if i == 65 {
			h = 10035
		}
		switch i {
		case 66:
			o, h, l, c = 10000, 10015, 10000, 10010
		case 67:
			o, h, l, c = 10010, 10022, 10005, 10018
		case 68:
			o, h, l, c = 10018, 10030, 10008, 10025
		}
		if direction < 0 {
			o, h, l, c = 20000-o, 20000-l, 20000-h, 20000-c
		}
		bars[i] = domain.Candle{Symbol: "USATECHMID", Timeframe: 5 * time.Minute,
			OpenTime: open, CloseTime: open.Add(5 * time.Minute), Open: o, High: h, Low: l, Close: c, TickCount: 1}
	}
	return bars
}

func TestSessionOpenMomentumRequiredBarsCoverPremarketAndOpeningRange(t *testing.T) {
	if got, want := DefaultSessionOpenMomentumConfig().RequiredBars(), 69; got != want {
		t.Fatalf("required bars = %d, want %d (66 premarket + 3 opening)", got, want)
	}
}

func TestDetectSessionOpenMomentumUsesConfirmedNYOpeningMove(t *testing.T) {
	cfg := DefaultSessionOpenMomentumConfig()
	got, ok := DetectSessionOpenMomentum(somFixture(t, 1), cfg, 1)
	if !ok {
		t.Fatal("expected bullish NY-open setup")
	}
	if got.Kind != SessionOpenMomentumBullish || got.Entry != 10025 || got.Stop != 10000 || got.Target != 10035 || got.RiskTicks != 25 {
		t.Fatalf("unexpected setup geometry: %+v", got)
	}
	if got.DetectedAt.Hour() == 0 || got.Target <= got.Entry || !got.TimeExitAt.After(got.DetectedAt) {
		t.Fatalf("invalid target or timing: %+v", got)
	}
}

func TestDetectSessionOpenMomentumMirrorsShort(t *testing.T) {
	cfg := DefaultSessionOpenMomentumConfig()
	got, ok := DetectSessionOpenMomentum(somFixture(t, -1), cfg, 1)
	if !ok {
		t.Fatal("expected bearish NY-open setup")
	}
	if got.Kind != SessionOpenMomentumBearish || got.Entry >= got.Stop || got.Target != 9965 || got.Target >= got.Entry {
		t.Fatalf("unexpected mirrored geometry: %+v", got)
	}
}

func TestDetectSessionOpenMomentumRejectsTargetAlreadyPassed(t *testing.T) {
	bars := somFixture(t, 1)
	bars[68].High = 10040
	bars[68].Close = 10036
	if _, ok := DetectSessionOpenMomentum(bars, DefaultSessionOpenMomentumConfig(), 1); ok {
		t.Fatal("must reject a premarket target already at or behind the confirmed close")
	}
}

func TestDetectSessionOpenMomentumRequiresPremarketWindow(t *testing.T) {
	bars := somFixture(t, 1)
	bars = bars[len(bars)-14:]
	if _, ok := DetectSessionOpenMomentum(bars, DefaultSessionOpenMomentumConfig(), 1); ok {
		t.Fatal("must not emit a setup without the full premarket target window")
	}
}

func TestDetectSessionOpenMomentumRejectsNonSignalBar(t *testing.T) {
	bars := somFixture(t, 1)
	last := len(bars) - 1
	bars[last].OpenTime = bars[last].OpenTime.Add(5 * time.Minute)
	bars[last].CloseTime = bars[last].CloseTime.Add(5 * time.Minute)
	if _, ok := DetectSessionOpenMomentum(bars, DefaultSessionOpenMomentumConfig(), 1); ok {
		t.Fatal("must not emit away from the fixed 09:40–09:45 NY confirmation bar")
	}
}

func TestFilterCompleteSessionOpenMomentumDaysDropsIncompleteCashDay(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	var bars []domain.Candle
	for day := 2; day <= 3; day++ {
		date := time.Date(2024, time.January, day, 9, 30, 0, 0, loc)
		for i := 0; i < 78; i++ {
			if day == 3 && i == 1 {
				continue
			}
			open := date.Add(time.Duration(i) * 5 * time.Minute)
			bars = append(bars, domain.Candle{Symbol: "USATECHMID", Timeframe: 5 * time.Minute,
				OpenTime: open, CloseTime: open.Add(5 * time.Minute), Open: 10000, High: 10010,
				Low: 9990, Close: 10000, TickCount: 1})
		}
		if day == 3 {
			open := time.Date(2024, time.January, day, 8, 0, 0, 0, loc)
			bars = append(bars, domain.Candle{Symbol: "USATECHMID", Timeframe: 5 * time.Minute,
				OpenTime: open, CloseTime: open.Add(5 * time.Minute), Open: 10000, High: 10010,
				Low: 9990, Close: 10000, TickCount: 1})
		}
	}
	for _, bar := range bars {
		if bar.OpenTime.In(loc).Day() == 2 {
			bars = append(bars, bar)
			break
		}
	}
	filtered, dropped, err := FilterCompleteSessionOpenMomentumDays(bars)
	if err != nil {
		t.Fatal(err)
	}
	if dropped != 2 || len(filtered) != 0 {
		t.Fatalf("duplicate or missing RTH bars were accepted: retained=%d dropped=%d; want 0 and 2", len(filtered), dropped)
	}
}
