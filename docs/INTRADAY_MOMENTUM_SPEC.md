# Last-30-minute intraday momentum -- spec (ClickUp 1an339rm3mv)

Research-only. Not wired into `scan.Detector`; no config, no watchdog
entry. Ad hoc Python backtest at `data/intramom/backtest.py`, per this
project's convention for a one-off strategy probe that is measured
before (if ever) being written into Go.

## Sources

1. Gao, Han, Li, Zhou, "Market Intraday Momentum", SSRN 2440866 (JFE
   2018). Finds the first half-hour return (prior close to 10:00 ET)
   predicts the last half-hour return (15:30-16:00 ET) on SPY/futures.
2. Baltussen, Da, Lammers, Martens, "Hedging Demand and Market
   Intraday Momentum", SSRN 3760365 (JFE 2021). Extends the effect: the
   *rest-of-day* return (open to 15:30 ET) also predicts the last
   30 minutes, across 60+ futures markets.
3. Counter-evidence (the reason this is "a cheap check to confirm or
   refute", not an expected winner): SSRN 7772040 re-tests intraday
   momentum on 19 retail CFDs (2012-2026) and finds spread and slippage
   make it unprofitable at a retail broker, despite it working on the
   underlying futures/ETF.

## Rule tested (exact, no parameter tuning)

At 15:30 America/New_York:

1. `ret = close(15:30 NY) / close(prev session, 16:00 NY) - 1`
2. `side = long if ret > 0 else short`
3. Enter at the 15:30 NY close. Exit at the 16:00 NY close (30 minutes
   later). One trade every trading day -- this is an always-in-the-
   market directional bet on the last half hour, not a
   threshold/breakout signal, so there is no entry filter and no
   stop/target to parametrize.
4. Real spread both legs: buy at ask / sell at bid on entry, the
   opposite on exit (same convention as every other ad hoc backtest in
   this project, e.g. `data/noiseband/backtest.py`).

`tradex` has no resting/stop orders and this rule needs none: both the
entry and exit are scheduled market fills at known wall-clock times, so
there is no fill-timing approximation to flag (unlike, say, the ORB
test in the same ClickUp batch, which needs a stop-order approximation).

### Data and day-validity

- Capital.com 30-minute bid and ask candles, `tradex candles <symbol>
  30m 2024-01-01 2026-12-21 <out.csv> -side=bid|ask`, merged into mid/
  bid/ask by bar open time.
- A day is valid only if its 14:30, 15:00 and 15:30 NY-local bars are
  all present (14:30 is only used for the +/-30m sensitivity check
  below). "Previous session close" is the prior *valid* day's 15:30 NY
  bar close (i.e. the bar spanning 15:30-16:00, so its close is the
  16:00 close) -- matches how the rest of this project treats a CFD
  index's last 30m bar as its daily close, since these instruments
  trade near-continuously and have no single unambiguous midnight
  boundary.
- 2024 = in-sample (Capital.com's intraday history starts 2024-01-01,
  so there is no earlier window to test). 2025-2026-12 = forward.

### Sensitivity (no free parameters to tune)

The published rule fixes every reference point (prior close, 15:30,
16:00) -- there is nothing to grid-search. As the closest analogue to
the project's usual +/-1-parameter-step check, the signal's measurement
point is shifted +/-30 minutes (comparing prior-close-to-15:00 and
prior-close-to-16:00 against the baseline prior-close-to-15:30), with
entry/exit left fixed at 15:30/16:00.

## Result

| Instrument | Period | Trades | Net bps/trade | Gross bps/trade | 2x-cost bps/trade | t-stat (net) | Random-side control (bps/trade) |
|---|---|---:|---:|---:|---:|---:|---:|
| US100 | 2024 | 257 | −3.24 | −2.20 | −4.27 | −1.98 | −1.05 |
| US100 | 2025-26 | 506 | −2.93 | −2.16 | −3.70 | −2.39 | −0.43 |
| US500 | 2024 | 253 | −2.96 | −1.87 | −4.04 | −2.07 | −1.30 |
| US500 | 2025-26 | 503 | −2.88 | −2.24 | −3.52 | −2.99 | +1.69 |
| US30 | 2024 | 257 | −1.51 | −0.91 | −2.11 | −1.27 | −0.82 |
| US30 | 2025-26 | 506 | −1.68 | −1.21 | −2.15 | −2.10 | −0.87 |

+/-30-minute signal-window sensitivity (net, real spread): shifting the
comparison point to 15:00 keeps the sign negative in all 6 combinations
(slightly smaller magnitude on 4/6); shifting it to 16:00 **flips the
sign positive** in 5 of 6 combinations (US100 2024 +3.75bp, US100 fwd
+1.89bp, US500 2024 +3.86bp, US500 fwd +1.15bp, US30 fwd +0.56bp; only
US30 2024 stays positive-but-small at +0.79bp either way). Full
per-parameter numbers are in the backtest's stdout / git history of
this doc's companion PR.

## Verdict: not promotable, confirms the counter-evidence (2026-12-21)

All 6 instrument/period combinations lose money net of spread, and all
6 get worse (more negative) under 2x cost stress -- a clean, consistent
failure, not a borderline one. Critically, this is **not primarily a
cost problem**: the gross (mid-price, no-spread) return is also
negative in 5 of 6 combinations, meaning the signal's direction is more
often wrong than right on raw price alone, before any trading friction.
This corroborates SSRN 7772040's CFD re-test finding directly, rather
than the original futures/ETF papers this rule is adapted from -- the
effect those papers find does not survive the transition to a retail
CFD venue's actual spread and quote behavior.

The +/-30-minute signal-window check is itself informative: flipping
the comparison point from 15:30 to 16:00 flips the sign positive in
5/6 combinations. A rule whose profitability sign depends on which
30-minute marker you sample is evidence of noise around zero, not a
robust directional edge being measured imprecisely.

No code wired into `scan.Detector`, no config, no watchdog entry --
pure ad hoc Python research script
(`data/intramom/backtest.py`), per this project's convention for a
result that doesn't clear the promotion bar.
