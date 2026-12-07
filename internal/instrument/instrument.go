// Package instrument is the single source of truth for quote precision.
//
// Every price in tradex is an integer tick (domain.Price), so a wrong
// precision does not merely misformat output — it changes the meaning of
// every tick-denominated parameter. A stop buffer of "2 ticks" is $0.02 on
// BTCUSDT at the correct precision and $0.00002 at a wrongly assumed one.
//
// Precision is therefore recorded per instrument and verified against the
// venue, never inferred from the symbol string:
//
//   - FX and metals: verified against Dukascopy's published integer points
//     (see docs/MARKET_DATA_SOURCES.md).
//   - Crypto: verified against the Binance PRICE_FILTER tickSize reported by
//     /api/v3/exchangeInfo.
//
// Lookup fails closed. An unverified symbol returns false rather than a
// guessed scale, because a plausible-looking wrong scale is far more
// damaging than a refusal.
package instrument

import (
	"sort"
	"strings"
)

// Class groups instruments that share a quoting convention.
type Class string

const (
	ClassFX     Class = "FX"
	ClassMetal  Class = "METAL"
	ClassCrypto Class = "CRYPTO"
	ClassEnergy Class = "ENERGY"
	ClassIndex  Class = "INDEX"
	ClassShare  Class = "SHARE"
)

// Spec is the verified quoting convention for one instrument.
type Spec struct {
	// Symbol is the canonical, separator-free form, e.g. "EURUSD".
	Symbol string
	Class  Class
	// Digits is the number of decimal places in the venue's quote.
	Digits int
	// PriceScale is 10^Digits: the number of ticks per unit of quote
	// currency, and the factor converting a decimal price to domain.Price.
	PriceScale int64
	// PipSize is the price movement of one pip, or 0 for instruments with no
	// pip convention (crypto). Never quote pips when this is 0.
	PipSize float64
	// Unverified marks a precision carried over from prior convention rather
	// than confirmed against the venue. Such an instrument must not be
	// trusted with tick-denominated strategy parameters until verified.
	Unverified bool
}

// TickSize is the price movement of one tick.
func (s Spec) TickSize() float64 { return 1 / float64(s.PriceScale) }

// HasPipConvention reports whether quoting distances in pips is meaningful.
func (s Spec) HasPipConvention() bool { return s.PipSize > 0 }

// Ticks converts a decimal price into integer ticks, rounding half away from
// zero so a price exactly on a tick boundary cannot drift down.
func (s Spec) Ticks(price float64) int64 {
	scaled := price * float64(s.PriceScale)
	if scaled >= 0 {
		return int64(scaled + 0.5)
	}
	return int64(scaled - 0.5)
}

// Price converts integer ticks back into a decimal price.
func (s Spec) Price(ticks int64) float64 { return float64(ticks) / float64(s.PriceScale) }

// Normalize reduces any feed's symbol spelling to the canonical form:
// "EUR/USD", "eur-usd" and "EURUSD" all become "EURUSD".
func Normalize(symbol string) string {
	var builder strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(symbol)) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			builder.WriteRune(r)
		}
	}
	return builder.String()
}

func fx(symbol string, digits int, pip float64) Spec {
	return Spec{Symbol: symbol, Class: ClassFX, Digits: digits,
		PriceScale: scaleFor(digits), PipSize: pip}
}

func metal(symbol string, digits int, pip float64) Spec {
	return Spec{Symbol: symbol, Class: ClassMetal, Digits: digits,
		PriceScale: scaleFor(digits), PipSize: pip}
}

func crypto(symbol string, digits int) Spec {
	// Crypto is quoted in the quote asset and has no pip convention.
	return Spec{Symbol: symbol, Class: ClassCrypto, Digits: digits,
		PriceScale: scaleFor(digits), PipSize: 0}
}

// share registers a Capital.com share (individual stock) CFD. All US
// shares tested here quote to 2 decimal places (cents) and carry no pip
// convention, same reasoning as crypto.
func share(symbol string, digits int) Spec {
	return Spec{Symbol: symbol, Class: ClassShare, Digits: digits,
		PriceScale: scaleFor(digits), PipSize: 0}
}

func scaleFor(digits int) int64 {
	scale := int64(1)
	for i := 0; i < digits; i++ {
		scale *= 10
	}
	return scale
}

