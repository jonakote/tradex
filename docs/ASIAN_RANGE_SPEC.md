# Asian Range Breakout v0.1.0 (research-only)

**Status:** UNVALIDATED. This is an H1 XAUUSD proxy, not a live strategy.

## Motivation and evidence limits

The candidate was selected from a YouTube walkthrough that formalizes an Asian-range breakout: close outside the range during New York-local 02:00–05:00, entry at the close, midpoint stop, and a one-range measured-move target. The video reports +18.9R over 253 hourly trades. It reports 2024 −3.8R, 2025 +1.9R (with the cumulative result still below zero through 2025), a 15.2R peak-to-trough drawdown, and says the gains came in 2026. It explicitly cautions against trusting the unfiltered rule.[1] The normal-range filter (25–45% of ADR14) is the hypothesis being independently measured here, not a proven improvement.

A separate high-sample gold report tests a different Asian breakout (00:00–08:00 UTC box, stop orders, opposite-side stop, 2R target, 4h time limit) and reports only +0.02R/trade after costs, with 0.00R in 2021–24 and +0.07R in 2025–26. This is not the same rule, but it is a warning that the broad concept may be near break-even.[3]

TikTok review could not be verified from an accessible post, so it did not supply performance evidence. A separate MQL5 London-breakout report describes different OCO, opposite-side-stop, 2.5R rules and self-reports 715 trades with PF 1.38 plus 2026 holdout PF 1.61 over 157 trades; it does not validate this detector.[2]

## Frozen H1 proxy rules

- Instrument/timeframe: XAUUSD H1 only; New York time is `America/New_York` (DST-aware).
- Asian range: high/low of hourly bars opened from 19:00 on the previous New York date through 01:00 on the current date (half-open interval `[19:00, 02:00)`).
- ADR filter: calculate each prior New York date's high-low from completed hourly bars; keep dates with at least 18 H1 bars; ADR is the mean of the 14 most recent qualifying dates. Reject unless Asian-range width is 25%–45% of ADR14.
- Trigger: the first H1 candle opened 02:00–04:59 NY whose close is strictly outside the range. A wick alone does not count. One attempt per New York date.
- Entry: signal candle close (the shared scan engine's MARKET fill semantics).
- Stop: range midpoint. Target: one Asian-range width beyond the broken edge.
- Time exit: close at the first H1 bar closing at or after 12:00 NY if stop/target has not already been touched. Stop takes precedence on a bar that also touches the target, following the shared engine's conservative ambiguity rule.
- No filters beyond the frozen size band. No parameter selection on the reported holdout.

## Measurement contract

The local `data/XAUUSD_h1.csv` contains 49,859 H1 bars from 2018-06-01 through 2026-10-30. No local XAUUSD 15m file was found, so this does not reproduce the video's preferred 15m trigger. The CSV has no historical bid/ask spread. Measure with the shared `cmd/stratlab` / `scan.Backtest` path, registry precision (XAUUSD has three decimals), a declared static cost assumption, chronological halves, and higher-cost sensitivity. Treat any positive result as unconfirmed until it survives out-of-sample/forward validation and realistic variable spreads/slippage.

The first shared-engine measurement of this frozen H1 proxy produced **627
trades at −0.157R/trade** after the 0.70 price-unit round-trip cost. The two
chronological halves were −0.233R and −0.081R. It recorded 305 stop exits,
276 target exits, 46 time exits, 6 ambiguous stop-first bars, and 115.3R maximum
drawdown. The cost sensitivities were −0.256R and −0.356R at 1.20 and
1.70 price-unit round trips. The two CLI half-runs are independent cold-start
slices: their counts do not sum to the full-sample count because lookback and
split-boundary trades are omitted. Both half expectancies are negative, but
these split metrics should be treated as indicative rather than perfectly
partitioned. This version is negative; reject it. No live configuration or
execution support is enabled.

Baseline command after integration:

```bash
go run ./cmd/stratlab -strategy asianrange -symbol XAUUSD -candles data/XAUUSD_h1.csv -tf 1h -spread-ticks 500 -slippage-ticks 100
```

This models 0.50 price units of spread plus 0.10 per side slippage (0.70 round trip); it is an assumption, not measured historical spread. No live config or execution support is enabled by this spec.

## Sources

[1] https://www.youtube.com/watch?v=OCNj3jRoogM — Asian Range Breakout Strategy: Don’t Trade Gold Without This Setup
[2] https://www.mql5.com/en/blogs/post/777540 — London Breakout on Gold: 3.7 Years of Backtests
[3] https://wicko.ai/strategies/asian-range-breakout — Asian range breakout, gold 2021–2026
