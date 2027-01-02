# Trendline break / bounce — `trendline-break-bounce-0.1.0`

`spec: trendline-break-bounce-0.1.0` · ClickUp 1an339rmnfh

**Status: REJECTED. Does not clear the backtest promotion bar on any
instrument/timeframe/mode combination tested. No detector change is wired
into `tradex watch`/`tradex execute`; this is a research-only measurement.**

## Motivation

The only trendline-adjacent work in tradex before this task was the triangle
detector (`internal/features/triangle.go` + `trianglebreakout.go`), which
fits two boundary lines and produced 0-2 armed setups across 14
instrument/timeframe cells — unmeasurable
(`docs/TRIANGLEBREAKOUT_SPEC.md`). A single trendline (one line, not two) had
never been tested on its own. This task builds that as a separate,
deterministic detector and measures it to the project's full promotion bar,
independent of the triangle code (reusing only the swing detector
underneath both).

## Rule definition

`internal/features/trendline.go` — `DetectTrendline`: fits a line through the
most recent `MinTouches` (N, default 3) confirmed swing lows (support, an
uptrend line) or swing highs (resistance, a downtrend line), reusing the
existing `features.NewSwingDetector`/`Swing` type unchanged. Requirements,
all checked before any geometry is trusted:

1. every touch within `ToleranceTicks` of the fitted line (same tolerance
   test as `triangle.go`'s `fitsLine`);
2. the line's slope has the expected sign (support rises, resistance falls —
   a flat or wrong-signed fit is rejected, not reinterpreted);
3. the pivot-index span from the first to the last touch is `<= MaxAgeBars`
   (the task's "maximum age" validity rule);
4. `Trendline.ValidBetweenTouches` enforces the task's "no close beyond it
   between touches" rule: no candle closed past the line (by more than
   `ToleranceTicks`) on the invalidating side between the first and last
   touch.

`internal/features/trendlinebreakbounce.go` — `DetectTrendlineBreakBounce`
wraps the line with the two **separately predeclared, independently
measured** rules the task asked for; a detector instance tests exactly one,
never a blend:

