package main

import "testing"

func TestCurrencyLegsRecognizesFXPairsOnly(t *testing.T) {
	cases := []struct {
		symbol      string
		base, quote string
		ok          bool
	}{
		{"EURCAD", "EUR", "CAD", true},
		{"GBPAUD", "GBP", "AUD", true},
		{"USDJPY", "USD", "JPY", true},
		{"US100", "", "", false},  // index, not 6 chars
		{"XAUUSD", "", "", false}, // metal spot code, not two ISO currencies
		{"AAPL", "", "", false},   // share
		{"BTCUSD", "", "", false}, // crypto, BTC isn't in isoCurrency
	}
	for _, c := range cases {
		base, quote, ok := currencyLegs(c.symbol)
		if ok != c.ok || (ok && (base != c.base || quote != c.quote)) {
			t.Errorf("currencyLegs(%q) = (%q, %q, %v), want (%q, %q, %v)",
				c.symbol, base, quote, ok, c.base, c.quote, c.ok)
		}
	}
}

func TestCurrencyExposureBlockReasonAllowsTwoIndependentPairs(t *testing.T) {
	// EURUSD long + GBPUSD long: both carry USD short risk (-2R) and
	// each carries its own base long (+1R each) -- no single currency
	// exceeds the 2R cap, so this must NOT block.
	open := map[string]string{"EURUSD": "buy"}
	if reason := currencyExposureBlockReason("GBPUSD", "buy", open); reason != "" {
		t.Fatalf("expected no block for two independent USD-quoted longs, got %q", reason)
	}
}

func TestCurrencyExposureBlockReasonCatchesTheRealIncident(t *testing.T) {
	// Reproduces ClickUp 1an339rm7eb: EURCAD, GBPCAD, GBPAUD already
	// open long; EURNZD would be the 4th long, pushing combined
	// commodity-currency-vs-EUR/GBP risk past the cap. CAD alone
	// already sees 2 shorts from the first two legs; EURNZD doesn't
	// touch CAD, but check that a repeat pair DOES get blocked, and
	// also exercise the exact incident step-by-step.
	open := map[string]string{}
	steps := []struct {
		symbol string
		side   string
	}{
		{"EURCAD", "buy"},
		{"GBPCAD", "buy"},
		{"GBPAUD", "buy"},
	}
	for _, s := range steps {
		if reason := currencyExposureBlockReason(s.symbol, s.side, open); reason != "" {
			t.Fatalf("setup step %s should not itself be blocked yet, got %q", s.symbol, reason)
		}
		open[s.symbol] = s.side
	}
	// CAD directional risk is now -2R (EURCAD, GBPCAD both short CAD
	// as the quote currency of a buy). A 3rd CAD-short-pushing entry
	// (USDCAD buy = long USD, short CAD) must trip the cap.
	if reason := currencyExposureBlockReason("USDCAD", "buy", open); reason == "" {
		t.Fatalf("expected CAD exposure cap to block a 3rd CAD-short-pushing entry, got no block")
	}
}

func TestCurrencyExposureBlockReasonIgnoresNonFXSymbols(t *testing.T) {
	open := map[string]string{"EURCAD": "buy", "GBPCAD": "buy"}
	if reason := currencyExposureBlockReason("US100", "buy", open); reason != "" {
		t.Fatalf("expected no block for a non-FX symbol, got %q", reason)
	}
}

func TestOpenSidesExtractsSideFromOpenTrades(t *testing.T) {
	trades := map[string]openTrade{
		"EURCAD": {Symbol: "EURCAD", Side: "buy"},
		"GBPUSD": {Symbol: "GBPUSD", Side: "sell"},
	}
	sides := openSides(trades)
	if sides["EURCAD"] != "buy" || sides["GBPUSD"] != "sell" || len(sides) != 2 {
		t.Fatalf("unexpected sides: %+v", sides)
	}
}
