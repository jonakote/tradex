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

func TestCurrencyExposureBlockReasonBlocksSecondPairSharingACurrency(t *testing.T) {
	// At the 1.0R cap (tightened 2026-12-30, ClickUp 1an339rm7zx):
	// EURUSD long + GBPUSD long both carry USD short risk, which sums
	// to -2R on USD -- over the 1.0R cap, so the second entry is now
	// blocked. This is a deliberate behavior change from the original
	// 2.0R cap, which allowed this case; see the CurrencyExposureCapR
	// doc comment for the backtest and tradeoff.
	open := map[string]string{"EURUSD": "buy"}
	if reason := currencyExposureBlockReason("GBPUSD", "buy", open); reason == "" {
		t.Fatalf("expected the 1.0R cap to block a second USD-quoted long sharing USD risk")
	}
}

func TestCurrencyExposureBlockReasonAllowsPairsSharingNoCurrency(t *testing.T) {
	// EURUSD long + GBPJPY long share no currency leg at all, so even
	// the tightened 1.0R cap must not block this.
	open := map[string]string{"EURUSD": "buy"}
	if reason := currencyExposureBlockReason("GBPJPY", "buy", open); reason != "" {
		t.Fatalf("expected no block for pairs sharing no currency, got %q", reason)
	}
}

func TestCurrencyExposureBlockReasonCatchesTheRealIncident(t *testing.T) {
	// Reproduces ClickUp 1an339rm7eb: EURCAD, GBPCAD, GBPAUD already
	// open long; EURNZD would be the 4th long, pushing combined
	// commodity-currency-vs-EUR/GBP risk past the cap. At the current
	// 1.0R cap (tightened 2026-12-30, ClickUp 1an339rm7zx) the second
	// leg alone (GBPCAD, both short CAD) already trips it -- a stronger
	// catch than the original 2.0R cap, which only tripped on a 3rd
	// same-currency entry. Step through only the first leg, then
	// confirm the second leg blocks.
	open := map[string]string{}
	if reason := currencyExposureBlockReason("EURCAD", "buy", open); reason != "" {
		t.Fatalf("first leg should not itself be blocked yet, got %q", reason)
	}
	open["EURCAD"] = "buy"
	// CAD directional risk is now -1R (EURCAD short CAD as the buy's
	// quote currency). GBPCAD buy pushes it to -2R, over the 1.0R cap.
	if reason := currencyExposureBlockReason("GBPCAD", "buy", open); reason == "" {
		t.Fatalf("expected the 1.0R CAD exposure cap to block the 2nd CAD-short-pushing entry, got no block")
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
