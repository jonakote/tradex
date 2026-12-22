// currency_cap.go: bounds combined FX currency exposure across every
// open position this execute process (and any sibling execute process
// sharing data/demo_open_trades.json) currently holds.
//
// Found 2026-12-21 21:01 UTC: STOCHASTIC opened 4 simultaneous longs --
// EURCAD, GBPCAD, GBPAUD, EURNZD -- all really the same bet (EUR/GBP up
// against commodity currencies), carrying about 4R of combined risk
// through one correlated move, not four independent ones. CAD then
// strengthened and EURCAD/GBPCAD lost together on 2026-12-22 05:01 UTC.
// Sizing and stops were each individually correct; nothing summed risk
// PER CURRENCY across symbols. ClickUp 1an339rm7eb.
//
// This treats every open FX position as contributing ~1R to its two
// currency legs (base long/quote short, or the reverse for a sell) --
// not a literal recomputed R-at-risk, but the system's own convention:
// every live entry is sized by SizeToStop to the strategy's configured
// riskPct of equity, so one open trade is already approximately one
// "R" of risk by construction. Non-FX symbols (indices, metals, shares,
// crypto) are not 3+3 ISO currency pairs and this cap does not apply to
// them.
package main

import (
	"fmt"
	"math"
)

// CurrencyExposureCapR is the maximum combined directional risk (in R,
// ~1 open FX position each) any single ISO currency may carry, long or
// short, across every open position system-wide. Chosen as the
// smallest cap that still allows the common "two independent pairs
// sharing a currency" case (e.g. EURUSD + GBPUSD both carry USD risk)
// while blocking the 4-into-one-bet case that triggered this change.
const CurrencyExposureCapR = 2.0

// isoCurrency lists the 3-letter currency codes this system actually
// trades (per marginFactorPct's FX entries). Used only to recognize a
// 6-letter symbol as a real currency pair, not to validate full ISO
// 4217 coverage.
var isoCurrency = map[string]bool{
	"USD": true, "EUR": true, "GBP": true, "JPY": true,
	"AUD": true, "CAD": true, "CHF": true, "NZD": true,
}

// currencyLegs splits a 6-letter FX symbol into its base and quote
// currency codes. ok is false for anything that is not a recognized
// 3+3 currency pair (indices, metals, shares, crypto) -- the exposure
// cap does not apply to those.
func currencyLegs(symbol string) (base, quote string, ok bool) {
	if len(symbol) != 6 {
		return "", "", false
	}
	b, q := symbol[:3], symbol[3:]
	if !isoCurrency[b] || !isoCurrency[q] || b == q {
		return "", "", false
	}
	return b, q, true
}

// openSides extracts symbol -> side ("buy"/"sell") from the live open
// trades map, which is all currencyExposureBlockReason needs -- kept
// separate so the cap logic below never has to import the openTrade
// type from execute.go, just a plain map.
func openSides(trades map[string]openTrade) map[string]string {
	sides := make(map[string]string, len(trades))
	for symbol, t := range trades {
		sides[symbol] = t.Side
	}
	return sides
}

// currencyDirectionalRiskR sums directional risk in R per currency
// across every open FX position in `open` (symbol -> "buy"/"sell"),
// counting each open position as 1R long its base currency / 1R short
// its quote currency (or the reverse for a sell). Non-FX symbols are
// skipped since they have no currency legs to attribute risk to.
func currencyDirectionalRiskR(open map[string]string) map[string]float64 {
	directional := map[string]float64{}
	for symbol, side := range open {
		base, quote, ok := currencyLegs(symbol)
		if !ok {
			continue
		}
		sign := 1.0
		if side == "sell" {
			sign = -1.0
		}
		directional[base] += sign
		directional[quote] -= sign
	}
	return directional
}

// currencyExposureBlockReason returns a non-empty reason if adding a
// new `side` ("buy"/"sell") position in `symbol` would push combined
// directional risk in either of its two currency legs beyond
// CurrencyExposureCapR, counting every currently open FX position in
// `open` (symbol -> side). Returns "" (never blocks) for a symbol that
// is not a recognized FX pair.
func currencyExposureBlockReason(symbol, side string, open map[string]string) string {
	base, quote, ok := currencyLegs(symbol)
	if !ok {
		return ""
	}
	directional := currencyDirectionalRiskR(open)
	sign := 1.0
	if side == "sell" {
		sign = -1.0
	}
	directional[base] += sign
	directional[quote] -= sign
	if r := math.Abs(directional[base]); r > CurrencyExposureCapR {
		return fmt.Sprintf("currency exposure cap: %s would reach %.1fR (cap %.1fR)", base, r, CurrencyExposureCapR)
	}
	if r := math.Abs(directional[quote]); r > CurrencyExposureCapR {
		return fmt.Sprintf("currency exposure cap: %s would reach %.1fR (cap %.1fR)", quote, r, CurrencyExposureCapR)
	}
	return ""
}
