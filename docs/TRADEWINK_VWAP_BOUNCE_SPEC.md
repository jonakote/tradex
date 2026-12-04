# Tradewink-inspired VWAP Bounce v0.2.0

Research-only 15-minute FX/crypto adaptation; it is not an exact reproduction of Tradewink's stock setup. Detector: `features.DetectTradewinkVWAPBounce`, adapter: `scan.TradewinkVWAPBounce`, measured by `cmd/stratlab -strategy tradewinkvwapbounce`. The prior `vwap-bounce-0.1.0` detector is unchanged.

## Rules

- EURUSD/GBPUSD VWAP is anchored to 07:00–16:00 `Europe/London`, using IANA timezone conversion (DST-aware); BTCUSD anchors at 00:00–24:00 UTC.
- Admit only complete, gap-free 15m sessions: 36 bars for London FX, 96 for BTC. Reject internal 15m gaps and partial sessions.
- Require three completed closes on the proper side of a strictly rising/falling session VWAP. Pullback bar must touch/approach within 0.3% of VWAP, close on trend side and have lower TickCount than mean TickCount of the three prior trend bars. Following confirmation closes beyond pullback high/low and on trend side of VWAP, with TickCount >=1.5x the previous two-bar mean.
- Signal at confirmation close, then the shared scan MARKET semantics enter at that known close. Stop is one instrument price tick beyond the pullback extreme. Target is the prior 8-bar swing extreme and must offer at least 2R. Absolute time exit is session end. Ambiguous stop/target bars resolve to stop in the shared engine.
- TickCount is a tick-activity proxy, not exchange/share volume. Fixed costs are research assumptions, not per-bar historical bid/ask spreads.

## Explicit omissions / adaptation limits

Stock catalyst, gap/news context, Tradewink AI score, and US cash-hour gates are unavailable for FX/crypto and omitted. This is not exact reproduction of the Tradewink source strategy. No live configuration or process uses this detector; `Validated()` remains false.

## Measurement

Input CSVs are mid OHLC + volume/TickCount. `stratlab` was run separately on 2022–24 and 2025–26. Fixed assumed spreads: EURUSD 3 ticks, GBPUSD 9 ticks, BTCUSD 7400 ticks; slippage 2 ticks per side. These match the existing v0.1 comparable baseline settings and are not historical per-bar spreads. Parent audit session availability: EURUSD 778 complete/3 partial sessions (2022–24), 497/1 (2025–26), plus 1/2 no-bar weekdays; GBPUSD 778/3 and 496/2; BTCUSD 1013 complete/83 partial daily sessions and 691/9. The detector rejects partial/gapped sessions by design.

| Symbol | Period | Trades | Win rate | Expectancy R | Net R | Note |
|---|---:|---:|---:|---:|---:|---|
| EURUSD | 2022–24 | 1 | 0.0% | -1.093 | -1.093 | One losing trade; not measurable |
| EURUSD | 2025–26 | 0 | — | — | — | No qualifying trades; exposed/non-blind |
| GBPUSD | 2022–24 | 0 | — | — | — | No qualifying trades |
| GBPUSD | 2025–26 | 0 | — | — | — | No qualifying trades; exposed/non-blind |
| BTCUSD | 2022–24 | 10 | 0.0% | -8.973 | -89.733 | 9 stop exits, 1 time exit; no targets |
| BTCUSD | 2025–26 | 0 | — | — | — | No qualifying trades; exposed/non-blind |

The runs are not sufficient to measure expectancy or establish an edge. The BTC 2022–24 result is strongly negative after the fixed 7400-tick spread assumption, but only 10 trades were generated; this is not robust evidence. 2025–26 had no trades and was exposed by earlier 2026 work, so it is not blind.
