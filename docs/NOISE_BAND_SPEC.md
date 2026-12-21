# Noise-Band Intraday Momentum Specification

**Version:** `noise-band-research-0.1.0`
**Status:** Research-only, unvalidated; not enabled in live configuration.
ClickUp: `1an339rm3mu`.

## Source

- Zarattini, Aziz & Barbon, "Beat the Market: An Effective Intraday
  Momentum Strategy for S&P500 ETF (SPY)" (SSRN 4824172, first version
  2024-05-10, this version 2025-09-22). PDF:
  https://concretumgroup.com/wp-content/uploads/2026/02/Beat-the-Market.pdf
- Independent replication, weaker after publication: SSRN 7323419 (cited
  by the ClickUp task; not independently re-read for this test — the
  original paper and the NQ-specific adaptation below are the frozen
  rule sources).
- Executable Nasdaq-futures adaptation: Chuk, "Noise-band Intraday
  Momentum in Nasdaq-100 Futures" (SSRN 7609644, 2026-10-01). Abstract:
  +$10.26/day net on 1 MNQ, 2020–Jul 2026, positive in all 7 calendar
  years, one of two survivors among 144 preregistered tests, all
  intervals in-sample, no live contract traded.
- The exact executable rule (checks, boundaries, stop/target formula)
  was taken from the public restatement at
  https://orderblock.net/nq ("The rules in six lines"), which documents
  the same NQ adaptation with concrete numeric parameters not fully
  spelled out in the SSRN abstract alone. The SPY paper (above) supplies
  the underlying Noise Area definition and the VWAP-trailing-stop
  motivation.

## Frozen rules as implemented

1. **Session:** 09:30–16:00 `America/New_York`. Twelve checks/day: the
   30-minute bar closes at 10:00, 10:30, …, 15:30 NY.
2. **Noise `sigma` for a check time** = mean, over the previous 14
   trading days, of `abs(mid_close_at_that_check_time / day_open - 1)`.
3. `UpperBound = max(Open, PrevClose) * (1 + sigma)`
   `LowerBound = min(Open, PrevClose) * (1 - sigma)`
   (`PrevClose` = previous day's 16:00 close, per the SPY paper's gap
   adjustment.)
4. A check bar closing above `UpperBound` is a long signal; below
   `LowerBound` is a short signal.
5. **Stop** = `0.24 * sigma` beyond the *current* check's line (trails
   forward as the lines step every 30 minutes), capped at a published
   hard maximum of 58.5 index points — applied to US100 only; there is
   no published S&P-scale equivalent for US500 and none is improvised
   here. **Target** = `1.5 * sigma` from entry (built-in reward:risk
   ≈ 6.25:1, far above the project's 1:2 structural floor).
6. Stops and targets are evaluated only at the next semi-hourly checks,
   never intrabar — matches the SPY paper's explicit "stop losses can
   also be triggered only on semi-hourly intervals."
7. Flat at 16:00 NY. No new entries after 4 losing trades the same day.
   After a stop, flat until the next check (no same-bar re-entry).

### Deliberate tradex adaptations (deviations from the published spec)

- **Fill timing:** the published rule enters at the *next* bar's open
  after the signal bar's close. tradex places market orders at the
  confirming bar's close (every `scan.Detector` in this codebase works
  this way — "signal knowable only at the confirming bar's close"), so
  this test fills at the **same bar's close** instead. This is the
  identical, already-documented adaptation used for the @tylerg CRT
  test in this file; it is more conservative in some sessions and less
  in others, not uniformly biased either way.
- **Signal vs. fill price side:** signals (boundary crosses, sigma) are
  computed on **mid** prices; fills use the correct side of the book
  (buy at ask, sell at bid) — the project's standard convention for
  cost-aware ad hoc backtests.
- **58.5-point stop cap** is NQ/US100-scale only; not applied to US500
  (no published equivalent exists for the S&P scale).

## Data

Capital.com's own venue, real bid/ask, 30-minute bars (sufficient
resolution: all decision points fall exactly on 30-minute boundaries,
so finer bars add nothing — the SPY paper itself restricts trading
decisions to the same semi-hourly grid):

- US100 2024-01-01..2025-01-01 and 2025-01-01..2026-12-21 (bid+ask)
- US500 2024-01-01..2025-01-01 and 2025-01-01..2026-12-21 (bid+ask)
- Capital.com has no intraday history before 2024, so 2024 is the
  earliest in-sample period available on this venue; 2025-2026-12-21 is
  reported as the forward period.
- Measured average spread: US100 1.02bp (2024) / 0.77bp (2025-26);
  US500 1.22bp (2024) / 0.79bp (2025-26).

**Dukascopy 2022-23 extension — attempted, not completed.** Per the
task's own anticipation, `USATECHIDXUSD`/`USA500IDXUSD` M1 data is
published by Dukascopy (confirmed via a direct probe: both symbols
return HTTP 200 with real index-level data at a 1000x price scale,
sanity-checked against known 2022-05 NASDAQ-100/S&P 500 levels) but is
**not** registered in this project's `internal/feed/dukascopy`
allowlist (only FX majors/crosses + XAU/XAG are verified there). A
standalone, non-merged probe script
(`scripts/research_duka_idx.go`, excluded from the build via
`//go:build ignore`, reusing only `internal/encoding/lzma` directly —
does not touch the production instrument/dukascopy registries) fetches
and decodes day-by-day M1 bars. Running it sequentially for
2022-01-01..2024-01-01 took longer than this session's time budget
(after ~9 minutes it had covered only ~26 of 730 calendar days per
symbol, with at least one `exhausted retries` day already hit) — this
matches the task's own warning that the feed "rate-limits with HTTP 503
if fetched in parallel" and confirms it is also slow even run strictly
sequentially. The probe script is left in the repo for a future session
with a larger time budget (e.g. a multi-hour background job) to finish;
it was not run to completion and no 2022-23 results are reported here.
Only bid-side data would be available from it in any case (no ask
series was fetched), so even a completed run would need an assumed
spread for cost, not a real one — a further reason the Capital.com
2024+ result is treated as the primary evidence here.