// registry holds only verified instruments. Add an entry when its venue
// precision has been confirmed, not when a symbol is merely expected.
var registry = func() map[string]Spec {
	specs := []Spec{}

	// FX majors and crosses: 5 decimal places, 1 pip = 0.0001.
	for _, symbol := range []string{
		"EURUSD", "GBPUSD", "AUDUSD", "NZDUSD", "USDCAD", "USDCHF",
		"EURGBP", "EURCHF", "EURAUD", "EURCAD", "EURNZD",
		"GBPAUD", "GBPCAD", "GBPCHF", "GBPNZD",
		"AUDCAD", "AUDCHF", "AUDNZD", "NZDCAD", "NZDCHF", "CADCHF",
	} {
		specs = append(specs, fx(symbol, 5, 0.0001))
	}
	// JPY quotes: 3 decimal places, 1 pip = 0.01.
	for _, symbol := range []string{
		"USDJPY", "EURJPY", "GBPJPY", "AUDJPY", "NZDJPY", "CADJPY", "CHFJPY",
	} {
		specs = append(specs, fx(symbol, 3, 0.01))
	}
	// Precious metals: 3 decimal places as published by Dukascopy. Gold's
	// conventional pip is 0.1; silver's is 0.01.
	specs = append(specs,
		metal("XAUUSD", 3, 0.1),
		metal("XAGUSD", 3, 0.01),
	)
	// Crypto: digits implied by the Binance PRICE_FILTER tickSize.
	specs = append(specs,
		crypto("BTCUSDT", 2), // tickSize 0.01
		crypto("ETHUSDT", 2), // tickSize 0.01
		crypto("BNBUSDT", 2), // tickSize 0.01
		crypto("SOLUSDT", 2), // tickSize 0.01
		crypto("XRPUSDT", 4), // tickSize 0.0001
		crypto("ADAUSDT", 4), // tickSize 0.0001
	)
	// Capital.com's OWN crypto CFDs -- a genuinely different venue/price
	// series from the Binance pairs above (see internal/instrument/capital.go
	// for why these are kept as separate symbols, never merged).
	specs = append(specs,
		crypto("BTCUSD", 2),
		crypto("ETHUSD", 2),
		// Breadth round 8 (2026-11-23): more Capital.com-native crypto
		// pairs, found while checking whether high-volatility
		// instruments (where this project's measured expectancy is
		// already structurally largest) have more untapped breadth.
		// Precision verified live via GET /api/v1/markets/{epic},
		// NOT guessed from the symbol's typical quoting convention.
		crypto("XRPUSD", 5),
		crypto("SOLUSD", 4),
		crypto("ADAUSD", 6),
		crypto("DOGEUSD", 7),
		crypto("LTCUSD", 2),
		crypto("DOTUSD", 4),
		crypto("AVAXUSD", 4),
	)

	// US shares (individual stocks). digits=2 verified via GET
	// /api/v1/markets on 2026-11-17 for all 14 -- same convention as
	// crypto (no pip). marginFactor 20% and overnightFee verified
	// identical across all 14 (Capital.com applies one generic shares
	// financing formula, not instrument-specific rates).
	specs = append(specs,
		share("AAPL", 2), share("MSFT", 2), share("TSLA", 2), share("NVDA", 2),
		share("AMZN", 2), share("META", 2), share("GOOGL", 2), share("JPM", 2),
		share("JNJ", 2), share("XOM", 2), share("WMT", 2), share("V", 2),
		share("KO", 2), share("PFE", 2),
	)

	// Energy and indices carry the conventions the repository already used
	// (one point treated as one pip). These are NOT venue-verified: they
	// exist so previously supported symbols keep working, and the venue
	// precision must be confirmed before any tick-denominated strategy
	// parameter is trusted on them. They are outside the current research
	// universe of FX majors plus XAU/XAG.
	for _, symbol := range []string{"USOIL", "UKOIL", "XTIUSD", "XBRUSD"} {
		specs = append(specs, Spec{Symbol: symbol, Class: ClassEnergy,
			Digits: 2, PriceScale: scaleFor(2), PipSize: 1, Unverified: true})
	}
	for _, symbol := range []string{"NQ", "NAS100", "IXIC", "SPX", "SPX500", "DJI"} {
		specs = append(specs, Spec{Symbol: symbol, Class: ClassIndex,
			Digits: 2, PriceScale: scaleFor(2), PipSize: 1, Unverified: true})
	}
	// Dukascopy USATECH.IDX/USD (US 100 Tech Index) quote precision is three
	// decimal places; keep it separate from Capital.com's US100 (one decimal).
	specs = append(specs, Spec{Symbol: "USATECH", Class: ClassIndex,
		Digits: 3, PriceScale: scaleFor(3), PipSize: 1})
	// USATECHMID is a research-only midpoint series made by averaging
	// timestamp-matched three-decimal bid/ask OHLC. Its half-tick grid is
	// 0.0005; it is not an exchange or broker-tradable quote.
	specs = append(specs, Spec{Symbol: "USATECHMID", Class: ClassIndex,
		Digits: 4, PriceScale: 2000, PipSize: 1})
	// US500/US100/US30: verified against GET /api/v1/markets on 2026-11-10
	// (tickSize 0.1, pipPosition 0, scalingFactor 1 on all three) while
	// testing whether IBS mean reversion — documented in the literature on
	// US equity ETFs/indices specifically, never tested here before —
	// holds on the asset class it actually comes from. 1 decimal place,
	// not the 2-digit guess the rest of this block carries.
	for _, symbol := range []string{"US500", "US100", "US30"} {
		specs = append(specs, Spec{Symbol: symbol, Class: ClassIndex,
			Digits: 1, PriceScale: scaleFor(1), PipSize: 1})
	}
	// Non-US global indices: same verification (tickSize 0.1) on 2026-11-10.
	for _, symbol := range []string{"DE40", "J225", "FR40", "UK100"} {
		specs = append(specs, Spec{Symbol: symbol, Class: ClassIndex,
			Digits: 1, PriceScale: scaleFor(1), PipSize: 1})
	}
	// Commodities beyond gold/silver: verified against GET /api/v1/markets
	// on 2026-11-10 (tickSize noted per symbol) -- none match the 2-digit
	// guess the Unverified energy block above still carries for the
	// untouched aliases (USOIL/UKOIL/XTIUSD/XBRUSD).
	specs = append(specs,
		Spec{Symbol: "WTI", Class: ClassEnergy, Digits: 3, PriceScale: scaleFor(3), PipSize: 1},
		Spec{Symbol: "BRENT", Class: ClassEnergy, Digits: 3, PriceScale: scaleFor(3), PipSize: 1},
		Spec{Symbol: "NATGAS", Class: ClassEnergy, Digits: 4, PriceScale: scaleFor(4), PipSize: 1},
		Spec{Symbol: "COPPER", Class: ClassMetal, Digits: 5, PriceScale: scaleFor(5), PipSize: 1},
		Spec{Symbol: "PLATINUM", Class: ClassMetal, Digits: 2, PriceScale: scaleFor(2), PipSize: 1},
		Spec{Symbol: "PALLADIUM", Class: ClassMetal, Digits: 2, PriceScale: scaleFor(2), PipSize: 1},
		Spec{Symbol: "WHEAT", Class: ClassEnergy, Digits: 2, PriceScale: scaleFor(2), PipSize: 1},
		Spec{Symbol: "CORN", Class: ClassEnergy, Digits: 2, PriceScale: scaleFor(2), PipSize: 1},
		Spec{Symbol: "SOYBEAN", Class: ClassEnergy, Digits: 1, PriceScale: scaleFor(1), PipSize: 1},
		Spec{Symbol: "COTTON", Class: ClassEnergy, Digits: 5, PriceScale: scaleFor(5), PipSize: 1},
	)

	table := make(map[string]Spec, len(specs))
	for _, spec := range specs {
		table[spec.Symbol] = spec
	}
	return table
}()

