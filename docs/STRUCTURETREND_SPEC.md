# Structure break + trend — `structuretrend-0.1.0`

Status: **remeasured 2026-12-04, negative/unmeasurable across the board. Does NOT clear the promotion bar. Must not be promoted.** (The original 2026-11-10 table did not reproduce against the fixtures in the repo today — see "Reproducibility failure" below.)

Detector: `internal/features/structuretrend.go`
Migrated from: `internal/signal/engine.go`'s original ad hoc, never-measured
`evaluateSignal` ("Structure Break + Trend")
Harness: `cmd/stratlab`
Live path: `cmd/tradex/watch.go` (monitor only, no order authority)

## What it claims

A deterministic, stateless port of the live monitor's original idea: a
structure break (close beyond the last confirmed swing extreme) that aligns
with the prevailing swing-high/swing-low trend is a continuation signal.

1. **Swings, trend and structure are recomputed fresh from the window every
   call** — a brand-new `features.NewSwingDetector` and
   `features.StructureDetector` fed the entire window, bar by bar. No
   cross-call state, matching `Continuation`'s pattern.
2. **A break goes stale.** The live engine required the break to be known
   within the last 2 bars; this is kept but made configurable
   (`MaxBreakAgeBars`).
3. **Entry is a market fill at the last candle's close**, matching the live
   engine (no resting limit for this strategy).
4. **Stop is the 10-bar recent extreme plus a tick buffer** — ported from
   the live engine's `findRecentLow`/`findRecentHigh`, with a buffer the
   live engine never had.
5. **Target is a stop-multiple** (entry +/- risk × reward:risk), kept for
   parity with the live engine's `scaleRiskTicks`, per the migration's
   explicit allowance (a traded-extreme target was not substituted).
6. **Risk is floored at a multiple of the measured spread** (default 4x),
   which `Continuation` has and the live engine never did — a real missing
   cost control added here, not a tuned result.

## A real defect this migration found and fixed before measuring

The stop-multiple target construction can project a target at or below
zero during an extreme move (BTCUSDT's March 2020 crash: entry ~$4,800,
stop-multiple target computed below $0). A price that can never trade is
not an ambiguous setup, it is an impossible one. `DetectStructureTrend` now
rejects `Stop <= 0` or `Target <= 0` before returning a setup. This was
found and fixed BEFORE any measurement run was recorded, not discovered by
sweeping for a better number.

## Determinism rules the harness encodes

- A setup is knowable only at its confirming bar's close (`DetectedAt`).
- Costs are charged on every closed trade: spread once, slippage on entry
  and exit. Results are in R.
- One position at a time.
- `StructureTrend` entries are MARKET, so there is no unfilled-limit rate to
  report — every armed setup fills.

## Measured evidence — REMEASURED 2026-12-04 (original table below was not reproducible)

CSV fixtures in `data/*.csv` (`open_time_ms,open,high,low,close,volume`).
FX costs: 7-tick spread + 2-tick slippage each side (matching
`CONTINUATION_SPEC.md`). XAUUSD: 500-tick spread + 100-tick slippage
(Dukascopy-scale points, matching `CONTINUATION_SPEC.md`). Crypto: no fixed
tick spread is representative of a percentage taker fee, so the spread was
set to a round-trip-equivalent of ~0.2% of the sample's median close,
expressed in that instrument's ticks — BTCUSDT 7760 ticks (median
~$38,797, tick 0.01), ETHUSDT 380 ticks (median ~$1,903.78, tick 0.01); the
2026-12-04 remeasurement recomputed both medians against the current CSVs
and got the same values, so crypto costs are unchanged. Default
`-slippage-ticks 2` was left at `cmd/stratlab`'s default; the config in
`DefaultStructureTrendConfig()` is unchanged since the original 2026-11-10
measurement (confirmed by diff against commit `035e5a5`).

**Reproducibility failure found before this remeasurement**: checking out
commit `035e5a5` (where the table below was originally published) and
re-running it against the CSV fixtures present today produced trade counts
3-5x lower than the published table on every single cell (e.g. EURUSD 1h:
296 trades vs. the claimed 1012; BTCUSDT 4h: 53 trades vs. the claimed 286),
with at least one verdict flip (EURUSD 1h negative → positive). The
detector/config code is byte-identical at that commit, and the crypto
median-close checks above show the price series itself hasn't moved — so the
discrepancy lives in the CSV fixtures (row count/continuity), not in logic
or genuine price history. The data files are gitignored, so the exact
historical content used for the original run cannot be recovered or
diffed. **The original table immediately below is retracted as unverifiable
and replaced with the table following it, measured fresh against the data
in the repo today.**