## Methodology

`data/noiseband/backtest.py` (pure-stdlib Python, ad hoc, not merged
into the Go codebase — consistent with this project's convention for
one-off strategy probes before any `scan.Detector` is written). For
each instrument and period: builds the day index, requires 14 prior
trading days as burn-in (first ~3 weeks of 2024 produce no signals),
and reports:
- **NET** (real bid/ask spread charged at entry and exit),
- **GROSS** (mid-price fills, isolating the raw directional signal from
  cost),
- **NET 2x-spread-stress** (spread widened 2x around mid at both legs),
- **RANDOM-SIDE control**: same N, same check-time entries, same
  sigma-derived stop/target distances, but the trade's side is a coin
  flip instead of the actual boundary-cross direction — isolates
  whether the directional pick itself carries information beyond the
  built-in ~6.25:1 reward:risk structure.
- **Parameter sensitivity**: stop multiplier {0.20, 0.24, 0.28} ×
  target multiplier {1.25, 1.5, 1.75}, and lookback {13, 14, 15} days.

All results are in R (PnL ÷ each trade's own initial stop distance).

## Results

| Instrument | Period | Trades | Win% | Net R (real spread) | Gross R | 2x-spread R | Random-side R (same N) |
|---|---|---:|---:|---:|---:|---:|---:|
| US100 | 2024 (in-sample) | 191 | 46.6% | **+42.21** (+0.221/trade) | +62.49 | +21.92 | **+50.37** (+0.189/trade) |
| US100 | 2025–2026-12 (forward) | 352 | 45.2% | **+76.40** (+0.217/trade) | +99.89 | +52.92 | +22.29 (+0.044/trade) |
| US500 | 2024 (in-sample) | 204 | 45.1% | +34.60 (+0.170/trade) | +73.88 | **−4.68** | −140.51 |
| US500 | 2025–2026-12 (forward) | 373 | 43.7% | **−29.54** (−0.079/trade) | +0.26 | −59.33 | −155.29 |

- Both US100 halves clear ≥30 trades/half, structural RR (6.25:1, far
  above the 1:2 floor), and net-positive-R on real-cost data.
- **US100 fails the random-side control in the in-sample half**: the
  2024 random-direction control (+50.37R) beats the real directional
  signal (+42.21R) on the identical entry opportunities, stop/target
  mechanics and sample size. Per this project's standing random-entry
  test, that means the 2024 half's profit is not distinguishable from
  "the asymmetric 1.5σ-target/0.24σ-stop payoff structure is profitable
  regardless of direction" — not evidence of real momentum. The forward
  half does beat its control (+76.40R vs +22.29R), so the two halves
  disagree on whether the directional signal itself adds value — the
  same "not robust" pattern already documented repeatedly elsewhere in
  this file (StructureTrend, ICT, the @tylerg CRT test, SessionBreakout).
- **US500 fails outright**: the forward half is net-negative on real
  spread (−29.54R), and the in-sample half, while nominally net-positive
  on real spread, flips negative under 2x cost stress (−4.68R) and loses
  decisively to its own random-side control (−140.51R, i.e. random was
  far *less* bad than the real signal — the real direction was actively
  wrong on this instrument/period more than chance would be). No
  parameter-sensitivity cell for US500 forward is positive (see
  `data/noiseband/run1.log`); every stop/target/lookback combination
  stays negative.
- Parameter sensitivity (US100, both periods): all 14 neighboring cells
  (stop × target grid, lookback ±1) stay net-positive — a genuine broad
  plateau, not a single-point optimum. This is the one part of the
  result that *is* robust; it just doesn't rescue the random-control and
  cross-instrument failures above.

## Verdict: **not promotable, on this measurement.**

The project's own bar (both halves robust, net of realistic cost, beats
a same-N random-entry control, consistent across the instruments tested)
is not cleared:
- US500 fails on both halves and fails cost stress — a clean reject.
- US100's full-sample net-R looks attractive on its own
  (+42.21R/+76.40R), but the random-side control shows the in-sample
  half's profit is not attributable to the directional signal, only to
  the favorable payoff geometry — exactly the distinction this project's
  own random-entry-control rule exists to catch. The forward half's
  result does look more like real signal, but one half confirming and
  one half failing the control is not sufficient to promote, per the
  same both-halves standard used everywhere else in this document.

This does **not** contradict the source papers' own published results —
SSRN 7609644 measures NQ futures tick-level fills with 5-minute checks
and a VWAP-aware trailing stop refinement the orderblock.net restatement
simplifies away; this test uses Capital.com's own CFD feed, 30-minute
decision granularity (sufficient for the semi-hourly decision grid, per
the rules above), and the project's fill-at-close adaptation. The
degradation the SSRN abstract itself reports going from the published
SPY/NQ academic spec to an executable one is consistent with what is
found here going from NQ-futures to a Capital.com US100/US500 CFD
adaptation a second time.

## Follow-up left in backlog

See ClickUp backlog task (opened alongside this result): finish the
Dukascopy 2022-23 extension as a multi-hour background job (the probe
script above already proves the data is fetchable) before concluding
anything about the pre-2024 period, since the in-sample/forward
disagreement on US100 makes an independent third period relevant to
check IF this strategy is revisited later with a different fill/stop
refinement (e.g. the original paper's VWAP-based trailing stop, not yet
tried here).