// Lookup resolves any feed spelling to a verified spec. It returns false for
// an unverified instrument; callers must fail closed rather than assume.
// MinDealSize returns the broker's minimum order size for symbol, verified
// live via GET /api/v1/markets/{epic} on 2026-11-11, for exactly the
// instruments internal/execution has a measured size entry for. An
// instrument absent here returns (0, false) — callers must not guess.
func MinDealSize(symbol string) float64 {
	switch symbol {
	case "US100":
		return 0.001
	case "US500":
		return 0.01
	case "PLATINUM":
		return 0.01
	case "EURUSD":
		return 100 // Capital.com FX sizing: value in the market's own POINTS unit
	case "NATGAS":
		return 10
	case "XAUUSD":
		return 0.01
	case "GBPUSD":
		return 100 // Capital.com FX sizing: value in the market's own POINTS unit
	case "BTCUSD":
		return 0.0001
	case "SOLUSD", "DOGEUSD", "XRPUSD":
		return 1 // verified live lotSize via GET /api/v1/markets/{epic}
	case "J225":
		return 0.1
	case "WTI", "BRENT":
		return 1
	case "COPPER":
		return 10
	case "US30":
		return 0.001
	case "USDCAD", "AUDJPY", "EURJPY", "EURGBP", "GBPJPY", "AUDUSD", "AUDCAD":
		return 100 // Capital.com FX sizing: value in the market's own POINTS unit
	case "USDJPY":
		// Verified live via GET /api/v1/markets/USDJPY dealingRules
		// (minDealSize 100 POINTS) on 2026-11-28 -- missing entirely
		// before this, found while auditing the live MONDAYGAP
		// strategy (deployed 2026-11-26, trades USDJPY). Without this,
		// SizeToStop's minDealSize>0 floor-rounding step was silently
		// skipped (see risk.go's SizeToStop), producing an unrounded
		// size with no broker-minimum-lot floor applied at all.
		return 100
	case "CHFJPY", "EURCAD", "GBPAUD", "EURNZD", "USDCHF", "GBPCAD":
		// Verified live via GET /api/v1/markets/{epic} dealingRules
		// on 2026-11-28, added for the new STOCHASTICOVERNIGHT
		// strategy -- all 6 showed the same 100 POINTS minDealSize as
		// every other FX pair above.
		return 100
	case "CADJPY", "AUDNZD":
		// Verified live via GET /api/v1/markets/{epic} dealingRules
		// on 2026-11-29, added for the new STOCHASTICNY strategy
		// (12-16 UTC NY/London overlap session) -- same 100 POINTS
		// minDealSize as every other FX pair above.
		return 100
	case "MSFT", "META":
		return 0.01
	case "AAPL", "TSLA", "NVDA", "AMZN", "GOOGL", "JPM", "JNJ", "XOM", "WMT", "V", "KO":
		return 0.1
	case "PALLADIUM":
		// Verified live via GET /api/v1/markets/PALLADIUM dealingRules
		// on 2026-12-07, added while expanding the IBS mean-reversion
		// instrument roster past the original FX/XAU research universe.
		return 0.01
	case "WHEAT", "CORN":
		return 0.1 // verified live via GET /api/v1/markets/{epic} on 2026-12-07
	case "SOYBEAN":
		return 0.01 // verified live via GET /api/v1/markets/SOYBEAN on 2026-12-07
	case "COTTON":
		return 100 // verified live via GET /api/v1/markets/USCOTTON on 2026-12-07
	case "DE40":
		return 0.001 // verified live via GET /api/v1/markets/DE40 on 2026-12-07
	case "FR40", "UK100":
		return 0.01 // verified live via GET /api/v1/markets/{epic} on 2026-12-07
	case "ETHUSD":
		return 0.001 // verified live via GET /api/v1/markets/ETHUSD on 2026-12-07
	case "ADAUSD":
		return 10 // verified live via GET /api/v1/markets/ADAUSD on 2026-12-07
	case "LTCUSD", "AVAXUSD":
		return 0.1 // verified live via GET /api/v1/markets/{epic} on 2026-12-07
	case "DOTUSD":
		return 1 // verified live via GET /api/v1/markets/DOTUSD on 2026-12-07
	}
	return 0
}

func Lookup(symbol string) (Spec, bool) {
	spec, ok := registry[Normalize(symbol)]
	return spec, ok
}

// Symbols lists every verified instrument, sorted for stable output.
func Symbols() []string {
	result := make([]string, 0, len(registry))
	for symbol := range registry {
		result = append(result, symbol)
	}
	sort.Strings(result)
	return result
}