### Original table (2026-11-10) — retracted, does not reproduce

| Instrument | TF | Trades | Full | First half | Second half | Win% | Max DD | Verdict |
| ---------- | -- | ------ | -------- | ---------- | ----------- | ---- | ------ | ------- |
| EURUSD     | 1h | 1012   | −0.059 R | −0.088 R   | −0.035 R    | 37.4 | 67.0 R  | negative |
| GBPUSD     | 1h | 1063   | −0.077 R | −0.054 R   | −0.097 R    | 36.9 | 85.5 R  | negative |
| AUDUSD     | 1h | 1033   | −0.100 R | −0.094 R   | −0.106 R    | 37.7 | 106.2 R | negative |
| XAUUSD     | 1h | 1009   | +0.024 R | −0.028 R   | +0.070 R    | 42.0 | 43.8 R  | not robust (sign flips) |
| BTCUSDT    | 1h | 1014   | −0.081 R | −0.123 R   | −0.051 R    | 37.7 | 104.4 R | negative |
| ETHUSDT    | 1h | 1038   | −0.038 R | −0.031 R   | −0.042 R    | 39.8 | 64.1 R  | negative |
| EURUSD     | 4h | 339    | +0.024 R | −0.039 R   | +0.093 R    | 40.7 | 24.9 R  | not robust (sign flips) |
| XAUUSD     | 4h | 310    | +0.018 R | −0.007 R   | +0.017 R    | 40.0 | 20.4 R  | not robust (sign flips) |
| BTCUSDT    | 4h | 286    | +0.143 R | +0.114 R   | +0.169 R    | 48.6 | 9.9 R   | **both halves positive** |
| ETHUSDT    | 4h | 293    | +0.021 R | +0.027 R   | +0.023 R    | 39.6 | 16.6 R  | **both halves positive** |
| EURUSD     | 1d | 63     | −0.113 R | −0.129 R   | −0.058 R    | 33.3 | 10.1 R  | negative |
| XAUUSD     | 1d | 74     | +0.173 R | +0.288 R   | +0.083 R    | 41.9 | 11.3 R  | **both halves positive** |
| BTCUSDT    | 1d | 58     | +0.353 R | +0.454 R   | +0.272 R    | 55.2 | 4.3 R   | **both halves positive** |
| ETHUSDT    | 1d | 57     | +0.553 R | +0.538 R   | +0.534 R    | 59.6 | 3.8 R   | **both halves positive** |

### Remeasured table (2026-12-04) — current, reproducible against today's `data/*.csv`

| Instrument | TF | Trades | Full | First half | Second half | Win% | Max DD | Verdict |
| ---------- | -- | ------ | -------- | ---------- | ----------- | ---- | ------ | ------- |
| EURUSD     | 1h | 296    | +0.177 R | +0.068 R   | +0.269 R    | 29.7 | 28.3 R  | **both halves positive** |
| GBPUSD     | 1h | 348    | −0.095 R | −0.021 R   | −0.168 R    | 22.4 | 63.2 R  | negative |
| AUDUSD     | 1h | 262    | +0.011 R | −0.168 R   | +0.180 R    | 24.8 | 33.1 R  | not robust (sign flips) |
| XAUUSD     | 1h | 237    | −0.190 R | −0.235 R   | −0.157 R    | 24.5 | 47.7 R  | negative |
| BTCUSDT    | 1h | 200    | −0.109 R | −0.277 R   | −0.035 R    | 28.0 | 35.7 R  | negative |
| ETHUSDT    | 1h | 220    | +0.002 R | +0.276 R   | −0.137 R    | 32.3 | 32.5 R  | not robust (sign flips) |
| EURUSD     | 4h | 78     | +0.018 R | −0.050 R   | +0.102 R    | 28.2 | 7.9 R   | not robust (sign flips) |
| XAUUSD     | 4h | 63     | −0.353 R | −0.490 R   | −0.313 R    | 20.6 | 29.7 R  | negative |
| BTCUSDT    | 4h | 53     | −0.218 R | −0.423 R   | −0.121 R    | 26.4 | 23.2 R  | negative |
| ETHUSDT    | 4h | 55     | −0.303 R | −1.037 R   | −0.029 R    | 16.4 | 30.3 R  | negative |
| EURUSD     | 1d | 15     | −0.697 R | −0.294 R   | −1.050 R    | 6.7  | 12.5 R  | not measurable (<30 trades) |
| XAUUSD     | 1d | 19     | +0.298 R | −0.502 R   | +0.764 R    | 31.6 | 8.9 R   | not measurable (<30 trades) |
| BTCUSDT    | 1d | 16     | +0.061 R | +0.521 R   | −0.149 R    | 37.5 | 3.7 R   | not measurable (<30 trades) |
| ETHUSDT    | 1d | 9      | +0.906 R | +0.299 R   | +1.366 R    | 55.6 | 2.3 R   | not measurable (<30 trades) |