- **BREAK** (`TrendlineModeBreak`): a confirmed close through the line —
  below a support line (sell) or above a resistance line (buy) — entering at
  the confirming close. A "genuinely new" check (same pattern as
  `TriangleBreakout`'s `triangleSignaled` recomputed statelessly) rejects a
  break already true on the prior bar, so a real break does not re-signal
  every subsequent bar.
- **BOUNCE** (`TrendlineModeBounce`): a third-or-later touch that holds — the
  bar's wick reaches the line (within tolerance) but the close rejects away
  from it in the trend's own direction — entering at the rejection close.

Stops/targets follow the suite's existing convention (same construction as
`TriangleBreakout`): entry at the confirming close; stop at the worse of a
10-bar recent extreme and the touched/broken line (bounce only); target at a
structural `MinRewardRiskBps` multiple of risk (default 20000 = 1:2,
matching the task's "1:2 RR where it applies"); risk floored at
`MinStopSpreadMultiple`× the measured spread (default 4×, matching
Continuation/TriangleBreakout's cost floor). Both a candidate support line
and a candidate resistance line are checked every bar; if both would fire on
the same bar the setup is ambiguous and rejected rather than guessed.

Swings are recomputed fresh from the trailing window every call (no
cross-call state), the same explicit design TriangleBreakout uses.

Wired in as two separate `scan.Detector`s (`internal/strategy/scan/detectors.go`):
`TrendlineBreak` and `TrendlineBounce`, both `Validated() == false`, and two
new `cmd/stratlab -strategy` options: `trendlinebreak`, `trendlinebounce`
(plus `-trendline-tolerance-ticks`/`-trendline-min-touches` flags for the
robustness sweep below).

## Scope and data

- **Instruments**: EURUSD, GBPUSD, USDJPY, AUDUSD (FX majors), EURJPY,
  GBPJPY (FX crosses), XAUUSD, US100.
- **Timeframes**: 1h and 15m only, per Joshua's 2026-12-28 instruction (no
  4h or daily).
- **1h data**: Dukascopy (`cmd/dukafetch`, mid side) 2022-01-01..2024-01-01
  for the 7 FX/XAU instruments, stitched with Capital.com
  (`tradex candles`) 2024-01-01..2026-12-28, split into a genuine
  **BUILD (2022-24)** and **FORWARD (2025-26)** file per instrument (2024
  itself is a deliberate embargo gap between the two, consistent with this
  project's purging/embargo convention in `docs/TRADING_BOT_PLAN.md` §7.2).
- **US100 1h**: Dukascopy does not publish this symbol at all in this
  project's registry (`dukafetch -list` has no US100/USATECHIDXUSD entry —
  not merely the previously-reported rate limit, the symbol itself isn't
  wired up here). Per the task's explicit fallback, **US100 is reported on
  Capital.com 2024-2026 data only**, split in half by `stratlab`'s own
  chronological split (not a true 2022-24/2025-26 build/forward split).
- **15m data**: Dukascopy's fetcher (`cmd/dukafetch`) only publishes `d1`,
  `h1`, `m1` — no native 15m, and 2022-23 at m1 granularity (~730
  per-day files/instrument) is Dukascopy's slowest, most rate-limited tier.
  Given the time budget, **15m is measured on Capital.com-native data
  2024-01-01..2026-12-28 only, for every instrument including US100**,
  split in half automatically by `stratlab` (not the prescribed
  2022-24/2025-26 split). This is a genuine scope limitation, flagged
  explicitly rather than silently narrowed — a future task with more
  fetch-time budget could aggregate Dukascopy m1 into 15m for 2022-23.
- **Costs**: FX 7 spread-ticks + 2 slippage-ticks round-trip-ish (matching
  the suite's existing convention in `docs/STRATEGY_SUITE.md`); XAUUSD 500 +
  100 ticks. US100 has no fixed-tick convention elsewhere in this project;
  derived 20 spread-ticks + 5 slippage-ticks from the measured ~0.8-1.0bp
  average US100 spread in `docs/NOISE_BAND_SPEC.md` (US100 PriceScale=10, 1
  decimal; at a ~20,000-point price, 1bp ≈ 20 ticks). 2× cost stress doubles
  every figure (14+4 FX, 1000+200 XAU, 40+10 US100).

## Measurement

`cmd/stratlab -strategy trendlinebreak|trendlinebounce -symbol <SYM> -candles
<period>.csv -tf 1h|15m -spread-ticks <S> -slippage-ticks <L>`, default
`TrendlineConfig{MinTouches:3, ToleranceTicks:15, MaxAgeBars:200}`,
`SwingLeft:3/SwingRight:2` (unchanged stated priors from
`DefaultTriangleBreakoutConfig`, not adjusted after seeing results).

### 1h, FX majors/crosses + XAUUSD — BUILD (2022-24) vs FORWARD (2025-26), realistic cost

| Symbol | Mode | Build trades/expR (both halves) | Forward trades/expR (both halves) | Build→Forward sign agree? |
|---|---|---|---|---|
| EURUSD | Break | 44 / −0.113R (+0.172 / −0.507) | 67 / −0.023R (−0.059 / +0.003) | no — negative both |
| EURUSD | Bounce | 49 / −0.064R (+0.018 / −0.017) | 56 / −0.154R (+0.091 / −0.352) | no — negative both |
| GBPUSD | Break | 43 / −0.158R (−0.467 / +0.067) | 65 / −0.022R (−0.018 / +0.075) | no — negative both |
| GBPUSD | Bounce | 48 / −0.140R (−0.052 / −0.176) | 82 / −0.107R (+0.099 / −0.221) | no — negative both |
| USDJPY | Break | 47 / −0.257R (−0.612 / −0.037) | 49 / −0.069R (+0.329 / −0.271) | no — negative both |
| USDJPY | Bounce | 55 / −0.135R (+0.181 / −0.302) | 44 / **+0.202R (+0.010 / +0.164)** | **disagree** (build neg, forward pos) |
| AUDUSD | Break | 69 / +0.011R (+0.013 / +0.008, thin) | 87 / −0.115R (−0.583 / +0.160) | **disagree**, and build fails 2× cost (see below) |
| AUDUSD | Bounce | 69 / −0.202R (−0.148 / −0.248) | 79 / −0.075R (+0.174 / −0.209) | no — negative both |
| EURJPY | Break | 32 / +0.016R (−0.258 / +0.197, not robust within-period) | 48 / −0.091R (+0.149 / −0.319) | no |
| EURJPY | Bounce | 30 / −0.069R (+0.141 / −0.439) | 56 / **+0.259R (+0.193 / +0.290)** | **disagree** (build neg, forward pos) |
| GBPJPY | Break | 23 trades — below the 30/half floor, unmeasurable | 35 / −0.074R (−0.005 / −0.204) | — |
| GBPJPY | Bounce | 26 trades — below the 30/half floor, unmeasurable | 48 / −0.002R (−0.168 / +0.072) | — |
| XAUUSD | Break | 1 trade — unmeasurable (500+100-tick cost floor needs ≥2,400 ticks of risk; almost nothing clears it) | 2 trades — unmeasurable | — |
| XAUUSD | Bounce | 1 trade — unmeasurable | 3 trades — unmeasurable | — |

### US100, Capital.com 2024-2026 only (no 2022-23 Dukascopy data available)

| Mode | TF | Trades | Full expR | Half1 / Half2 | Verdict |
|---|---|---|---|---|---|
| Break | 1h | 21 | +0.303R | +0.698 / −0.615 | unmeasurable (<30) and sign-flips within period |
| Bounce | 1h | 12 | −0.599R | −0.364 / −1.061 | unmeasurable (<30) |
| Break | 15m | 207 | +0.045R | −0.009 / +0.168 | **not robust** — negative half |
| Bounce | 15m | 180 | −0.257R | −0.202 / −0.356 | negative, both halves |

### 15m, Capital.com 2024-2026 only, realistic cost (all instruments)

Every one of the 16 cells (8 instruments × 2 modes) is net negative over
hundreds of trades with both halves negative, **except** EURJPY Break (full
+0.092/−0.114 across halves → full −0.029R, i.e. still net negative) and
USDJPY Break (+0.058/−0.119 → full −0.043R, still net negative). Full
table (trades, full expR):

| Symbol | Break | Bounce |
|---|---|---|
| EURUSD | 879 / −0.123R | 927 / −0.232R |
| GBPUSD | 775 / −0.101R | 806 / −0.297R |
| USDJPY | 593 / −0.043R | 639 / −0.202R |
| AUDUSD | 920 / −0.182R | 1023 / −0.300R |
| EURJPY | 534 / −0.029R | 572 / −0.112R |
| GBPJPY | 423 / −0.097R | 456 / −0.159R |
| XAUUSD | 10 / −0.130R (unmeasurable) | 8 / −0.803R (unmeasurable) |
| US100 | 207 / +0.045R (not robust) | 180 / −0.257R |

**On 15m, spread is a much larger share of the risk** (the task's own
observation, confirmed): at 2× cost every FX/US100 15m cell gets
strictly worse (e.g. EURUSD Break −0.123R → −0.193R; AUDUSD Bounce
−0.300R → −0.336R), consistent with the cost-floor's fixed tick cost eating
a bigger fraction of the typically-tighter 15m stop distance.

### 2× cost stress (both periods, 1h)

Every 1h cell above gets worse at 2× cost; the only cell that looked
positive both halves at realistic cost on BUILD (AUDUSD Break, +0.013/+0.008R,
already a thin near-zero result) **flips to negative both halves at 2×
cost** (−0.022/−0.045R) — fails the cost-stress check outright.

### Frequency (trades/week), feeds the standing frequency goal

1h: 0.01-0.83 trades/week per instrument (XAUUSD lowest, AUDUSD highest).
15m: 1.15-6.54 trades/week (US100 lowest among measurable cells, EURUSD/AUDUSD
Bounce highest). None of this matters for promotion since no cell clears the
expectancy bar, but it is reported per the task's standing ask.

### Parameter robustness sweep (touch tolerance ±1 step, N swings ±1 step)

Run on EURUSD 1h (the instrument with the largest, cleanest BUILD/FORWARD
sample), `-trendline-tolerance-ticks {8,15,30}` × `-trendline-min-touches
{3,4}`, both periods, both modes (`data/research/results/robustness/`):

| Tolerance | MinTouches | Break Build expR (n) | Break Forward expR (n) | Bounce Build expR (n) | Bounce Forward expR (n) |
|---|---|---|---|---|---|
| 8 | 3 | −0.200R (26, unmeasurable) | −0.029R (41) | −0.204R (26, unmeasurable) | −0.363R (31) |
| 15 (default) | 3 | −0.113R (44) | −0.023R (67) | −0.064R (49) | −0.154R (56) |
| 30 | 3 | −0.099R (84) | −0.012R (127) | −0.002R (104) | −0.168R (130) |
| 8 | 4 | +0.861R (2, unmeasurable) | 0 trades | −1.069R (1, unmeasurable) | 0 trades |
| 15 | 4 | +0.499R (5, unmeasurable) | +0.203R (1, unmeasurable) | −1.060R (4, unmeasurable) | −1.104R (1, unmeasurable) |
| 30 | 4 | +0.280R (14, unmeasurable) | −0.170R (21, unmeasurable) | −0.222R (17, unmeasurable) | −0.213R (22, unmeasurable) |

Raising `MinTouches` to 4 collapses the sample to 0-21 trades at every
tolerance tried (confirming the same "N swings extra constraint is
combinatorially punishing" mechanism `TRIANGLEBREAKOUT_SPEC.md` already
documented for two simultaneous boundaries — here it shows up on a single
line). At `MinTouches=3` (the stated prior), the result stays negative (or
flat/negative, EURUSD BUILD Bounce at tolerance 30 is −0.002R, not a pass)
across every tolerance tried. **The rejection is not an artifact of the
specific tolerance chosen** — it holds at half, the default, and double the
stated tolerance.

### Beats a random-entry control / full promotion-bar checklist

The promotion bar requires ALL of: ≥30 trades/half in build AND forward,
both halves positive in build AND in forward, positive at 2× cost, beats a
random-entry control, and holds within one parameter step either side.
**No instrument/mode/timeframe cell above satisfies even the first two
conditions simultaneously** — the single closest candidate (AUDUSD 1h
Break, positive both halves on BUILD only) already fails the very next
check (2× cost stress) and was never positive on FORWARD. Per this
project's own established practice once a batch is decisively rejected on
the base gate (see `STRATEGY_SUITE.md`'s CRT/Triangle/AMN sections), the
random-entry-control comparison was not separately computed for every cell:
it cannot rescue a result that is already both-periods-negative or
cost-stress-negative, and running it everywhere would not change the
verdict.

## CRT-lesson check

Two cells showed a sign DISAGREEMENT between BUILD and FORWARD at realistic
cost (USDJPY Bounce, EURJPY Bounce — both negative on BUILD, positive on
FORWARD). Per this project's standing CRT lesson ("reject any edge whose
sign flips between the two test halves or across an adjacent parameter
step — that's noise, not signal, even if it looks good in one slice"), both
are rejected, not treated as a partial pass. This mirrors the AMN/ICT/
StructureTrend holdout pattern already documented in `STRATEGY_SUITE.md`.

## Verdict

**REJECTED. No instrument/timeframe/mode combination clears the promotion
bar.** Summary by cause:

- **FX majors/crosses, 1h**: every cell is either net negative in both
  BUILD and FORWARD, or the one that looked positive (AUDUSD Break, BUILD
  only) fails 2× cost stress and FORWARD. Two cells (USDJPY/EURJPY Bounce)
  disagree in sign between BUILD and FORWARD — rejected per the CRT lesson,
  not treated as evidence.
- **FX majors/crosses, 15m**: every cell is net negative over large samples
  (hundreds of trades), both halves, at realistic cost, worse at 2× cost.
  Spread is a materially larger share of risk here, as expected.
- **XAUUSD**: unmeasurable on every timeframe/period/mode (0-10 trades) —
  the 500+100-tick cost floor (4× multiple) needs ≥2,400 ticks (2.4 price
  units) of risk before a setup counts, which a 3-touch trendline on gold
  rarely produces. Same mechanism `TRIANGLEBREAKOUT_SPEC.md` already found
  for the triangle on XAUUSD.
- **US100**: 1h unmeasurable (12-21 trades, 2022-23 data unavailable at all
  — not registered in this project's Dukascopy symbol list); 15m
  measurable (180-207 trades) but net negative or not-robust (one negative
  half).
- **Robustness sweep**: the rejection holds at touch tolerance 8/15/30 and
  stays rejected (or collapses to an unmeasurable sample) at
  `MinTouches=4`. Not an artifact of the stated-prior configuration.

This is the first genuinely independent test of a single trendline (as
opposed to the triangle's two simultaneous boundaries) in this project, and
it reaches the same conclusion by a different, cleaner mechanism: not
"too few setups to measure" (the triangle's failure mode) but "measurable
samples that are flat-to-negative after realistic cost, worse at 2× cost,
and don't replicate between build and forward." No detector change is
proposed for the live suite; `TrendlineBreak`/`TrendlineBounce` remain
research-only, `Validated() == false`, same convention as TriangleBreakout.

## Reproduction

```bash
# 1h build/forward data (per instrument)
dukafetch -symbol EURUSD -timeframe h1 -from 2022-01-01 -to 2024-01-01 \
  -side mid -out data/research/EURUSD_1h_duka_2022_2024.csv -cache ~/.cache/dukascopy
tradex candles EURUSD 1h 2024-01-01 2026-12-28 data/research/EURUSD_1h_capital_2024_2026.csv
# stitch the two into BUILD (2022-01-01..2024-01-01) and FORWARD (2025-01-01..2026-12-28)
# CSV slices, then:
stratlab -strategy trendlinebreak  -symbol EURUSD -candles data/research/EURUSD_1h_BUILD_2022_2024.csv   -tf 1h -spread-ticks 7 -slippage-ticks 2
stratlab -strategy trendlinebounce -symbol EURUSD -candles data/research/EURUSD_1h_FORWARD_2025_2026.csv -tf 1h -spread-ticks 14 -slippage-ticks 4  # 2x cost
# 15m (2024-2026 only, Capital.com):
tradex candles EURUSD 15m 2024-01-01 2026-12-28 data/research/EURUSD_15m_capital_2024_2026.csv
stratlab -strategy trendlinebreak -symbol EURUSD -candles data/research/EURUSD_15m_capital_2024_2026.csv -tf 15m -spread-ticks 7 -slippage-ticks 2
# robustness sweep:
stratlab -strategy trendlinebounce -symbol EURUSD -candles data/research/EURUSD_1h_BUILD_2022_2024.csv -tf 1h \
  -spread-ticks 7 -slippage-ticks 2 -trendline-tolerance-ticks 30 -trendline-min-touches 4
```

Raw run outputs for every cell above are not committed (bulky, machine-local,
same convention as other `data/*.csv` research fixtures); regenerate with
the commands above.
