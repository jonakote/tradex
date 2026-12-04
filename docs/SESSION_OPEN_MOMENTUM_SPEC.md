# Session Open Momentum — research adaptation 0.2.0

## Status

Research-only, unvalidated. This is a mechanical proxy for the public QuantLab Session Open Momentum description, **not a reproduction of QuantLab's EA**.

## Source claim and rule gaps

QuantLab advertises Session Open Momentum on NAS100 M5, describing one daily window at the New York open; its public pages report a 56.5% win rate, PF 1.25, −26.60% max drawdown, 1,828 trades and 4.5 trades/week.[1][5] A second vendor page describes trading the first move after the New York open and reports a 56% win rate for 2019–2026.[2] Those are vendor-reported claims, not independently reproduced results. The public product page gives only a high-level sequence—wait for New York, read direction, use a wide stop, let the move run—while the actual mechanics are gated.[5]

The source does not publicly specify the exact signal window, direction calculation, ATR formula/threshold, stop/target prices, exit timing, broker/feed, or win-rate denominator. An exact-source backtest is therefore not possible from public rules. This document explicitly substitutes for those omissions. Results may only be called *session-open momentum adaptation 0.2.0*. The vendor itself describes its historical output as simulated and warns that it is not indicative of future results.[2]

## Frozen adaptation rules

- Instrument/data: Dukascopy `USATECH.IDX/USD` US 100 Tech Index, M5 bid/ask CFD candles. Signal prices are synthetic midpoint OHLC from timestamp-matched bid and ask, on a derived 0.0005 grid (`USATECHMID`). The underlying Dukascopy quote grid is 0.001. This is not a NASDAQ futures contract and is not assumed to match QuantLab's broker feed. Dukascopy's export offers bid/ask and volume fields.[4]
- Clock: `America/New_York`, DST-aware. Consider only complete cash sessions, requiring all 78 M5 bars from 09:30 through 15:55 ET. If any expected bar is absent or duplicated, remove that entire New York date, including its off-session bars. Half-days fail the full-session rule.
- Required premarket window: 04:00–09:25 ET, all 66 M5 bars contiguous and present. Missing premarket bars reject that date's setup.
- Signal: once per date, after the 09:40–09:45 candle closes. Displacement = that candle's close minus the 09:30 candle's open. Positive means long; negative means short.
- Volatility gate: arithmetic mean of the last 14 M5 true ranges ending on the signal candle, including the opening bars. Require absolute displacement between 0.25 ATR and 2.00 ATR, inclusive. This is an adaptation, not a disclosed QuantLab threshold.
- Stop: low of the first three RTH bars for long; high of those bars for short. Reject invalid geometry and risk below 4× the measured static spread.
- Target: premarket high (04:00–09:25 ET) for long; premarket low for short. Reject if the level is not beyond the entry in the trade direction. It is a previously observed price level, not a stop-multiple target. QuantLab's public page does not disclose this rule.
- Entry: market setup at the 09:45 signal close, matching the shared Tradex engine's fill convention. This is an idealized same-close fill.
- Exit: first stop or target touched; if both are touched in one candle, resolve to the stop. Otherwise close at 16:00 ET. No overnight hold. At most one setup per date.
- Costs: static median RTH opening spread of 1.294 index points (2,588 synthetic ticks at 0.0005) plus assumed 0.5 point slippage per side (1,000 synthetic ticks per side). This is a cost proxy, not per-trade quote replay. Spread varies materially; RTH p95 was 1.539 points.
- Dukascopy volume is retained in CSV but unused by the signal; it is not interpreted as exchange-traded volume.

## Data audit

Raw BID and ASK CSVs contain 336,452 bars each, with exactly matching timestamp keys; first bar 2022-01-02 23:00 UTC, last 2026-12-01 23:55 UTC (2026-12-01 18:55 ET). Both have no duplicates or non-monotonic timestamps; OHLC validity checks found no malformed individual BID/ASK bars and no malformed derived midpoint bars. There is one ASK-below-BID low and one ASK-below-BID close, so not every OHLC side pair is a valid spread observation. Gaps longer than five minutes: 1,297; largest 4,435 minutes. 1,267 NY dates have some RTH bars; 1,216 have all 78 expected bars and 51 are incomplete. Fifteen weekdays have no RTH bars; fourteen are plausible US market holidays, while 2025-01-09 is unresolved. These no-bar dates are not counted as incomplete sessions by the CLI filter because they contain no candles.

RTH open spread across 97,234 observations: median 1.294 points, p90 1.514, p95 1.539, p99 2.914, max 18.917. All-hours median was 3.014, reflecting wider off-session spreads.

A Capital.com US100 bid history was available only as an independent comparison, not an identical instrument/feed. On common timestamps, no OHLC bars matched exactly. Median maximum per-bar OHLC difference was 2.080 points (2024, 68,544 bars), 2.147 (2025, 68,125 bars), and 2.319 (2026, 62,953 bars); extreme differences reached 58.997, 313.311, and 832.175 points, respectively. The discrepancy cause is unresolved, so Dukascopy suitability for QuantLab's NAS100 feed is not validated. Treat any backtest result below as provisional.

Machine-readable audit and exports: `~/.hermes/profiles/cybertrades/cache/scratch/session_open_momentum/validated_v0_1/audit.json` and the CSVs in that directory. The original source-side CSVs are under `.../session_open_momentum/dukascopy/`.

## Measurement contract

Use the shared `cmd/stratlab` / `scan.Backtest` path with identical detector rules and costs for:

- 2022-01-01 through 2024-12-31
- 2025-01-01 through 2026-11-30 ET; exclude the current month (December 2026) as requested. This period is not a blind holdout: later data and vendor summaries were examined during this investigation.

Report actual retained timestamp boundaries, excluded incomplete sessions, trade count, win rate on closed trades after modeled costs, PF/expectancy in R, drawdown, exit reasons and the CLI's chronological halves. A zero-trade period is N/A; fewer than 30 trades in a reported slice is not measurable. The CLI halves split the filtered candle stream by count and rerun independently; they are indicative only and are not an exact calendar partition, warm-started walk-forward, or trades whose counts must sum to the full period.

## Results

Backtests for these frozen rules and the periods above are appended after execution. The strategy remains unvalidated and is not enabled in live configuration.