Produced with, e.g.:
`go run ./cmd/stratlab -strategy structuretrend -symbol EURUSD -candles data/EURUSD_h1.csv -tf 1h -spread-ticks 7 -slippage-ticks 2`
(file/flag pattern repeated per row above; XAUUSD uses `-spread-ticks 500
-slippage-ticks 100`, BTCUSDT `-spread-ticks 7760`, ETHUSDT
`-spread-ticks 380`).

## Verdict (superseded by the 2026-12-04 remeasurement)

The verdict below described the 2026-11-10 table, which has since been
retracted as unreproducible (see the "Reproducibility failure" note above).
It is kept for history; the current verdict follows it.

**Lead with the number: 1h is negative on every instrument tested (EURUSD
−0.059 R, GBPUSD −0.077 R, AUDUSD −0.100 R, BTCUSDT −0.081 R, ETHUSDT
−0.038 R, ≥1000 trades each), and daily EURUSD is also negative
(−0.113 R, 63 trades). XAUUSD 1h and both FX pairs' 4h results flip sign
between halves — variance, not an edge, exactly the CRT/continuation
lesson.**

Four cells DO clear "positive in both halves" on this sample: BTCUSDT 4h
(+0.114 R / +0.169 R, 286 trades), ETHUSDT 4h (+0.027 R / +0.023 R, 293
trades), XAUUSD 1d (+0.288 R / +0.083 R, 74 trades) and BTCUSDT/ETHUSDT 1d
(+0.454/+0.272 R and +0.538/+0.534 R, 58 and 57 trades). [Retracted: none
of these counts reproduce against the CSV fixtures now in the repo.]

### Current verdict (2026-12-04 remeasurement)

The remeasured table shows a different, and overall weaker, picture:

- **1h**: only EURUSD is positive in both halves (+0.068 R / +0.269 R, 296
  trades). GBPUSD, XAUUSD and BTCUSDT 1h are negative. AUDUSD and ETHUSDT
  1h flip sign between halves (not robust). That is **one** instrument
  clearing "both halves positive," not the "≥2 instruments at ≥30 trades"
  the promotion skill requires — EURUSD alone does not clear the bar.
- **4h**: every instrument is negative (XAUUSD, BTCUSDT, ETHUSDT) or flips
  sign (EURUSD). None of the four 4h "positive" cells from the retracted
  table survive remeasurement; the BTCUSDT/ETHUSDT 4h cells that were
  claimed as "both halves positive" are now both clearly negative
  (−0.218 R / −0.303 R).
- **1d**: every instrument has fewer than 30 trades (9-19), so none of the
  four daily cells are statistically measurable, in either direction. The
  prior claim of "both halves positive" on XAUUSD/BTCUSDT/ETHUSDT 1d was
  never a credible sample size and still isn't.

**Verdict: does not clear the promotion bar — more decisively than before.**
Not one cell today meets "both halves positive on ≥2 instruments at ≥30
trades net of cost." `Validated()` remains hardcoded `false`. The detector
and its live monitor-only wiring stay as documentation/paper-trail code;
nothing here changes what is enabled in any live execute config (StructureTrend
was never enabled live).

## Open questions, in the order worth testing

1. **Find out why the CSV fixtures no longer reproduce the 2026-11-10 trade
   counts** (3-5x fewer trades on every cell at the identical commit/config).
   Likely candidates: a fixture refresh that deduplicated or gap-filled bars,
   or the original run having used different/larger files that were since
   overwritten. Until this is understood, treat ANY backtest number recorded
   before 2026-12-04 against these fixtures as unverified, not just this
   detector's.
2. **Add a percentage-fee cost model for crypto to `cmd/stratlab`** before
   trusting any crypto cell on this detector — the fixed-tick cost
   approximation is the same defect `CONTINUATION_SPEC.md` already caught
   once. Moot for promotion right now since every crypto cell is negative or
   unmeasurable, but still needed before re-testing crypto at all.
3. **A genuine post-measurement holdout is not yet meaningful here** — there
   is currently no cell that clears the in-sample promotion bar to hold out
   against. If investigation of (1) changes the in-sample picture again,
   re-run a true forward holdout (new bars arriving after this remeasurement
   freeze) before considering promotion, not another mid-sample split.
4. **1h FX is not uniformly negative under the new numbers** (EURUSD flips
   positive) — unlike the 2026-11-10 table, this is no longer "settled."
   Any future FX re-sweep should account for this.
