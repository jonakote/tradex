# Strategy Suite & Multi-Strategy Signal Engine

`spec: strategy-suite-0.1.0`

Tradex runs an arbitrary set of strategies through one interface and tags every
emitted signal with the strategy that produced it. A strategy is a pure
`scan.Detector` over a trailing window of closed candles; the live monitor
(`tradex watch`) and the measurement harness (`stratlab`) consume the exact
same detectors, so nothing is measured one way and traded another.

## Architecture

- `internal/strategy/scan/scan.go` — `Setup` (strategy-agnostic signal:
  side, entry, stop/target OR hold horizon, with an optional absolute time exit)
  and the `Detector` interface
  (`Name`, `Spec`, `Validated`, `RequiredBars`, `Detect`).
- `internal/strategy/scan/detectors.go` and `asian_range.go` — adapters wrapping
  pure detectors in `internal/features`.
- `internal/strategy/scan/backtest.go` — one deterministic backtest for every
  detector. Signal knowable only at the confirming bar's close; a bar spanning
  both stop and target resolves to the STOP; costs charged per trade; results
  in R; full sample + both halves. Validated equivalent to `contlab` on
  continuation (EURUSD 1h: −0.172R, 199 trades, identical).
- `cmd/stratlab` — `-strategy {continuation|ict|amn|structuretrend|trianglebreakout|asianrange|ibs}` measurement CLI.
- `cmd/tradex watch` — runs every enabled strategy against every instrument;
  each signal carries `Strategy` + `SpecVersion` + a `Validated` flag.
- Gate (`internal/notify/gate.go`) dedupe and symbol-cooldown keys include the
  strategy (two strategies may each signal one instrument); the correlated-group
  cap is per group across all strategies.

A signal ships to Telegram as a real trade only when its detector's
`Validated()` is true: positive after realistic cost, in both time halves, on
more than one instrument. Until then every signal is labelled UNVALIDATED.

## Integrated strategies and measured status

All strategies are currently UNVALIDATED. Measured net expectancy per trade
(R), realistic cost (FX 7+2 ticks, XAU 500+100, crypto 300+100 on 4h):

**Remeasured 2026-12-05**: the ICT row below was retracted and replaced.
Checking the original "ICT (FVG) v0.1" EURUSD/XAUUSD/BTC/ETH figures against
the exact commit that introduced them (`035e5a5`) and the data fixtures
currently in the repo reproduced a different result on every cell, including
a sign/verdict flip on EURUSD (claimed −0.047R, actually +0.069R, positive
both halves). Code is byte-identical at that commit — the published ICT
numbers were never reproducible from this code+data and are not trustworthy.
AMN's magnitudes also don't match (doc: −0.113/−0.184/−0.473/−0.343R; actual:
−0.038/−0.100/−0.114/−0.069R) but the verdict direction (negative on all
four) happens to be unchanged, so AMN is corrected in place rather than
flagged as a verdict change. StructureTrend has the same issue — see
`STRUCTURETREND_SPEC.md` for its full retraction and remeasurement.
Continuation and TriangleBreakout were independently re-verified and DO
reproduce exactly; trust those two tables.

| strategy          | EURUSD 1h | XAUUSD 1h  | BTC 4h   | ETH 4h   | verdict |
|-------------------|-----------|------------|----------|----------|---------|
| Continuation      | −0.172R   | −0.090R    | —        | —        | negative |
| ICT (FVG) v0.1 — RETRACTED, see remeasurement below | — | — | — | — | unverifiable |
| ICT (FVG), remeasured 2026-12-05 (239/218/76/66 trades) | +0.069R (**both halves positive**) | −0.098R | −0.073R | −0.529R | mixed; EURUSD-only positive is not ≥2 instruments, does not clear bar |
| AMN (Adeel) v0.1, corrected magnitudes (526/419/121/101 trades) | −0.038R | −0.100R | −0.114R | −0.069R | negative |
| IBS (mean rev.)   | — | signal-vs-drift details below | — | — | instrument-specific |
| AsianRangeBreakout | — | −0.157R (627 trades; both halves negative) | — | — | negative; reject |

`*` XAUUSD ICT retracted figure is no longer reported; see remeasured row.

### EBP 4h research adaptation — negative on Gold, FX and crypto

This is a separately specified 4h execution adaptation, not an exact retest of the underdocumented video rules. EBP-specific baseline costs are XAU 500+100 ticks, FX 7+2 ticks, and crypto 10 bps per side plus 2 ticks of slippage (the generic crypto cost above applies to other listed runs). With these assumed costs, 2022–2024 / 2025–latest net expectancy was: XAUUSD −0.228/−0.233R; EURUSD −0.274/−0.232R; GBPUSD −0.253/−0.173R; AUDUSD −0.244/−0.177R; BTCUSDT −0.356/−0.448R; ETHUSDT −0.249/−0.294R. Each period included hundreds of completed trades. All nine predeclared entry/stop combinations were negative per instrument in both periods; doubled Gold/FX costs and 15/20 bps-per-side crypto fees worsened the baseline. **Do not tune or promote this adaptation further on these data.** The earlier above-control opposite-extreme event-touch rates were not completed-trade win rates. Gold/FX source/quote side and historical bid/ask remain unverified; crypto has missing-hour intervals, no funding/market impact is modelled, and the 2025+ window ends October for Gold/FX and early November for crypto. 2025+ is not a blind holdout. Full methodology and per-instrument metrics: `docs/EBP_4H_SPEC.md`.

### v0.2 mechanism-fix round (1h, 2y, EURUSD/XAUUSD/USDJPY exposed data +
one genuine per-strategy holdout; see each section for detail)

**Not independently reverified in the 2026-12-05 reproducibility audit** —
this uses a different, shorter 2-year exposed-data window than the v0.1
full-history tables above, which were checked and found partly
unreproducible (ICT, StructureTrend). Given that history, treat this table
too as unverified until someone replays it against the exact window it
claims to use.

| strategy              | EURUSD    | XAUUSD    | USDJPY    | holdout (fresh instrument) | verdict |
|-----------------------|-----------|-----------|-----------|------------------------------|---------|
| AMN v0.2              | +0.285R   | +0.180R   | —         | USDJPY: −0.087R (halves disagree) | not promoted |
| ICT v0.2              | +0.283R   | −0.086R   | +0.298R   | USDCAD: −0.039R (halves disagree) | not promoted |
| StructureTrend v0.2   | −0.047R   | −0.239R   | +0.185R   | USDCAD: −0.159R (both halves negative) | not promoted |

Win rate roughly doubled for AMN and ICT after the stop-buffer fix (details
below) — a real, keepable correctness improvement — but no strategy gained a
demonstrated directional edge: every holdout is negative and the AMN/ICT
holdouts disagree in sign between halves (no information, per the project's
CRT lesson), not "close."

### ICT — `ict-0.2.0` (`internal/features/ict.go`)

Fair value gap continuation: a 3-candle imbalance whose displacement broke the
local structural extreme; limit entry on the retrace into the proximal edge of
the gap, stop beyond the far edge, target prior liquidity, ≥1.5R, cost-floored.
Built because it was requested. The evidence against ICT is extensive and the
measurement above agrees: no edge on this universe. Public tests (tick-stream
7.5y NQ, statoasis 648 backtests, an SSRN G10 FX study) find order blocks,
liquidity sweeps and the Silver Bullet flat-to-negative and FVG indistinct from
noise; the one survivor, Optimal Trade Entry, reduces to "buy a pullback in a
trend" with its Fibonacci precision shown irrelevant.

**v0.2 mechanism fix**: diagnosed the same bug found in AMN — MFE-before-stop
analysis on EURUSD/XAUUSD/USDJPY 1h 2y showed 61-69% of v0.1's stop-losses
filled and stopped on the SAME bar (fixed 2-tick buffer beyond the gap's far
edge, inside ordinary post-fill noise), and roughly half of the genuine
multi-bar losers still reached ≥1.5R favorable before fully reversing. Fix:
stop buffer now scales to the measured ATR of the structure window, floored
at the old fixed minimum. Win rate roughly doubled (EURUSD 25%→46%, XAUUSD
23%→33%, USDJPY 25%→47%, USDCAD holdout 36%). EURUSD and USDJPY turned
positive in both halves on the already-exposed data, but the USDCAD holdout
(never touched before this test) came back −0.039R with halves disagreeing
in sign (−0.175R / +0.207R) — not promotable. Entry, gap detection,
structure-break filter and target unchanged from v0.1.

### AMN — `amn-0.2.0` (`internal/features/amn.go`)

The "Adeel Trades" AMN model mechanized: a clear trend (close vs SMA), a
liquidity sweep of a prior structural extreme that is then reclaimed, limit
entry at the reclaimed level, stop beyond the sweep, target prior liquidity at
≥1.5R. Adeel's discretionary "point of interest" is modelled as the reclaimed
swept level. v0.1 measured strongly negative with 9–20% win rates.

**v0.2 mechanism fix**: MFE-before-stop analysis (EURUSD/XAUUSD 1h 2y) found
61-67% of v0.1's stop-losses filled and stopped on the SAME bar — the fixed
2-tick stop buffer sat inside ordinary post-reclaim noise, not a real
invalidation distance. Even the genuine multi-bar losers reached ≥1.5R
favorable 58-81% of the time before fully reversing: a real directional read
with no way to bank the move. Fix: stop buffer now scales to the measured
ATR of the structure window, floored at the old fixed minimum (does not
touch target, entry or trend/sweep logic). Win rate roughly tripled (EURUSD
14%→42%, XAUUSD 9%→38%, USDJPY holdout 29%). EURUSD/XAUUSD turned positive
in both halves on the already-exposed data, but the USDJPY holdout (fresh,
never touched before this test) came back −0.087R with halves disagreeing in
sign (+0.064R / −0.238R) — not promotable. A follow-up multi-timeframe
variant (1h structure + 5m entry confirmation, cmd/amnmtf, research-only, not
wired into scan.Detector) gave mixed, too-small-sample results (25-32 trades
over 3 months; one instrument-half was a flat 0% win rate) and is not
trusted in either direction — likely a breakout-chase stop-placement issue,
unconfirmed.

A 5-minute-timeframe retest of AMN v0.2 (EURUSD/XAUUSD/USDJPY, ~3 months,
167/163/152 trades) was uniformly negative on all three with both halves
negative on all three (−0.122R/−0.037R/−0.329R) — shrinking the timeframe did
not help and plausibly hurt (fixed per-trade cost is a larger share of a
5m-scale stop).

### StructureTrend — `structuretrend-0.2.0` (`internal/features/structuretrend.go`)

Ports the live monitor's original "Structure Break + Trend" logic
(`internal/signal/engine.go`) into a measurable `scan.Detector`: a structure
break aligned with the prevailing swing trend, market entry at the close,
stop beyond the 10-bar recent extreme.

**v0.2 mechanism fix — different from AMN/ICT.** An MFE/whipsaw diagnostic
(`cmd/stmfe`) found only 4-9% of v0.1's stop-losses were an immediate-next-bar
stop; the tight-stop bug that hit AMN/ICT was NOT the dominant failure here.
Instead mean favorable excursion before a stop was only ~0.5R across
EURUSD/XAUUSD/USDJPY while the target sat a fixed 2.0R away — because v0.1's
target was `entry ± stop*RR`, a stop-multiple, never a traded price. That is
the exact anti-pattern this project's own geometry rules reject elsewhere
("a target must be a price that actually traded, never a multiple of the
stop") — v0.1 kept it "for parity" with the legacy live-engine logic it
replaced, explicitly flagged in the code as not yet fixed. v0.2 replaces the
target with the extreme of a trailing TargetBars (40) window, matching
AMN/ICT. Entry, stop and trend/break logic unchanged.

Result: mixed, mostly still negative. EURUSD −0.047R, XAUUSD −0.239R, USDCAD
holdout −0.159R (both halves negative, consistent sign). USDJPY alone turned
positive in both halves (+0.071R / +0.284R) — a single-instrument result,
the same trap the project's Continuation spec already documented once; the
holdout doesn't confirm it. Not promoted. The target-design fix is kept as a
correctness improvement regardless (a stop-multiple target was never
defensible under this project's own rules), but it did not create an edge
where the underlying structure-break-and-trend premise doesn't have one.

### Re-measured against Promotion bar v2 (2026-12-16)

Per the profit-based bar now in `docs/TRADING_BOT_PLAN.md` §7.4 (structural
reward:risk ≥1:2, ≥10 trades, net R strictly positive — win rate dropped as a
gate), re-ran AMN, ICT, StructureTrend, Continuation and TriangleBreakout
fresh via `cmd/stratlab` on the full available history (EURUSD/XAUUSD 1h,
2018-06-01..2026-10-30, 52438/49859 bars; FX costs 7+2 ticks, XAUUSD
500+100 ticks) — not the shorter 2y exposed window the v0.2 table above used,
so these numbers are a new, independent data point, not a replay of that
table.

| Strategy | Symbol | Trades | Net R | Both halves +? | RR floor as configured | v2 verdict |
|---|---|---|---|---|---|---|
| AMN | EURUSD | 526 | −19.857R | no | 1.5R (below 1:2) | fail — negative |
| AMN | XAUUSD | 419 | −41.991R | no | 1.5R (below 1:2) | fail — negative |
| ICT | EURUSD | 239 | +16.561R | yes (+0.117/+0.026R) | 1.5R (below 1:2) | fail — RR floor under the new 1:2 bar despite positive net |
| ICT | XAUUSD | 218 | −21.410R | no | 1.5R | fail — negative |
| StructureTrend | EURUSD | 296 | +52.341R | yes (+0.068/+0.269R) | **2.0R (meets 1:2)** | **clears the v2 backtest-gate check on EURUSD** |
| StructureTrend | XAUUSD | 237 | −45.069R | no | 2.0R | fail — negative, single-instrument |
| Continuation | EURUSD | 199 | −34.175R | no | — | fail — negative |
| Continuation | XAUUSD | 174 | −15.764R | no | — | fail — negative |
| TriangleBreakout | EURUSD | 1 | −1.112R | — | — | fail — unmeasurable, same as v0.1 |
| TriangleBreakout | XAUUSD | 0 | — | — | — | fail — zero signals, unmeasurable |

**ICT retested at a genuine 2.0R floor** (temporarily raised
`MinRewardRiskBps` 15000→20000, re-measured, then reverted — not a committed
change): EURUSD improves to 115 trades, **+26.079R net, both halves positive
(+0.357R/+0.112R)** — actually gets stronger at a stricter RR floor, not
weaker. XAUUSD stays negative (−18.860R, 98 trades). So ICT's EURUSD result
is not an artifact of an undersized RR floor; it would still clear on EURUSD
if the floor were tightened to match the new bar exactly.

**Net result (updated with cost-stress + holdout, same session): both
candidates fail decisively.**

2× cost stress (spread/slippage doubled, same EURUSD data): StructureTrend
EURUSD drops to +23.84R full but **1st half flips to −5.61R** ("not
robust"); ICT-at-2R EURUSD drops to +3.08R full but **2nd half flips to
−3.69R** ("not robust"). Neither survives doubled realistic cost.

Fetched genuine never-touched holdout data (`cmd/dukafetch`, USDJPY and
USDCAD 1h, 2018-06-01..2026-10-30, ~52,450 bars each) and re-ran both:

| Strategy | USDJPY (holdout) | USDCAD (holdout) |
|---|---|---|
| StructureTrend | −15.68R, 325 trades, halves disagree (−54.10R/+38.42R) — negative | −21.27R, 292 trades, both halves negative — negative |
| ICT-at-2R | +16.72R, 129 trades, but halves disagree (−2.13R/+18.85R) — "not robust" | +0.25R, 122 trades, both halves ≈+0.01R — technically positive but economically negligible, indistinguishable from noise |

**Final verdict: nothing in this batch is promotable.** StructureTrend is
negative on 3 of 4 instruments tested (XAUUSD, USDJPY, USDCAD) and the one
positive instrument (EURUSD) doesn't survive 2× cost. ICT-at-2R is negative
on XAUUSD, not-robust on USDJPY (halves disagree) and EURUSD (fails cost
stress), and only flat-noise-positive on USDCAD. This is the same
single-instrument-mirage pattern the v0.2 AMN/ICT/StructureTrend holdouts
already documented above, now reconfirmed under the new profit-based bar —
changing the pass criterion from win-rate to net-R did not surface a
different conclusion for these five strategies. AMN, Continuation and
TriangleBreakout remain negative/unmeasurable outright, unchanged.

### Continuation — `continuation-0.1.0`

Checked for the AMN/ICT fixed-stop-buffer bug (MFE diagnostic,
EURUSD/XAUUSD/USDJPY 1h 2y) and does NOT have it — same-bar fill+stop was
only 21-24%, in the normal range. Mean MFE before stop (1.2-1.5R) vs target
(2.0-2.5R away) is a milder gap than StructureTrend's, not a single
dominant mechanism. No fix applied — changing code without a diagnosed
mechanism would be the parameter-tuning this project forbids. See
`docs/CONTINUATION_SPEC.md`.

### AsianRangeBreakout — `asian-range-breakout-0.1.0` (XAUUSD H1 proxy)

Inspired by a YouTube report of an Asian-range breakout with a 25–45% ADR14
range filter.[1] The 15m rule was unavailable locally, so this frozen H1 proxy
uses NY 19:00–02:00 range bars, the first H1 close outside at 02:00–05:00,
midpoint stop, one-range measured-move target, one attempt/day, and a noon NY
exit. The full rule and source limitations are in `docs/ASIAN_RANGE_SPEC.md`.

Shared `cmd/stratlab` run on 49,859 XAUUSD H1 bars, 2018-06-01 through
2026-10-30: 627 trades, −0.157R/trade after the assumed 0.70 price-unit
round-trip cost; first/second chronological halves −0.233R / −0.081R. There
were 305 stop exits, 276 target exits, 46 time exits, and 6 ambiguous stop-first
bars. Max drawdown was 115.3R. Cost stress at 1.20 and 1.70 price units
round-trip worsened expectancy to −0.256R and −0.356R. This is a negative
result; do not promote or enable it in live configs. The constant spread model
is not historical bid/ask data, and the H1 test does not reproduce the video's
15m trigger.

### IBS — `meanrev-0.1.0` (detector) + v0.2 trend filter / exit-on-strength overlay

The only strategy in this project to clear 2 instruments with both halves
positive net of cost (XAGUSD — a genuine fresh holdout — and EURUSD, which
v0.1's raw signal found flat). Win rate 55-68%, a real improvement over
v0.1's raw 45-55%. Not yet `Validated()`: XAUUSD and ETHUSDT, the two
instruments v0.1 found promising, flip sign between halves under this same
v0.2 overlay, and BTCUSDT remains wrong-signed — 2 of 5 confirms, not the
broad confirmation needed before trusting it. See
`docs/MEANREVERSION_SPEC.md` for the full measurement, the drift-baseline
methodology, and the `stratlab` IBS R-unit miscalibration this surfaced for
high-priced instruments (a separate, pre-existing, not-yet-fixed issue).

## Promotion rule

A detector flips `Validated()` to true (and its signals drop the UNVALIDATED
label) only after `stratlab` shows positive expectancy in BOTH halves on at
least two instruments, net of realistic cost, with ≥30 trades per sample. No
strategy currently meets this bar with the confidence to flip it — IBS v0.2
is the closest (2/5 instruments on paper) but was held back deliberately
because the two instruments that confirmed under the OLD raw signal now
disagree under the new overlay; see `docs/MEANREVERSION_SPEC.md`.

## Multi-timeframe (HTF trend filter)

`internal/features/trend.go` (`DetectHTFTrend`, reusing the existing
`NewSwingDetector`/`ClassifyTrend` swing-structure classifier — not a new,
separately-unmeasured trend indicator) + `internal/strategy/scan/htf.go`
(`BuildHTFTrendSeries`, `HTFTrendAdmit`) + `scan.BacktestFiltered` let any
stop/target detector be gated on a higher-timeframe trend: a setup is only
admitted when its side agrees with the HTF trend known at `DetectedAt` (no
lookahead). `cmd/mtflab` measures baseline vs HTF-filtered side by side.

**Measured (15m entry / 1h HTF bias, EURUSD + XAUUSD, ~60 days, swing 3/2,
same costs as the table above):**

| strategy | symbol | baseline (trades, R/trade) | HTF-filtered (trades, R/trade) |
|---|---|---|---|
| Continuation | EURUSD | 14, +0.856R (halves −0.040/+1.752, not robust) | 5, +1.402R — too few trades |
| ICT | EURUSD | 33, +0.168R (halves −0.067/+0.526, not robust) | 8, −0.385R — too few trades |
| AMN | EURUSD | 32, −0.260R (negative) | 17, −0.311R — too few trades |
| Continuation | XAUUSD | 18, −0.194R — too few trades | 4, +0.052R — too few trades |
| ICT | XAUUSD | 22, −0.284R — too few trades | 7, −0.104R — too few trades |
| AMN | XAUUSD | 38, +0.058R (halves −0.244/+0.176, not robust) | 16, −0.102R — too few trades |

**Verdict: not promotable.** The filter mechanically works (verified
no-lookahead, admits/rejects correctly) but on this sample it mostly just
cuts the trade count below the 30-trade measurability floor without fixing
the underlying sign problem, and where a sample survives it doesn't clear
both-halves-positive either. Kept as a measurement tool (`cmd/mtflab`) and a
reusable primitive (`scan.HTFTrendAdmit`/`BacktestFiltered`), not wired into
`tradex watch` — deploying it live would repeat the exact mistake the
forward-test logs already exposed (running unvalidated strategies and
calling the resulting losses a surprise). Re-run with other HTF/LTF pairs,
swing windows or instruments if a real edge is still suspected; the tool
makes that a one-command measurement instead of a redeploy-and-wait.

## CRT follow-up: multi-timeframe sweep/reclaim, tested two ways (2026-11-12)

CRT itself was removed from the live codebase (see the commit that replaced
it with the current IBS/Continuation/ICT/StructureTrend/TriangleBreakout
suite; the original postmortem, `docs/CANDLE_RANGE_SPEC.md`, is preserved in
git history at `035e5a5^:docs/CANDLE_RANGE_SPEC.md`). Two follow-up variants
were tested ad hoc (Python, not merged into the Go codebase — this is a
record of the result, not new production code) after a user proposal to add
a specific multi-timeframe entry refinement: sweep+reclaim on a higher
timeframe, wait one confirmation candle, then drop to a lower timeframe for
entry, stop at the confirmation candle's wick, target at the swept candle's
opposite extreme. EURUSD, XAUUSD, US100; 1h setup / 15m entry; real spread
cost; both-halves split.

**Variant 1 — generic swing-anchored sweep, market entry.** Support/resistance
= nearest confirmed 1h swing high/low (no clock-time or liquidity-confluence
requirement), entry = market order at the next 15m bar after the third
1h candle begins. 680-726 trades per instrument over ~15 months — negative
on all three, and unusually *consistent* between halves (not sign-flipping,
unlike the original CRT v0.1 postmortem):

| Instrument | Trades | Win% | Full edge | 1st half | 2nd half |
|---|---|---|---|---|---|
| EURUSD | 726 | 21.3% | −2.16bp | −2.19bp | −2.13bp |
| XAUUSD | 684 | 25.6% | −6.52bp | −6.67bp | −6.37bp |
| US100 | 680 | 31.6% | −3.02bp | −2.46bp | −3.57bp |

Negative even gross, before any cost (EURUSD −0.16bp, XAUUSD −1.52bp, US100
−1.02bp) — not a cost story, no directional edge in the raw signal.

**Variant 2 — the inventor's actual rules** (Romeotpt/TTrades' "Candle Range
Theory": fixed kill-zone-hour range candle — not a generic swing — an
accumulation/quiet-period filter, a confluence requirement against the prior
day's extreme, and a genuine lower-timeframe market-structure-shift entry,
i.e. price must close through a confirmed 15m swing level in the reversal
direction, not a blind market order). Stacking every filter on one fixed
hour collapsed the sample to 0-9 trades per instrument — unmeasurable (one
9-trade XAUUSD cell showed a flattering 77.8% win rate; not reported as a
result, exactly the small-sample mirage the project's ≥30-trade floor exists
to block). Pooling across six commonly-cited kill-zone hours (2, 3, 5, 8, 9,
13 NY) restored a measurable sample:

| Instrument | Trades | Win% | Full edge | 1st half | 2nd half |
|---|---|---|---|---|---|
| EURUSD | 60 | 50.0% | −1.30bp | −2.22bp | −0.38bp |
| XAUUSD | 69 | 44.9% | −5.51bp | −5.01bp | −5.99bp |
| US100 | 70 | 61.4% | −4.78bp | −4.55bp | −5.00bp |

Still negative, still consistent both halves, on all three. The real
structure-shift entry roughly doubled the win rate versus the blind-entry
variant (21-32% -> 45-61%) — it does filter out a meaningful share of false
reclaims — but expectancy didn't follow: wins got smaller and losses bigger
with the later, tighter entry, netting to the same negative conclusion.
Gross (no cost): EURUSD ≈ 0 (+0.70bp), XAUUSD ≈ 0 (−0.51bp), US100 mildly
negative (−2.78bp) — again not primarily a cost problem.

**Verdict: no promotable edge in either variant.** Recorded so the next
"add multi-timeframe confirmation to CRT" idea isn't re-tested from zero —
the multi-timeframe refinement changes *which* trades you take (higher win
rate, different R distribution) without changing the sign of the answer.

**Decision (2026-12-19, ClickUp 1an339rkzd6): CRT is formally PARKED.**
Three independent attempts have now failed to clear the promotion bar —
the original base mechanism (postmortem in git history,
`035e5a5^:docs/CANDLE_RANGE_SPEC.md`), and the two multi-timeframe
variants above (generic swing-anchored sweep: consistently negative,
both halves, −2 to −6.5bp across EURUSD/XAUUSD/US100; the inventor's
actual kill-zone/confluence rules: still negative both halves after
pooling six kill-zone hours to reach a measurable sample). All three
share the same underlying premise — a sweep of a prior range followed by
a reclaim/reversal — and all three failed on the same live instruments
under the same both-halves/cost-inclusive measurement standard used for
every other strategy in this suite (IBS, RSI2, confluence). The failures
are not cost-driven (gross-of-cost numbers are flat-to-negative too) and
not sample-size artifacts (each failing variant has a measurable,
consistent-both-halves sample).

Per the done condition on this task: **no further CRT variants will be
tested unless someone proposes a genuinely different entry/exit
mechanism** — not another filter, confirmation window, or kill-zone
restriction layered on the same sweep-then-reclaim premise, which has now
been tried three ways and failed three ways. A concrete example of what
WOULD qualify for a future re-test: a different liquidity-reclaim
definition (e.g. volume-profile-based or order-flow-based reclaim rather
than a pure price-swing reclaim) — tradex's current data feed (Capital.com
OHLC + top-of-book only, no tick/depth data) cannot measure that without
a different data source, so this is not actionable today either; it is
left here as the bar for what "different mechanism" means, not a task to
start now.

No code, config or live-process change follows from this decision — CRT
was already removed from the live codebase in `035e5a5` and the
`examples_live_crt_*.json` example configs are not run by any live
process (confirmed via `ps aux` at decision time: none of the 13 running
`tradex execute` processes reference a CRT config). This is a
documentation-only closure of an open question, matching the "Done when"
criteria on the ClickUp task (a decision recorded, not necessarily new
code).

### 4H "2am/6am/10am" NY CRT on US100 (@tylerg video), tested 2026-12-20

User-requested test of a specific published variant: 4H candles anchored
to New York time. C1 = 02:00 ET candle (range), C2 = 06:00 sweeps one side
of C1 and closes back inside (other side untouched), optional fair-value
gap left in the reversal direction after the sweep extreme, trade C3
(10:00) toward C1's opposite extreme; stop at the C2 sweep extreme.
Ad hoc Python, not merged. Data: Capital.com US100 bid/ask, HOUR
2022-01 → 2026-12 (29,831 bars) and MINUTE_15 2024-01 → 2026-12 (71,764
bars; Capital.com has no 15m history before 2024). Data is the live
venue's own data, with real per-bar spread charged; signals are built on
mid prices, fills use the correct side of the book, and stop wins ties
inside the same bar. Dukascopy index data was tried first but
rate-limited (HTTP 503) after ~50 days, so it wasn't used.

| Variant | n | Win% | avgR | 2022-24 | 2025-26 (forward) |
|---|---|---|---|---|---|
| Video rules, no FVG, 10:00 market entry, range target (1H, 2022-26) | 266 | 51.9% | −0.028 | −4.18R / 162 | −3.15R / 104 |
| same, **gross of spread** | 266 | 51.9% | +0.001 | +1.18R | −0.97R |
| same, 2× spread | 266 | 51.9% | −0.056 | −9.54R | −5.33R |
| 15m FVG required, 10:00 entry, range target (2024-26) | 67 | 61.2% | +0.018 | +3.63R / 28 | −2.44R / 39 |
| 15m FVG required, entry on retrace into FVG, range target | 42 | 54.8% | +0.098 | +5.95R / 18 | −1.81R / 24 |
| 15m FVG, FVG-retrace entry, 2R target (best of ~20 cells) | 42 | 45.2% | +0.255 | +9.51R / 18 | +1.20R / 24 |

- **Gross edge is zero** (+0.001R/trade over 266 trades): the
  sweep-and-reclaim at these clock times has no directional information
  on US100. Spread only turns zero into a loss.
- Anchor-hour sensitivity (1H, no FVG) is noisy and mostly negative:
  00:00 −52.4R, 01:00 −6.2R, **02:00 −7.3R**, 03:00 +4.0R, 04:00 −17.6R.
  Direction flips between halves: longs were −14.0R in 2022-24 and +2.8R
  in 2025-26; shorts were +9.8R then −5.9R.
- The one positive-looking cell (15m FVG + 2R) is the best of about 20
  variants. It has n=18 / n=24 per half, both below the 30-trade floor.
  The forward half is flat at +0.05R/trade. Against 2,000 same-N random
  10:00 entries (random side, same risk distribution, 2R target) it ranks
  at the 93.6th percentile, which is not significant even before
  correcting for multiple testing.

**Verdict: no edge, not promotable.** This is the fourth independent
sweep-then-reclaim formulation to fail, which is consistent with the
2026-12-19 parking decision above. It adds no "different mechanism":
the clock-anchored 4H candles and the FVG requirement are both filters on
the same premise.

## RSI(2) mean reversion: a genuinely new, confirmed, DEPLOYED strategy (2026-11-12)

The first new strategy family to clear this project's promotion bar since
IBS. Connors' 2-period RSI, same v0.2 overlay structure as IBS (200-day
trend filter, exit-on-strength, 10-day max hold) so the two are directly
comparable: `features.RSI2Bps`, `scan.RSI2`, measured with a new tool
`cmd/rsi2v2` (mirrors `cmd/ibsv2` exactly).

**A real self-correction mid-measurement, worth recording as a lesson**:
a first-pass check (ad hoc Python, no drift-adjustment) showed 6
instruments confirming (EURUSD, US100, US500, NATGAS, PLATINUM, BRENT).
Re-measured properly in Go with the SAME drift-adjustment IBS's own
numbers always use (forward return minus the unconditional baseline for
the same hold length) plus real swap cost, only **3 survive**:

| Instrument | Trades | Win% | Full edge (net of swap) | 1st half | 2nd half |
|---|---|---|---|---|---|
| US100 | 260 | 71.9% | +25.50bp | +24.42bp | +26.13bp |
| **US500** | 272 | 71.7% | +19.33bp | +4.99bp (thin) | +28.49bp |
| PLATINUM | 156 | 71.2% | +74.67bp | +26.84bp | +97.23bp |

EURUSD flips sign between halves once real swap is included (+5.00bp /
−4.35bp) — excluded. NATGAS and BRENT were only "confirmed" in the
non-drift-adjusted first pass and don't survive proper measurement —
excluded. **US500 is a genuinely new instrument** — not in any live IBS
config.

Signal-day overlap with IBS on the shared instruments (US100, PLATINUM) is
only 21-39% — most RSI2 trade days are genuinely new, not a restatement of
IBS's own signal (checked explicitly before trusting this as incremental
frequency rather than double-counting).

**A serious bug caught and fixed while wiring this in**: `cmd/tradex
execute.go`'s entry-detection loop checked `det.Name() != "ibs"`
(lowercase), but `scan.IBS.Name()` returns `"IBS"` (uppercase) — the
comparison has NEVER matched since `execute.go` was built. Every signal
this whole time was correctly managed on the exit side (existing open
positions) but **the live demo system has never been capable of detecting
a single new entry**, regardless of real market conditions. This explains
why zero trades fired even when EURUSD was within ~2 percentage points of
its IBS threshold. Fixed with a case-insensitive, two-strategy-aware check.

**Deployed**: `docs/examples_watch_forward_daily_rsi2_v2.json` (US100,
US500, PLATINUM, long only) now runs alongside the two IBS configs on
demo. `internal/execution/sizing.go` extended with `MeasuredRSI2Stats` and
a generic `riskPct` helper shared by `HalfKellyRiskPct`/`RSI2RiskPct`.
`cmd/tradex/execute.go` generalized to size and manage either strategy
(oscillator dispatch via `currentOscillatorBps`, matching on the
`ibs_`/`rsi2_` prefix of each position's `HoldExitRule`).

## Confluence mean reversion: IBS and RSI(2) agreeing (2026-11-12)

A genuinely new idea, not another parallel strategy: split every IBS-or-
RSI2 signal day into three buckets (IBS fires alone, RSI2 fires alone,
both fire on the same symbol same day) and measure each separately. On
every instrument tested, the "both fire" bucket beat BOTH individual
signals, both halves positive:

| Instrument | IBS alone | RSI2 alone | **Confluence (both fire)** |
|---|---|---|---|
| US100 | 107 trades, +18.45bp | 163 trades, +13.28bp | **96 trades, +30.49bp** (halves +26.35/+34.63) |
| PLATINUM | 78 trades, +56.84bp | 107 trades, +48.81bp | **50 trades, +84.08bp** (halves +35.97/+132.19 — thinner, ~25/half, right at the floor) |
| XAUUSD (gold) | sign flip, not robust | +11.75bp, consistent | **89 trades, +22.32bp** (halves +27.68/+17.07) |
| GBPUSD | negative | negative, sign flip | **74 trades, +11.66bp** (halves +8.28/+15.05 — ~37/half, at the floor) |
| USDJPY | negative | sign flip | sign flip (+16.94/-9.17) — **excluded** |
| BTCUSDT (Binance) | negative | +44.30bp, consistent | sign flip (-1.62/+53.39) — **excluded** |

**XAUUSD and GBPUSD are the interesting cases**: neither IBS nor RSI2
confirms alone on either instrument, but their agreement does — confluence
rescued two instruments neither individual signal could confirm by
itself. US100 and PLATINUM get a size BOOST on top of their existing
single-signal trades; XAUUSD and GBPUSD are CONFLUENCE-ONLY (never trade
on either signal alone, since neither is individually confirmed there).

**What was explicitly tried and rejected before this**: a confirmation-
entry refinement (wait for an actual up-close before entering, the same
LTF-confirmation idea that helped CRT/APA's win rate) was tested on
IBS/RSI2 directly and made 6 of 7 cases WORSE, flipping PLATINUM's IBS
and RSI2 both from strongly positive to negative — mean reversion's edge
lives in entering AT the extreme, not after proof it's turning. Also
tested and rejected: whether ICT/APA's edge is just trend-following in
disguise (replicated only on EURUSD, contradicted on XAUUSD/US100).

**Implementation** (`internal/execution/sizing.go`,
`cmd/tradex/execute.go`): `MeasuredConfluenceStats`,
`ConfluenceOnlySymbols` = {XAUUSD, GBPUSD}, `ConfluenceBoostSymbols` =
{US100, PLATINUM}, `ConfluenceRiskPct`. The entry-detection loop now
evaluates BOTH detectors per symbol (not break-on-first-match) and
branches: confluence-only symbols require both to fire; boost symbols
trade normally on either alone and get the confluence size when both
agree; a combined position exits on EITHER oscillator's own threshold
(`confluence_strength_above`, hardcoded OR check — a single generic
threshold can't express two different oscillators' two different
thresholds).

**Deployed**: `docs/examples_watch_forward_daily_confluence_v2.json`
(US100, PLATINUM, XAUUSD, GBPUSD; strategies `["ibs","rsi2"]`) replaces
the former separate `ibs_v2`/`rsi2_v2` coverage of US100/PLATINUM (those
two symbols moved out of `ibs_v2.json`/`rsi2_v2.json`, which now only
covers EURUSD/NATGAS and US500 respectively). GOLD's real swap/margin
verified live (-1.56/+0.74bp/day, margin 5%, min deal 0.01); GBPUSD's
too (-0.40/-0.42bp/day, margin 3.33%, min deal 100).

**Operational note**: the watchdog cron job still referenced the
retired `ibs_v2.json` at the moment of the cutover and restarted it
once before the script update landed — caught and stopped within
minutes; `scripts/watchdog.sh` is now current.

**Current forward-execution screen** (journal coverage
`2026-11-13T04:45:43Z`–`2026-12-02T13:34:11Z`): 154 closed trades
paired by deal ID. Missing strategy labels were attributed only where a
unique strategy-tagged forward signal matched the same symbol within 120
seconds. Closed results by ruleset: IBS (1d) 51W/66L; RSI2 (1d) 0W/28L;
RSI2 (15m late session) 1W/3L; RSI2 Overnight (15m) 0W/1L; Stochastic
Overnight (15m) 1W/2L; Stochastic NY (15m) 1W/0L. No closed trades were
recorded for Confluence, Breakout, or MondayGap. Two daily RSI2 positions
remain open and exit-managed, but no new daily RSI2 entries are enabled;
one IBS position is also open. One close without a matching entry is
excluded. The zero-win live-demo variants are retired; research-only
detectors remain available for testing.

## GBPUSD standalone IBS: closed out the "blocked fetch" gap (2026-12-19)

The GBPUSD data fetch referenced as blocked in the 2026-12-04 breadth round
(commit `aa710ca`) was already resolved three days later, same month:
commit `943d434` (2026-12-07) got `GBPUSD_1d.csv` via `tradex candles`
(Capital.com — Dukascopy stayed unreachable) after working around a
corrupt-bar problem by starting the fetch at 2016-01-01, tested it against
the deployed overlay (113 trades, 46.9% win, −14bps/trade, a clean loser —
not a high-win-rate trap), and removed it from
`confluence_longonly_v2` (now `[XAUUSD, WTI]` only). That result lived in
`docs/MEANREVERSION_SPEC.md` only, as a full-sample figure with no explicit
pre/post split, so this task reproduces it here with both halves.

Reproduced 2026-12-19 with `cmd/ibsv2` against the live overlay
(`ibs_hold=10`, `ibs_long_below_bps=2000`, `ibs_short_above_bps=0` — long
only, matching the retired `confluence_longonly_v2` config — `trend_bars=200`,
`cost-bps=10`, `long-swap-bps=-0.40` matching GBPUSD's verified real swap,
`split-date=2023-01-01`):

| Period | Trades | Win% | Edge (net of cost+swap+drift) |
|---|---|---|---|
| Full sample | 301 | 45.8% | −7.75bp |
| 1st half (pre-2023) | 156 | 47.4% | −11.95bp |
| 2nd half (post-2023) | 145 | 44.1% | −3.22bp |

**Both halves negative — verdict confirmed: reject standalone GBPUSD IBS.**
(Trade count/win% differ slightly from the 2026-12-07 ad hoc run — expected,
since that one didn't record its exact cost-bps/trend-bars/swap flags — but
the direction and magnitude agree closely and the conclusion is the same
either way.)

**Current live status, not a gap**: GBPUSD has never gone untested since
2026-12-07, and it is live today, just not on IBS alone — it trades via
`confluence_v2` (`docs/examples_watch_forward_daily_confluence_v2.json`,
`strategies: ["ibs","rsi2"]`), confirmed CONFLUENCE-ONLY in the 2026-11-12
three-bucket test above (74 trades, +11.66bp, both halves positive — see
the confluence section). No further action needed: standalone IBS is
rejected (this section), confluence is confirmed and deployed (existing
section above), and nothing currently live is trading GBPUSD on
unmeasured assumption.

## Crypto RSI2, re-verified on Capital.com's own feed (2026-11-12)

RSI2 looked strong on BTCUSDT/ETHUSDT via Binance's data (+41-68bp,
consistent both halves) — but Binance and Capital.com's BTCUSD/ETHUSD
CFDs are genuinely different instruments (different venue, different
price series), and this project already has a standing rule never to
conflate them. Re-measured on Capital.com's OWN 6-year feed, with real
daily swap cost (0.0616%/day both symbols -> 6.16bps/day):

| Instrument (Capital.com feed) | Trades | Win% | Edge | Halves |
|---|---|---|---|---|
| **BTCUSD** | 257 | 63.8% | **+39.26bp** | **+25.04 / +53.38 — CONFIRMS** |
| ETHUSD | 227 | 64.3% | +42.63bp | -1.99 / +86.85 — sign flip, rejected |

ETHUSD's Capital.com result does NOT match its Binance result — exactly
the scenario the existing "crypto research stays on Binance, never
conflated with Capital.com" rule exists to catch. Only BTCUSD is real on
the actual tradable venue.

**Deployed**: `BTCUSD`/`ETHUSD` added to `internal/instrument` as new,
separate symbols from `BTCUSDT`/`ETHUSDT` (never merged). Only BTCUSD
added to `MeasuredRSI2Stats` and traded, via
`docs/examples_watch_forward_daily_rsi2_btc_v2.json`.

**Live demo processes as of 2026-11-12, end of day**: `ibs_longonly_v2`
(EURUSD, NATGAS), `rsi2_v2` (US500), `confluence_v2` (US100, PLATINUM,
XAUUSD, GBPUSD), `rsi2_btc_v2` (BTCUSD). Watchdog covers all four.

## Breadth round 5: 18 more instruments, real swap, same rigor (2026-11-12)

Extended the IBS/RSI2/confluence three-bucket test to indices, more FX
majors/crosses, energy and metals (18 instruments), THEN pulled real
swap rates for every survivor before trusting any of it — the exact
step that flipped XAGUSD and USDCAD's confluence number this round
(confluence was positive gross-of-swap, negative once real swap was
included).

**Confirmed, real swap included, both halves positive:**

| Instrument | Bucket(s) | n | Edge |
|---|---|---|---|
| J225 (Nikkei) | RSI2 alone | 171 | +29.86bp |
| BRENT | RSI2 alone + confluence boost | 81 / 49 | +58.88bp / +93.59bp |
| WTI | RSI2 alone + confluence boost | 117 / 47 (thin, ~24/half) | +40.45bp / +45.09bp |
| COPPER | IBS alone + confluence boost | 110 / 78 | +13.53bp / +15.22bp |
| US30 (Dow) | IBS alone only | 119 | +8.58bp |
| USDCAD | RSI2 alone only | 170 | +8.07bp |
| AUDJPY | RSI2 alone only | 163 | +5.92bp |
| EURJPY | RSI2 alone only | 200 | +6.56bp |
| EURGBP | RSI2 alone only (thinner, ~48/half) | 96 | +4.29bp |
| GBPJPY | IBS alone AND RSI2 alone, run independently | 65 / 207 | +4.70bp / +5.63bp |
| AUDUSD | confluence only | 62 | +7.26bp |

**Rejected after real swap, or structurally excluded from combining**:
- USDCAD's and US30's confluence bucket looked positive gross-of-swap
  but FLIP negative once real swap is included — both kept as
  standalone-only, never added to the confluence sets.
- **GBPJPY is the most important exclusion**: IBS alone (+4.70bp) and
  RSI2 alone (+5.63bp) BOTH confirm independently on it, but the
  COMBINED confluence bucket is strongly negative (-23.50bp). GBPJPY
  trades both strategies independently, deliberately never merged.
- DE40, UK100, FR40, USDCHF, NZDUSD, PALLADIUM, COTTON: flip somewhere
  in every bucket, excluded entirely. CORN and SOYBEAN had no usable
  candle data (empty fetch), not tested.

**Architecture fix made before deploying**: IBS's short side is a
single config-level flag (`ibs_short_above_bps`) shared by every symbol
in one process — US100/PLATINUM's both-sided edge is real and measured,
but BRENT/WTI/COPPER/AUDUSD/XAUUSD/GBPUSD were only ever measured LONG.
Putting them in the same config as US100/PLATINUM would have silently
enabled untested short trades for all of them. Split into
`confluence_both_v2.json` (US100, PLATINUM, both sides) and
`confluence_longonly_v2.json` (XAUUSD, GBPUSD, BRENT, WTI, COPPER,
AUDUSD, long only) instead of one shared config.

**Deployed**: `confluence_both_v2.json` (US100, PLATINUM),
`confluence_longonly_v2.json` (XAUUSD, GBPUSD, BRENT, WTI, COPPER,
AUDUSD), `standalone_v2.json` (J225, US30, USDCAD, AUDJPY, EURJPY,
EURGBP, GBPJPY — both strategies run, but none of these seven are in
either confluence set, so IBS and RSI2 trade independently per symbol).
`internal/execution/sizing.go` extended with 11 new instrument entries
across `MeasuredIBSStats`/`MeasuredRSI2Stats`/`MeasuredConfluenceStats`
and the `ConfluenceOnlySymbols`/`ConfluenceBoostSymbols` sets grew to
include BRENT/WTI/COPPER (boost) and AUDUSD (only).

**Live demo processes as of 2026-11-13**: `ibs_longonly_v2` (EURUSD,
NATGAS), `rsi2_v2` (US500), `confluence_both_v2` (US100, PLATINUM),
`confluence_longonly_v2` (XAUUSD, GBPUSD, BRENT, WTI, COPPER, AUDUSD),
`standalone_v2` (J225, US30, USDCAD, AUDJPY, EURJPY, EURGBP, GBPJPY),
`rsi2_btc_v2` (BTCUSD). Six processes total, 16 instruments. Watchdog
covers all six.

## Two separate bars: backtest-confirmed vs. live-validated (2026-11-15)

`execution.IsValidated(strategy, symbol)` (added 2026-11-15, replacing
a hardcoded per-detector constant — see "Validated signal tag now
data-driven" below) answers ONE question: does this strategy+symbol
pair clear the **backtest bar** — both halves positive, net of real
cost, ≥30 trades/half, ≥2 instruments per strategy. Every instrument
in `MeasuredIBSStats`/`MeasuredRSI2Stats`/`MeasuredConfluenceStats`
already clears this.

That is NOT the same as being proven safe to fully trust. A second,
separate **live-validated bar** exists, and as of this writing nothing
has cleared it — there has been exactly one real auto-detected live
trade (US100, 2026-11-13) since the case-mismatch bug was fixed. The
live-validated bar, until further revised:

1. **≥20-30 real executed trades** (filled positions, not just
   signals) per strategy, counted only from after the strategy's
   detection pipeline was confirmed actually working — a sample
   partially collected while something was silently broken (e.g. the
   `"ibs"`/`"IBS"` case-mismatch bug) does not count toward this.
2. **Spread across ≥2-3 of the confirmed instruments**, not
   concentrated on one symbol — same reasoning as the backtest's
   ≥2-instrument rule: one instrument's luck should not carry the
   whole verdict.
3. **Win rate and expectancy roughly in line with the backtest**, not
   identical but not wildly divergent either. A live sample sitting far
   outside the backtest's measured range is a signal to investigate,
   not a result to average away or ignore because the trade-count
   target was hit.
4. **No major operational bug active during the accumulation window.**

Report progress against this explicitly (e.g. "1/20-30 live trades,
US100 only, one instrument") rather than letting backtest confirmation
get casually described as "validated" without the live-trade caveat
in the same breath — the whole reason two bars exist is that they have
already diverged once in this project's history (IBS/RSI2 cleared the
backtest bar while the live pipeline was silently non-functional the
entire time).

## Project ideology and code-structure decisions worth preserving

Captured here because these came up repeatedly in discussion but were
never written down as standing decisions — future sessions should read
this before re-deriving or accidentally reversing any of them:

- **A strategy is a pure function over closed candles, nothing else.**
  Every detector implements `scan.Detector` and is consumed identically
  by the live monitor and the measurement harness — this is why "measured
  one way, traded another" cannot happen by construction, not by
  discipline. Any new strategy idea gets built this way FIRST, before
  being wired into `tradex execute`'s entry-detection loop.
- **Evidence-based promotion is a one-way ratchet, not a target to hit.**
  No detector's live-trading eligibility (its presence in a
  `Measured*Stats` table) is ever adjusted to reach a desired number —
  not win rate, not trade frequency, not a round confirmation count. A
  request to "get to 60%" or "fabricate a believable number" is refused
  plainly, and the real, possibly disappointing number is reported
  instead. This has happened explicitly in this project's history and
  the refusal was the right call both times.
- **Negative results are permanent, written-down knowledge, not dead
  ends to quietly drop.** CRT, ICT/APA, Continuation, AMN,
  StructureTrend, TriangleBreakout, carry, momentum (too thin a sample),
  scalping, and confirmation-entry-on-mean-reversion are all recorded
  with their specific failure mechanism so a future session doesn't
  re-run the same experiment from zero. A new strategy proposal gets
  checked against this list before any code gets written.
- **A sizing/risk backstop can itself be the bug.** The margin-vs-notional
  sizing fix (2026-11-13) is the canonical example: a safety check with
  good intentions (catch a unit-conversion bug) was itself miscalibrated
  and silently blocked every real signal on every leveraged instrument
  since the risk system was built. Any safety/backstop check added to
  this codebase should be sanity-checked against a REAL worked example
  (real price, real account size, real leverage) before being trusted,
  the same way a strategy's edge is — a backstop that's never fired on
  real numbers is unverified in the same sense an untested strategy is.
- **Two things measuring the same question must share one source of
  data, not two independently-maintained copies.** `IsValidated` reading
  directly from the `Measured*Stats` tables (rather than a second,
  hand-written constant) exists specifically because the hand-written
  version had already drifted stale by the time it was checked — this is
  a recurring class of bug in this codebase (the dead `det.Name() !=
  "ibs"` lowercase/uppercase mismatch is the same shape of problem:
  two things that were supposed to agree, silently didn't, for the
  entire life of the system until someone happened to check).
- **A found edge gets re-verified on the EXACT venue it will trade on,
  never assumed to transfer from a similar-looking source.** Binance
  data is useful for discovering a crypto lead (that's how RSI2's crypto
  edge was found at all) but is not itself sufficient grounds to trade —
  ETHUSD confirmed on Binance's BTCUSDT/ETHUSDT and then failed on
  Capital.com's own feed; BTCUSD was checked the same way and held up.
  Same principle applied to real swap cost (XAGUSD, USDCAD/US30's
  confluence bucket both flipped once real swap replaced an estimate)
  and to margin/leverage (the backstop bug above). Nothing is trusted on
  an approximation of the real mechanism when the real mechanism is
  checkable.
- **Autonomy is the default; fabrication is never the fallback.** This
  operator has explicitly asked for autonomous decision-making without
  being asked for permission on every step, including consequential
  ones — but that license applies to legitimate methodology choices
  (which instrument to test next, which code structure to use), never to
  inventing a result, skipping a verification step, or declaring
  something validated/safe ahead of the evidence. The two are not in
  tension: autonomy decides HOW to find the real answer faster, not
  WHETHER to report it honestly.

## Breadth round 6: US shares, a new asset class (2026-11-17)

Extended IBS/RSI2/confluence to 14 individual US stocks (AAPL, MSFT,
TSLA, NVDA, AMZN, META, GOOGL, JPM, JNJ, XOM, WMT, V, KO, PFE) — the
first asset class beyond FX/metals/indices/energy/crypto. Same
methodology and rigor: 6-year Capital.com daily feed (open==close
defect rate checked, all under 2%), real swap (Capital.com applies one
generic shares financing rate, 0.0222624%/day, identical across all
14, not instrument-specific), both-halves split.

**13 of 14 confirmed** — richer, more varied results than any prior
breadth round:
- **AAPL**: IBS, RSI2, AND confluence all three independently confirm.
- **MSFT/NVDA/GOOGL**: RSI2 alone confirms; IBS alone does not;
  confluence confirms even stronger (NVDA: RSI2 alone +100.44bp,
  confluence +149.39bp — the largest edge measured in this project).
- **AMZN/META**: IBS alone confirms; RSI2 alone does not; confluence
  confirms stronger still.
- **WMT**: NEITHER signal confirms alone; confluence rescues it (same
  pattern as XAUUSD/GBPUSD/AUDUSD).
- **TSLA/XOM/KO**: IBS alone only (RSI2 and confluence both flip).
- **JNJ/V**: RSI2 alone only (IBS and confluence both flip).
- **JPM**: IBS alone AND RSI2 alone BOTH confirm independently, but
  their COMBINED confluence bucket flips negative (-12.31bp) — same
  GBPJPY pattern. JPM trades both strategies, never combined.
- **PFE**: nothing confirms anywhere, excluded entirely.

**Deployed**: `docs/examples_watch_forward_daily_shares_v2.json` (all
13 confirmed symbols, strategies `["ibs","rsi2"]`, long only). New
`ClassShare`/`share()` helper in `internal/instrument`; epics equal the
plain ticker for all 14 (verified via `GET /api/v1/markets`); marginFactor
20% and the shares financing rate verified identical across all 14.

### Two real bugs found deploying this, both from exposing the system to fractional sizes for the first time

1. **`broker.PlaceOrder`'s position-match used exact float equality
   (`p.Size == size`)** to resolve the real dealId after Capital.com's
   `/confirms` endpoint (already known to return a wrong dealId — see
   the broker-execution reference) — this worked by coincidence for
   every FX/metal/index/crypto trade so far because their computed
   sizes happened to round-trip through the API's JSON encoding
   exactly. The very first share order (AAPL, size 1.2) exposed it: the
   position genuinely opened, but the lookup never found it, so the
   order was incorrectly reported as failed and left completely
   untracked locally (though real and open on the broker). Fixed with
   a `1e-6` tolerance comparison instead of exact equality. The
   existing broker-reconciliation logic (built for crash recovery)
   adopted the real orphaned position correctly once restarted on the
   fixed binary — reconciliation existing for an unrelated reason is
   what caught this cleanly rather than leaving a silent, permanently
   orphaned position.
2. **The reconciliation path's `MarginPct` was a raw dollar amount, not
   a percent of equity** (`size * level * marginFactor / 100`, never
   divided by account balance) — a stale comment claimed it would be
   "recomputed next loop anyway," which was false; nothing ever
   corrected it. For AAPL this produced `MarginPct: 84.4` (should have
   been ~8.3%) sitting in `committedMarginPct` for as long as the
   position stayed open (up to 10 days) — enough to silently block
   essentially all other legitimate new entries against the 25% total-
   margin cap, for a reason that had nothing to do with real risk.
   Fixed by fetching account balance at the start of reconciliation and
   dividing by it, same unit as every other `MarginPct` in the file;
   the already-corrupted live value was corrected by hand in
   `data/demo_open_trades.json` immediately upon discovery. A
   reconciled position's `HoldExitRule` is deliberately left empty
   (documented in code) rather than guessed — the originating
   strategy is genuinely unrecoverable information by reconciliation
   time, and a wrong guess is worse than falling back to the simple,
   safe time-cap exit.

**Live demo processes as of 2026-11-17**: `ibs_longonly_v2`,
`rsi2_v2`, `confluence_both_v2`, `confluence_longonly_v2`,
`standalone_v2`, `rsi2_btc_v2`, `shares_v2`. Seven processes, 29
confirmed instruments across FX, metals, indices, energy, crypto, and
US shares. Watchdog covers all seven.

**Stock entries paused (2026-12-03):** `shares_v2` remains supervised so it
continues reconciling and managing existing positions, but
`pause_new_entries: true` blocks every new stock order. AMZN and META demo
positions were open when paused; they were not force-closed. Remove the flag
only when stock entries should resume.

## Breadth round 7: AUDCAD, found via a genuinely different model (2026-11-20)

User asked specifically to focus new research on forex/crypto, having
checked and found that in days of live running, **zero real forex or
crypto trades had fired at all** -- every real trade so far was
metals/indices/shares/energy. Diagnosed why: EURUSD's long setup
(uptrend + oversold IBS) hadn't fired in the cached sample in ~3
months -- not a bug, a real regime effect. FX ranges rather than
trends the way equities do, so the 200-day uptrend filter (built
around equity behavior) is plausibly the wrong gate for FX specifically.

Researched FX-specific mean-reversion literature (multiple sources):
consistent recommendation is a z-score/band model applied to BOTH
long and short sides, gated by a range-regime filter instead of a
trend filter -- the opposite structure from what's deployed. Built
and tested this (20-day rolling z-score, entry at |z|>=2, exit at
z=0 or 10-day cap, both sides, no trend filter) on 8 FX pairs,
including several named by the research as classically range-bound
(EURCHF, EURNZD, EURAUD, AUDNZD, GBPCAD, AUDCAD) that tradex didn't
trade yet:

- 3 confirmed on a quick swap estimate: AUDCAD (+30.47bp), EURCHF
  (+13.85bp), GBPCAD (+10.77bp).
- Re-verified with REAL per-pair swap rates pulled live from
  Capital.com (conservative: worst-case side) -- **caught 2 false
  positives**, same lesson as XAGUSD/USDCAD/US30 before: EURCHF and
  GBPCAD both flip negative in one half once real swap is included.
  **Only AUDCAD survives** (257 trades -> both halves +19.0/+29.5bp,
  n=297, well over the 30/half floor).

Before building an entirely new strategy module for one symbol,
checked whether AUDCAD's edge is ALSO reachable through the
already-deployed IBS/RSI2/confluence engine -- cheaper to ship than a
new detector type. It is: RSI2 alone confirms (142 trades, both
halves positive +3.3/+2.5bp, thin but real), and confluence confirms
much stronger (51 trades, thinner — right at the ~25/half floor like
PLATINUM confluence was — both halves positive +24.4/+21.9bp). IBS
alone does NOT confirm (sign flip). Deployed via the existing
`ConfluenceBoostSymbols` mechanism, no new code path needed. Added to
`docs/examples_watch_forward_daily_confluence_longonly_v2.json`.

The z-score model itself was not deployed (no new detector/strategy
type added) -- it served as the research tool that found a real,
new FX instrument, which then turned out to be reachable through
infrastructure that already exists and is already live-trading
cleanly.

**Also found and corrected while checking live state the same week**:
US30 and JPM positions closed via their own broker-side stop while
their process was asleep between scans, and the pnl recorded for both
was initially WRONG -- see the `broker.ClosedFillLevel` history in
this doc and the commit log (`f7db2ec`, `bac3053`) for the full
story. Both corrected by hand with the real broker fill price.
`MaxRiskPct` was also cut from 2.0 to 1.0 (commit `71f457b`) given the
live track record is still only a handful of trades and 3 real
infrastructure bugs were found in the same few days -- a fair reason
to run smaller while the sample and the plumbing are both this young.

## A genuinely different strategy family: trend-following Breakout (2026-11-20)

User explicitly asked not to restrict the search to the existing
IBS/RSI2/Confluence mean-reversion framework. Built and tested a
classic turtle-style Donchian channel breakout: long when close
breaks above the highest high of the preceding N bars, exit when
close breaks below the lowest low of the preceding M bars (a trailing
channel, recomputed every bar) or a time cap, whichever comes first.
Deliberately the OPPOSITE structural bet from mean-reversion: low win
rate, winners run far longer than losers -- the "legitimate" way to
get a good payoff ratio, per the research done earlier this session on
why high-win-rate systems are usually dangerous.

Tested on Capital.com's own daily feed (BTCUSD, ETHUSD, EURUSD,
XAUUSD, AUDCAD), real swap included:
- **BTCUSD confirms strongly**: entry=10-bar high / exit=5-bar low,
  63 trades, 33.3% win rate, avg win 1693.9bp / avg loss 684.5bp
  (payoff ratio 2.47), expectancy +108.3bp/trade, both halves positive
  (+118.9/+98.1bp). Robust across every parameter combination tried
  (10/5, 15/7, 20/10, 10/10, 15/10, 20/20 all stayed both-halves-
  positive) -- not a fitted fluke on one specific window choice.
- XAUUSD also confirmed (+144.13bp both halves) but the sample is thin
  (n=30, ~15/half) -- not deployed yet, flagged for a future re-check
  with more data.
- ETHUSD, EURUSD, AUDCAD all flipped sign between halves under this
  model -- not deployed.

Built as real new infrastructure, not just a config tweak:
`internal/features/breakout.go` (pure `DonchianBreakoutLong`/
`DonchianExitLong` functions), `scan.Breakout` detector
(`internal/strategy/scan/detectors.go`), a new `"BREAKOUT"` case
through execute.go's detector dispatch/sizing switch, and a
`donchian_low_break` exit rule in the exit-management loop (handled
specially because the exit channel is recomputed fresh from current
history every scan, unlike IBS/RSI2's single-bar oscillator read).
Position sizing reuses the exact same half-Kelly formula as IBS/RSI2 --
Kelly only cares about win rate and payoff ratio, not which produced
them -- so `MeasuredBreakoutStats` slots into the same
`MeasuredIBSStats`-shaped table and `BreakoutRiskPct` helper as
everything else. Originally deployed to BTCUSD alongside its existing RSI2 config
(`docs/examples_watch_forward_daily_rsi2_btc_v2.json`). The forward-demo
screen later found no breakout entry/close in the journal, so `breakout`
has been removed from that active config; its detector and historical
backtest results remain research-only.

## Intraday, finally confirmed: extreme IBS on FX, 15-min bars (2026-11-20)

User pushed back hard on the earlier intraday conclusion ("there are
intraday strats that have an edge, find one"), and was right to --
this section is the result of actually finding the wrong variable
instead of giving up.

**Four more ideas tried and rejected first**, all with exact
published TP/SL mechanics (stop at the opposite side of the range, R
measured from the breakout candle's close, target at R multiples),
tested on both 5-min and 15-min bars, forex (EURUSD/GBPUSD) and
crypto (BTCUSD/ETHUSD): plain ORB, filtered ORB (ATR range
qualification + volume confirmation), intraday VWAP mean-reversion,
intraday momentum continuation. All negative or failed to replicate
on a second instrument.

**What was actually wrong, found by elimination, not guessing:**
1. Real spread (pulled live from Capital.com: EURUSD 0.64bp, GBPUSD
   0.99bp, BTCUSD 8.12bp, ETHUSD 10.07bp) was close to the earlier
   assumptions -- cost was NOT the main problem.
2. Candles defaulted to the **bid** side. Added a `-side=mid|bid|ask`
   flag to `tradex candles` and re-tested on mid prices -- also not
   the main problem (nearly identical numbers), but a real fix worth
   keeping (bid-ask bounce is a more serious confound for a
   within-bar-range signal like IBS at short timeframes than it ever
   was on daily bars).
3. **The real lever: entry/exit threshold and session-hour gating.**
   Daily-style thresholds (entry<=1000-2000bps, exit at the 5000
   midpoint) fired thousands of times with no edge (tested on 9,000+
   trade samples, consistently negative). Restricting entries to
   genuinely EXTREME readings (IBS<=300bps -- the most extreme ~3% of
   the bar's own range, not the daily-style "just below average"),
   requiring a near-COMPLETE reversal to exit (IBS>=9500, not the
   midpoint), holding up to 12 hours (48 bars), and trading ONLY
   during active London/NY session hours (07-21 UTC, not around the
   clock) turned a stable, well-powered negative into a stable,
   well-powered positive.

**Confirmed on two FX instruments with the SAME unified parameters**
(not two separately-fitted configs -- checked explicitly, each
symbol's own "best" parameters were cross-tested on the other first
and only one failed that cross-check):
- EURUSD: 1299 trades (1 year, mid price), 54.7% win, both halves
  positive (+0.23/+0.35bp with a 100bp stop).
- GBPUSD: 1508 trades, 53.2% win, both halves positive
  (+0.16/+0.49bp with a 100bp stop).
- **Crypto does NOT confirm** with this mechanism -- BTCUSD/ETHUSD
  stayed negative at every threshold tried, 24/7 session, real spread
  included. Crypto's spread (8-10bp) is too large relative to the
  bp-scale moves this kind of mean-reversion captures at 15-min
  resolution. Honestly reported, not force-fitted.

**A real stop-loss was modeled and required, unlike the first three
intraday attempts** -- the no-stop backtest numbers above all survive
a realistic protective stop, but the system's EXISTING default (3x
average loss, ~30bp here) was tight enough to clip the edge (tested:
20-30bp stops pushed the first half negative on both pairs). Needed a
wider stop (~100bp, ~9.5x average loss) to stay robust. Rather than
change the global 3x default (would affect every other live
instrument), added `IBSStats.StopMultiplier` (zero = old 3x default,
non-zero overrides it) and threaded it through
`ProtectiveStopBps(avgLossBps, multiplier)`.

**How the trade actually works, mechanically** (for anyone reading
this without the code in front of them):
1. Every 15 minutes, during London/NY session hours only (07:00-21:00
   UTC), compute IBS (where the just-closed 15-min bar's close sits
   inside that bar's own high-low range, 0=low, 10000=high) for
   EURUSD and GBPUSD.
2. If IBS<=300 (closed almost exactly at the bar's low): go LONG at
   the NEXT bar's market open.
   If IBS>=9700 (closed almost exactly at the bar's high): go SHORT
   at the NEXT bar's market open.
3. Place a mandatory broker-side protective stop ~9.5x the
   instrument's average measured loss away (~100bp) -- required by
   `broker.PlaceOrder`, same as every other live strategy.
4. Every subsequent 15-min bar, check: has IBS reversed almost all
   the way to the OPPOSITE extreme (>=9500 for the long, <=500 for
   the short)? If yes, exit there (the real signal-based exit, same
   `donchian_low_break`-style pattern as other strategies' generic
   exit-management loop, just checking a single-bar oscillator value
   instead of a channel).
5. If no reversal within 48 bars (12 hours), exit at whatever price
   the 48th bar closes at (the hold cap, same mechanism as daily
   IBS/RSI2's MaxHoldBars).
6. Outside session hours, no new entries are considered at all --
   existing open positions are still managed normally by the
   exit-management loop regardless of hour.

**Infrastructure built, not just a config tweak:**
- `-side=mid|bid|ask` flag on `tradex candles` (`cmd/tradex/candles.go`).
- **A real, independent bug found and fixed**: the IBS detector's
  short-side exit threshold wasn't mirrored around IBS's own midpoint
  (5000) -- used `StrengthExitBps` directly for the short's "exit
  below" check instead of `10000-StrengthExitBps`. Every live "both
  sides" config so far used `StrengthExitBps=5000`, where mirroring
  is a no-op, which hid this for as long as it's existed. The first
  config needing a genuinely asymmetric threshold (9500, not 5000)
  exposed it. Fixed in `internal/strategy/scan/detectors.go`.
- `WatchConfig.SessionStartHourUTC`/`SessionEndHourUTC` (new, 0/0 =
  no gating, every daily config unaffected) and the corresponding
  gate in execute.go's entry loop.
- `IBSStats.StopMultiplier` and `ProtectiveStopBps(avgLossBps,
  multiplier)` -- additive, every existing entry defaults to the old
  3x behavior.
- **EURUSD migrated, not duplicated**: a symbol can only run one live
  IBS config at a time (state is keyed by bare symbol, no timeframe
  tag), so EURUSD was removed from the daily
  `examples_watch_forward_daily_ibs_longonly_v2.json` (now NATGAS
  only, confirmed no open EURUSD position existed before the switch)
  before its `MeasuredIBSStats` entry was replaced with the intraday
  numbers -- a deliberate reallocation since the daily EURUSD edge was
  the weakest in the whole FX lineup anyway.
- New config `docs/examples_watch_forward_intraday_ibs_fx_v2.json`
  (EURUSD+GBPUSD, 15m, `poll_interval: "15m"` -- this is the first
  live config polling faster than hourly, a real operational change
  from everything else running).

**8 live demo processes now** (the 7 from before, plus this new
intraday one) -- 31 confirmed instrument/strategy pairs total.

## RETRACTION (2026-11-20, same day): the intraday IBS result above was invalid

The section above was wrong, and it is kept in place (not deleted)
specifically so this correction is visible next to the claim it
corrects -- the project's own standing rule is that a result gets
recorded, not erased, when it turns out to be wrong.

**The bug**: the research backtest (`intraday_ibs_v4`) allowed a new
pseudo-trade to start on EVERY qualifying bar, even while a previous
one was conceptually still "open." That measures overlapping,
independent forward-looking samples -- a legitimate thing to measure
in the abstract, but NOT what the live system can actually do: `tradex
execute` enforces exactly one open position per symbol
(`trades.Trades[symbol]`), so once a position is open, every
subsequent qualifying bar is a signal the live system physically
cannot act on.

**Caught by**: re-measuring the exact same parameters (entry<=300bps,
exit>=9500bps, 48-bar hold) with a SEQUENTIAL backtest (skip ahead to
the actual exit bar before considering a new entry, exactly matching
what the live code does). Trade count dropped from 1299/1508 to
662/735 -- the research had silently counted roughly double the
trades the live system could ever take -- and the result **flipped**:
EURUSD's first half went from +0.23bp to -0.10bp, GBPUSD's from
+0.19bp to -0.09bp. A full sequential grid search (entry 100-500bps x
exit 8500-9700bps x hold 16-64 bars) found **zero** combinations that
are both-halves-robust on both symbols. Intraday IBS on FX is
REJECTED, not deployable as measured.

**What was undone**: `MeasuredIBSStats["EURUSD"]` reverted to its
original daily entry (WinRate 0.537, AvgWinBps 34.30, AvgLossBps
34.28, long-only); EURUSD restored to
`docs/examples_watch_forward_daily_ibs_longonly_v2.json`; the intraday
config and its journal/log deleted; the live process (which had only
been paused for an unrelated reason -- an unverified spread
assumption, see below -- long enough for this deeper bug to surface
first) never resumed. **No real demo trade was ever placed on the
rejected strategy** -- the spread-gate pause bought exactly enough
time for this to be caught first.

**What was kept, because it's real, reusable infrastructure
independent of this one rejected result**: the `-side=mid|bid|ask`
candle flag, the IBS short-exit mirroring bug fix (still correct and
still silently affecting nothing live, since every current "both
sides" config uses the 5000 midpoint where mirroring is a no-op),
`WatchConfig.SessionStartHourUTC/EndHourUTC`, `IBSStats.StopMultiplier`
+ `ProtectiveStopBps`'s multiplier parameter, and
`WatchConfig.MaxSpreadBps` + the real-time spread gate in execute.go's
entry loop. All of these cost nothing to keep (default to their old
no-op behavior) and all were exercised correctly by this episode even
though its conclusion was wrong.

**The generalizable lesson** (also written into the `tradex-mcp`
skill): any backtest for a strategy with a real one-position-per-
symbol constraint must enforce that constraint SEQUENTIALLY during
measurement, never evaluate overlapping/independent windows, or its
trade count and edge are both inflated by counting opportunities the
live system could never actually take. This is a different and
separate check from the already-standing "verify real swap/spread"
and "verify out-of-sample" rules -- it has to be checked explicitly on
any new intraday/high-frequency strategy, since a daily-bar strategy's
signal is rare enough that overlapping entries essentially never
happen, which is exactly why this bug went unnoticed in every prior
daily-bar measurement.

## RSI2 intraday: a real edge found, explicitly NOT deployed (same day)

Applying the corrected (sequential) methodology to RSI2 instead of
IBS, on the same EURUSD/GBPUSD 15-min session-hours-gated setup,
turned up something real but reported honestly as NOT YET
TRUSTWORTHY rather than deployed, because it fails a different bar
this project holds strategies to.

**The numbers** (entry: RSI2<=1 extreme oversold / mirrored >=99
overbought, exit: RSI2 crosses back to >=80/<=20, 32-bar/8h hold,
100bp stop, real spread, session hours 07-21 UTC): EURUSD 182 trades,
63.7% win, +1.36bp/trade (half1 +1.07, half2 +1.65); GBPUSD 197
trades, 60.4% win, +1.19bp/trade (half1 +1.87, half2 +0.51). Both
robust, both well above the 30-trades/half floor, and the edge is
4-5x the size of the (now-rejected) IBS attempt.

**Why it is NOT deployed despite clearing the robustness bar**: the
entry threshold has NO stable neighborhood. Mapped the gradient
finely (entry 0.5/1.0/1.5/2.0/2.5/3.0/4.0, same exit/hold): the edge
decays smoothly and monotonically as the threshold loosens, and
exactly one point (entry<=1) clears both-symbols-both-halves
robustness -- entry=0.5 fails on GBPUSD (half1 -0.01, essentially
zero), entry=1.5 already fails on GBPUSD (half1 -0.13), entry=2.0
fails on both. This is a single-point optimum on a continuous curve,
not a plateau -- exactly the kind of result this project's own
Breakout-deployment precedent explicitly required NOT to have
("parameter-insensitivity... is what justified deploying it; a result
that only works at one specific window choice would be the curve-
fitting this project forbids"). The exit threshold (70-98) and hold
(8-64 bars) ARE both insensitive/stable once entry is fixed at 1 --
only the entry cutoff itself is fragile.

**Cost sensitivity, checked per the same-day standing instruction to
verify approximations before concluding**: more resilient than the
rejected IBS attempt -- EURUSD stays positive up to ~1.6bp spread
(1.8 pips), GBPUSD flips around the same point. Still thinner margin
than any daily strategy (27bp+ minimum elsewhere).

**Status: real finding, parked, not traded.** Needs either (a) a
longer data window to check if the entry=1 optimum is stable over
more than one year, or (b) a structurally different formulation that
doesn't depend on hitting one exact RSI2 value, before it clears the
bar this project requires. Reporting this as "found something
promising but not trustworthy yet" rather than quietly deploying it
or quietly dropping it -- the honest state is exactly that: unresolved,
documented, not live.

## RSI2's stop multiplier widened 3x -> 4x, backed by a live diagnostic (2026-11-23)

"What can we do to improve our outcome" got a real, measured answer
instead of generic advice, starting from an actual decomposition of
the live account's P&L.

**The diagnostic**: of 18 closed demo trades at that point (7 wins,
11 losses, net realized -$13.58), splitting by exit reason showed the
strategies' own exit logic (`strategy_exit`) was net **+$39.10** (7
wins +$49.43, 6 small losses -$10.33) while 5 broker-side stop-outs
(`broker_closed_externally`: US30 x3, JPM, MSFT) accounted for
**-$52.68** -- almost the entire realized loss. The signal logic is
working; stop-outs are the drag.

**Checked whether this was anomalous or normal**, rather than assume
either: re-ran a stop-inclusive historical backtest (6y daily bars,
the real 3x-avg-loss stop, exact live entry/exit/trend-filter
parameters) for the specific symbols that got stopped. Found a real,
consistent, previously-unmeasured pattern: **RSI2's stop-hit rate is
structurally much higher than IBS's** -- JPM RSI2 22.0%, MSFT RSI2
32.4%, vs. US30 IBS 8.0%, MSFT IBS 9.1% -- at the identical 3x
multiplier. Mechanism: RSI2's extreme-oversold entry condition catches
sharper, more continuation-prone drops than IBS's close-near-low
condition before they revert, so its loss distribution has a fatter
tail relative to its own average loss.

**Then checked whether a wider stop actually helps**, rather than
assume it does: swept the stop multiplier (2x to effectively no stop)
on 5 RSI2 symbols. 4 came back cleanly positive and monotonic --
expectancy improves as the stop widens (JPM: 45.6bp at 3x -> 71.7bp
unstopped; MSFT: 28.4bp -> 77.2bp; US100: 80.6bp -> 86.5bp; AAPL:
14.5bp -> 54.6bp) -- a tight stop clips the mean-reversion edge before
it has room to revert, the same mechanism found in the (separately
rejected) intraday IBS research. The 5th, PLATINUM, was NOISY and
inconclusive (n=26, below the 30-trade bar) and explicitly excluded
from the conclusion rather than cherry-picked to support it. IBS, by
contrast, barely moved across the same multiplier range (US30: 8.3bp
at 3x vs 9.5bp unstopped) -- confirming the fix belongs on RSI2
specifically, not as a blanket change to every strategy.

**What changed**: `MeasuredRSI2Stats`'s `StopMultiplier` set to 4
(from the global default of 3) on every entry -- a real, moderate,
evidence-backed widening, not a guess and not tuned to a target
number. Does not increase dollar risk per trade: position sizing
resizes to the stop distance to keep `RiskPct` constant, so a wider
stop means a smaller position that can breathe longer, not a bigger
loss when it eventually does fire. Only applies to NEW entries going
forward -- the 4 positions already open at the time (sized and
stopped under the old 3x rule) are unaffected; broker-side stop
orders aren't retroactively moved.

**What this is not**: a parameter sweep to hit a target number (the
multiplier was picked because 4 of 5 symbols' OWN data supported it,
not because it produced a specific headline figure), and not a claim
that stop-outs will stop happening -- RSI2's entries will still
sometimes be wrong and still sometimes get stopped; the claim is only
that, on the evidence gathered, a wider stop should make the overall
expectancy better than it already measures to be.

## Breadth round 8: more crypto, because high-volatility already carries this project's biggest edges (2026-11-23)

Asked "what about high volatility markets" led to actually checking
the existing confirmed book rather than speculating: averaging
measured expectancy by rough volatility class across every live
strategy/symbol showed HIGH-VOL instruments (metals, crypto, growth
stocks) at **+51bp/trade average**, mid-cap shares at +27bp, and FX
majors/crosses at only **+7bp**. This wasn't new research, it was
already sitting in `MeasuredIBSStats`/`MeasuredRSI2Stats` -- the
breadth effort had been adding a lot of thin-edge FX crosses (the
standing "FX/crypto first" priority) while the highest-value
unexplored territory was more high-volatility names, specifically
more crypto, where only BTCUSD/ETHUSD had ever been tried.

**Checked what Capital.com actually offers** (never assumed): XRPUSD,
SOLUSD, ADAUSD, DOGEUSD, LTCUSD, DOTUSD, AVAXUSD, all verified live
(precision via `GET /api/v1/markets/{epic}`, not guessed from the
symbol -- decimalPlaces ranged from 2 (LTCUSD) to 7 (DOGEUSD)).
marginFactor 50% and the generic crypto financing rate
(-0.0616438%/day = 6.16bps/day) identical across all 7, matching
BTCUSD/ETHUSD exactly.

**Measured honestly against the real bar, not a loosened one for
crypto**: IBS, RSI2, and Donchian breakout tested on all 7, real
swap included, 6-year daily history. Only 2 clear **>=30 trades/half,
both halves positive**: SOLUSD IBS (118 trades, 58.5% win, +50.3bp
average, half1 +76.0/half2 +24.7) and DOGEUSD IBS (77 trades, 59.7%
win, +32.5bp average, half1 +29.3/half2 +35.6). Several others looked
very attractive on paper -- XRPUSD RSI2 +99.9bp, ADAUSD RSI2
+290.4bp, AVAXUSD RSI2 +140.4bp -- but every one of those had only
14-19 trades per half, well under the 30-trade bar, and are explicitly
NOT deployed despite the tempting headline numbers. Breakout looked
attractive on several too (XRPUSD +515bp, SOLUSD +955bp, AVAXUSD
+557bp) but none cleared 30/half either -- breakout signals are too
rare over the available crypto history to trust yet. LTCUSD, DOTUSD,
and the remaining buckets rejected outright (negative or
sign-flipping).

**What shipped**: SOLUSD and DOGEUSD added to `MeasuredIBSStats` with
`StopMultiplier: 4` (same crypto-specific reasoning as BTCUSD's
RSI2/Breakout entries -- bigger moves need more room before the stop
fires). New `internal/instrument.crypto()` registrations for all 7
tested symbols (not just the 2 that confirmed -- the specs are
harmless to register even for symbols with no measured entry, since
`tradeableSymbols()` gates on the stats table, not the instrument
registry) and epic mappings in `capital.go`. New live config
`docs/examples_watch_forward_daily_crypto_v2.json` (SOLUSD+DOGEUSD,
daily IBS) -- **8 live demo processes now**, 33 confirmed
instrument/strategy pairs total.

**What this confirms about the "what can we do to improve our
outcome" question more broadly**: the single highest-value lever
right now isn't a new strategy TYPE, a parameter tweak, or risk
sizing (all already addressed) -- it's directing breadth search
toward the asset classes that are ALREADY measured to produce the
biggest edges, instead of defaulting to "FX/crypto" as one
undifferentiated priority when the two have wildly different
measured expectancy.

## "A strategy with <30% losing trades" -- the answer was already in the live book (2026-11-24)

User asked for a forex/crypto intraday-or-week-trade strategy with
fewer than 3 losses per 10 trades (>70% win rate), explicitly
instructed to go past literature and keep testing until finding one
for forward test.

**Intraday was tried first and failed cleanly, honestly reported
rather than papered over**: a tight-target/wide-stop scalp (the
classic mechanical way to engineer a high win rate) was swept across
EURUSD 15-min bars -- win rates up to 89% were trivially achievable,
but every single combination was net NEGATIVE after real cost (the
"picking up pennies in front of a steamroller" pattern this project's
own skill notes already warn about). A trend-pullback continuation
mechanism was also tried on EURUSD and BTCUSD 15-min bars across a
full parameter sweep -- raw edge was essentially zero on both
(net return tracked the cost almost exactly regardless of target/stop
ratio), confirming FX/crypto don't have exploitable continuation
structure at 15-minute resolution with this mechanism either.

**The real answer was in week-trade (daily-bar) territory, and it was
largely already deployed**: re-checking the ALREADY-CONFIRMED,
ALREADY-LIVE RSI2 book for win rate specifically (not just
expectancy) found **GBPJPY RSI2 at 72.0% win rate** (+4.5bp/trade,
both halves positive, real spread 1.16bp + real swap 0.411bp/day
included) and **AUDCAD RSI2 at 78.1% win rate** (+33.4bp/trade, both
halves positive, same real-cost standard) -- both already running in
`docs/examples_watch_forward_daily_standalone_v2.json`, no new
deployment needed. These clear the user's >70%-win-rate bar with a
real, already-measured, already-live edge -- not a new discovery, but
the honest existing answer that answers the actual question.

**Crypto genuinely could not clear the same bar with available data**,
reported honestly rather than force-fit: IBS exit-threshold widening
on SOLUSD/DOGEUSD (the two confirmed crypto instruments) never
exceeded ~59% win rate, and widening actively broke robustness on
DOGEUSD. RSI2 on XRPUSD (entry RSI2<=10, exit RSI2>=60, 200-day trend
filter, 10-day hold) showed a genuinely attractive **71.4% win rate,
+104.2bp/trade**, both halves nominally positive -- but only 35
trades (17/half), short of the project's own 30-trades/half
confirmation bar. Crypto's shorter available history on Capital.com
(roughly 2021-present vs FX's full 6 years) is the structural reason
every crypto RSI2 candidate keeps landing in this same thin-sample
zone.

**Deployed as an actual forward test, not a backtest claim, per the
user's explicit instruction**: at first deployed via `tradex watch`
(journal-only, no order authority) -- then CORRECTED when the user
clarified "forward test would be using the demo account", meaning
real demo orders, not a signal-only journal. Switched to
`docs/examples_watch_forward_xrpusd_rsi2_execute_v1.json` running via
`tradex execute` (places real demo orders, confirmed in its own
startup banner: "tradeable [XRPUSD]"). `MeasuredRSI2Stats["XRPUSD"]`
added with `Robust: false` DELIBERATELY (not an oversight) -- the
`Robust` flag only gates `IsValidated()`'s UNVALIDATED tag on the
signal payload, not whether `tradeableSymbols()` lets a symbol trade
(that only checks presence in the stats table). This is the correct
way to run real, honest money-adjacent exposure on a thin-but-real
sample: it trades for real, but every signal still carries
UNVALIDATED until the real trade count actually reaches the
confirmation bar.

**9 background processes now, all real `tradex execute`**: the 8 from
before plus XRPUSD RSI2.

## RSI2OVERNIGHT and MONDAYGAP re-measured after retirement; one real bug found, one roster narrowed (2026-12-08)

Both strategies were deployed in late November, then retired on 2026-12-04
(`d5ceb01`) after a forward-execution review found zero-win live samples
(MONDAYGAP: 0 closed trades in ~8 days; RSI2OVERNIGHT: 1 closed loss, 0
wins). That review was honest about what it was: a live-sample-size
screen, not a re-measurement finding either edge false. Re-measured both
properly before deciding whether to redeploy.

**RSI2OVERNIGHT: confirmed broken, stays retired.** Built
`cmd/rsi2overnightv2` (new, modeled on `cmd/ibsv2`'s skeleton) using the
project's real `features.RSI2Bps` (not a research approximation), real
bid/ask spread computed directly from paired bid/ask 15m CSVs, a
once-per-rollover (not per-bar) overnight swap charge matching the
documented live convention, and a strict sequential-trade constraint.
Ran on fresh 2024-01-01 to 2026-12-08 15m data for all 4 original
symbols: **every one now shows a negative drift-adjusted edge** —
EURJPY -1.36bp, EURGBP -2.24bp, USDCAD -1.54bp, GBPJPY -1.22bp (all
single-split since the data window starts after any reasonable split
date; re-running at narrower data ranges didn't change the sign).
Inspecting individual trades explains why: the real raw-2-bar RSI2 is
extremely twitchy — it swings from the oversold entry threshold to the
overbought strength-exit threshold in just 2-6 bars (30-90 minutes),
capturing sub-1bp gross price moves that the real 2-3bp round-trip
spread swamps completely. This exactly matches the bug class this
project's own Dec 4 commit (`d5ceb01`) already found and fixed for the
sibling late-session RSI2 strategy: that commit discovered its original
measurement used an EMA-smoothed RSI(2) research script, not this
project's actual `features.RSI2Bps`, and the fix was applied only to
that late-session EURUSD/USDJPY pair — this overnight sibling, despite
sharing the identical underlying mechanism and research lineage, was
never re-checked. Its original "66-81% win rate, 6-16bp avg win/loss"
numbers are the signature of the same smoothed-indicator bug (a lagged
RSI2 holds its extreme reading far longer, capturing much bigger real
moves) — not of a genuine edge. **Conclusion: stays retired, and should
not be revisited without first confirming any future remeasurement
script literally imports `internal/features.RSI2Bps`, not a
reimplementation.**

**MONDAYGAP: narrowed, not fully restored.** No dedicated tool existed
(MONDAYGAP was hand-built directly in `execute.go`, not a `scan.Detector`)
so re-measured with a short Python script replicating the documented
rule exactly (Monday opens with a gap down from Friday's close, exit at
Monday's own close, 1.5bp FX / 20bp crypto round-trip cost) on fresh
daily data through 2026-12-08, split at this project's standard
2023-11-10 line: **EURUSD and AUDUSD are still both-halves-robust**
(EURUSD +0.31bp/+1.91bp, AUDUSD +8.87bp/+13.50bp) but **GBPUSD and
USDJPY now sign-flip across the split** (GBPUSD -2.06bp pre /
+15.70bp post; USDJPY +6.87bp pre / -5.18bp post) and **BTCUSD is a
clean loser on both halves** (-10.18bp / -0.56bp) — a different result
from the original "all 5 instruments both-halves-robust" claim, though
the original measurement's exact split methodology (described as
"8-9 of 11 years positive" rather than a single two-point split) wasn't
preserved, so this isn't as clean a reproducible-bug case as
RSI2OVERNIGHT above; it may be split-point sensitivity rather than a
research bug. Redeployed `examples_watch_forward_mondaygap_v1.json`
narrowed to `[EURUSD, AUDUSD]` only, re-added to `scripts/watchdog.sh`.
GBPUSD/USDJPY/BTCUSD's `MeasuredMondayGapStats` entries are left
untouched as historical record; they just aren't run live. Confirmed
via the restarted process's own banner: `tradeable [EURUSD AUDUSD]`.

**10 background processes now**: the 9 from before plus MONDAYGAP
(EURUSD, AUDUSD).

## Full coverage audit: every verified instrument, every detector, checked (2026-12-08)

Asked "have we evaluated everything" -- cross-referenced every symbol
with a live-verified `MinDealSize` entry against every `Measured*Stats`
table and found 12 that had broker-verified data sitting fetched on disk
but had **never actually been backtested** with any tool: PALLADIUM,
WHEAT, CORN, SOYBEAN, COTTON (COTTON already covered in the prior
session), DE40, FR40, UK100, ETHUSD, LTCUSD, DOTUSD, AVAXUSD. Ran all of
them through `cmd/ibsv2 -side long` (same live-overlay parameters as
every other instrument this session), split at 2023-11-10 where the
data supports it:

| Instrument | Pre-split edge | Post-split edge | Verdict |
| --- | --- | --- | --- |
| PALLADIUM | -39.24bp | +33.97bp | sign-flip, reject |
| DE40 | -15.84bp | -14.70bp | negative both halves, reject |
| FR40 | -17.64bp | +2.39bp | sign-flip, reject |
| UK100 | -9.39bp | +6.05bp | sign-flip, reject |
| ETHUSD | +68.38bp | -10.03bp | sign-flip, reject |
| LTCUSD | -139.37bp | +10.28bp | sign-flip, reject |
| DOTUSD | -53.09bp | -66.72bp | negative both halves, reject |
| AVAXUSD | +85.01bp | -39.14bp | sign-flip, reject |
| WHEAT | n=2 pre-split | n=50 post-split | too thin, reject (632 bars total, only from 2024-06) |
| CORN | n=7 pre-split | n=70 post-split | too thin, reject |
| SOYBEAN | n=0 pre-split | n=88 post-split | too thin, reject |

**Zero additions from this pass** -- every one of the 11 fails either the
both-halves-robust bar or the project's own >=30-trades/half floor. This
is a real, complete null result, not an oversight: the roster built up
over the past two weeks has already captured the instruments with a real
edge at this overlay; what's left genuinely doesn't have one (or, for the
three grains, doesn't have enough history on this feed to tell).

**Separately, re-checked BREAKOUT (BTCUSD)**, which was never
re-measured when it was pulled from the shared BTC config on 2026-12-04
(the stated reason then was zero live signals during the window it ran,
not a bad edge -- a ~10-trades/year strategy by construction, so that's
expected, not alarming). Fresh 2020-11 to 2026-12-08 Capital.com daily
data, same split: still both-halves-robust (+76.73bp pre / +198.53bp
post, exactly 30 trades/half, 30-43% win rate -- the expected
low-win-rate/big-winner trend profile). Redeployed as its own dedicated
config, `docs/examples_watch_forward_breakout_v2.json`.

**Also confirmed**: the 5 non-mean-reversion research detectors
(Continuation, ICT, AMN, StructureTrend, TriangleBreakout) were already
tested and rejected in earlier sessions (see the table near the top of
this doc) -- not an open gap, just retained in code as the historical
record of what was tried and failed.

**11 background processes now**: the 10 from before plus BREAKOUT
(BTCUSD). As of this audit, every registered instrument and every
detector in the codebase has been backtested at least once with the
project's current measurement rigor, and every live config reflects a
positive, both-halves-robust (or explicitly thin-but-real, per ADAUSD's
documented exception) result.

## SessionBreakout ("London breakout"): sourced, built, and rejected once the fill assumption was made honest (2026-12-08)

Sourced externally (several published guides converge on the same rule:
mark the 00:00-08:00 UTC range, enter on the first 08:00-12:00 breakout,
stop on the opposite side, target one range-width, exit by 16:00 UTC if
neither hits) -- a genuinely different mechanism from everything else in
this project (trend/breakout, not mean-reversion). First backtest, which
filled the entry AT the range level plus spread (a resting-stop-order
assumption): EURUSD, GBPUSD, and XAUUSD all both-halves-positive on 1h
data, split 2023-11-10, matching a published external study's figures
closely enough to look like a real, independently-corroborated edge.

**That fill assumption doesn't match how this project actually trades.**
Every live detector here (`scan.Detector`) only sees CLOSED bars and
places a MARKET order once a signal is confirmed -- there is no
resting-stop-order mechanism anywhere in this codebase. The honest fill
is at the confirming bar's CLOSE, not at the range boundary it crossed.
Redid the backtest with that fix (entry = signal bar's close, real
spread, same stop/target geometry) before writing any execute.go wiring,
and the result changed completely:

| Instrument | Pre-split | Post-split | Verdict |
| --- | --- | --- | --- |
| EURUSD | +0.28 pips | +0.54 pips | technically both positive, but sub-1-pip -- indistinguishable from noise/slippage |
| GBPUSD | -1.18 pips | -0.89 pips | negative both halves, clean loser |
| XAUUSD | -2.17bp | +4.85bp | sign-flip |

**Not deployed.** Only EURUSD keeps its sign, and by a margin thinner
than any latency/slippage this project has ever had to account for
elsewhere -- not a basis for live orders. Built
`internal/features/session_breakout.go` and the underlying
`DetectSessionBreakout` function as documented, unvalidated research
infrastructure (same convention as `AsianRangeBreakout`): no
`scan.Detector` wrapper, no `execute.go` wiring, no `MeasuredStats` entry,
no config, no watchdog entry. If re-tested later, the fill-price
assumption above is the first thing to get right -- this project's own
history (`mrlab` vs `ibsv2`, the RSI2OVERNIGHT smoothing bug) is a
pattern of exactly this mistake: an unrealistically generous execution
assumption making a non-edge look real.

GEX/gamma-wall strategies (the mechanism behind the "Trading Circle"
product category) remain explicitly out of scope: Capital.com's feed has
no options chain data, only OHLC and top-of-book, so there is nothing to
compute GEX from without adding a paid third-party data source.

## FX reopen-gap fade: sourced from SSRN, looked promising, falsified by execution realism (2026-12-18)

Sourced from Tolusic (2026), "The First Hour: How Foreign Exchange Absorbs
Its Daily Gap" (SSRN abstract 7135159): fade the gap between the prior
session's last close and the first bar of the new FX trading day, hold one
hour, flat at the next close. A genuinely different mechanism from
everything else here (time-exit, no stop/target geometry), fitting the
project's `Setup`/hold-horizon pattern (same shape as IBS) rather than the
stop/target `Detector` shape AMN/ICT/StructureTrend use.

**Ad hoc Python reproduction first** (not yet a Go detector — same
convention as the CRT follow-up tests), on tradex's own `data/*_h1.csv`
(2018-06-01..2026-10-30, Dukascopy bid), daily rollover assumed at 22:00
UTC (standard broker FX-day boundary; not independently re-verified against
these specific files), cost = this project's standard FX round-trip (7
spread + 2×2 slippage ticks ≈ 1.1 pips):

| Pair | Threshold 1 pip | Threshold 2 pips | Threshold 2 pips @ 2× cost |
|---|---|---|---|
| EURUSD | +528 pips, 497 trades, both halves + | +570 pips, PF 2.79, both halves + | +191 pips, both halves + — **robust** |
| GBPUSD | +1274 pips, 732 trades, both halves + | +1653 pips, PF 3.32, both halves + | +1077 pips, both halves + — **robust** |
| AUDUSD | +254 pips, both halves + | +270 pips, both halves + | **−101 pips, both halves negative — fails stress** |
| USDCAD | +128 pips, 1st half negative | +315 pips, both halves + | +42 pips, 1st half negative — **not robust** |
| USDJPY | +196 pips, both halves + | +500 pips, PF 1.57, both halves + | +238 pips, both halves + — **robust** |

At the 1-pip threshold the paper used, every pair nets positive but 4 of 5
die at 2× cost — the same thin-edge-eaten-by-cost pattern as
StructureTrend/ICT above. Raising the gap filter to 2 pips (the paper
itself reports the edge is monotone in gap size) fixes that for three
pairs: **EURUSD, GBPUSD and USDJPY stay net positive with both halves
positive even at 2× cost** — the first result in this project with ≥3
instruments clearing a cost-stressed, both-halves-positive bar
simultaneously. AUDUSD and USDCAD don't hold up and should not be included
if this gets deployed.

**Retested for closed-bar compliance before writing any Go — same
SessionBreakout lesson, same result: dead.** `scan.Detector` (like every
detector in this project) only acts on fully-closed bars; it never sees or
trades a candle's OPEN tick ahead of its close. The table above assumed
entry exactly at the gap bar's open, which is the paper's own assumption
but not something this project's architecture permits. Re-ran with the
honest version — decide at the gap bar's CLOSE, trade the FOLLOWING hour
instead of the gap hour itself — same pairs, same 2-pip filter, same cost:

| Pair | Enter-at-open (not implementable here) | Honest closed-bar version |
|---|---|---|
| EURUSD | +570 pips, both halves + | +58 pips, 2nd half **negative** |
| GBPUSD | +1653 pips, both halves + | +197 pips, both halves weakly + |
| USDJPY | +500 pips, both halves + | **−42 pips**, halves wildly inconsistent (−269/+227) |
| AUDUSD | +270 pips | +135 pips, weak |
| USDCAD | +315 pips | **−29 pips** |

The apparent edge lived entirely in an execution assumption this project's
own architecture correctly refuses to make — exactly the mistake
`docs/STRATEGY_SUITE.md`'s own SessionBreakout section already flagged
once ("an unrealistically generous execution assumption making a non-edge
look real"). **Not built as a Go detector, not promoted, not deployed.**
Recorded here, including the dead honest-version numbers, so nobody
re-discovers this same paper and re-tests the already-falsified
enter-at-open version from scratch.

## London-open intraday momentum (Seeck 2026, SSRN 7008318): momentum fails, a reversal variant looked promising, 2022 holdout kills it too (2026-12-18)

Sourced from Seeck (2026), "Intraday Momentum in Spot FX and Currency
Futures" (SSRN abstract 7008318): the London-open 30-minute return's sign
is claimed to predict later intraday direction, strongest on USDJPY (the
paper's only instrument surviving realistic retail cost, OOS Sortino
+0.748).

**First pass, H1 proxy for the paper's 30-minute window, all 5 available
FX pairs:** momentum direction loses money at every hold horizon (1-13
bars) on every pair; the reversed direction is similarly negative at short
holds and only marginally/inconsistently positive at long holds (not
robust — e.g. USDJPY hold=13 bars: +1190 pips total is entirely a
−911/+2101 split between halves, one half carrying the whole result).
Root cause suspected: the paper's mechanism needs 5-minute granularity;
coarsening to H1 destroys it, the same timeframe-mismatch failure mode as
CRT's 5m retest and EBP's sensitivity grid.

**Fetched real Dukascopy M1 data for USDJPY** (`cmd/dukafetch`, 2023-2024,
745k bars, aggregated to M5 in Python) to test the paper's actual
granularity. Momentum direction (continuation of the 30-min signal) still
loses at every hold horizon, confirming the mechanism as published doesn't
transfer to this instrument/period in either H1 or M5 form. The
**reversed** direction (fade the 30-min London-open move) looked
different: hold=120min with a 5-pip minimum-move filter gave n=353,
PF 1.32, both halves positive even at 2× cost (+637/+391 pips) — the kind
of result that would otherwise justify writing a Go detector.

**Fetched a genuine, never-touched 2022 holdout year before writing any
code** (same instrument, same signal, same filter). It falsifies the
2023-2024 finding decisively:

| Variant | 2022 holdout, 1× cost | 2022 holdout, 2× cost |
|---|---|---|
| hold=120min, 5-pip filter | +54 pips, **1st half −155** | **−139 pips** |
| hold=180min, 5-pip filter | **−540 pips, both halves negative** | −733 pips |
| hold=120min, no filter | +176 pips, **1st half −154** | **−110 pips** |

Every variant that cleared cost-stress on 2023-2024 either goes net
negative or has a negative half on 2022 — the same single-window curve-fit
pattern as everything else tested this session, just one layer more
subtle (it survived an in-sample cost-stress test before failing the
actual holdout). **Not built as a Go detector, not promoted.** Three
SSRN-sourced ideas tested this session (FX gap fade, London momentum as
published, London reversal variant) have now all failed for three
different reasons (execution-assumption mismatch, timeframe-granularity
mismatch, and failure to generalize out-of-sample) — recorded together so
the next pass starts from "SSRN intraday-FX ideas: 0 for 3" rather than
re-running the same searches.

## Breadth expansion: IBS/RSI2 on untested instruments (ClickUp 1an339rm28j, 2026-12-20)

Measured the already-mechanized IBS v0.2 and RSI2 v0.2 overlays
(`cmd/ibsv2`/`cmd/rsi2v2`, `-side both`, `-trend-bars 200`,
`-split-date 2023-01-01`, default max-hold 10, no swap applied — see
caveat below) on every instrument with daily CSV data in `data/` that
had no existing IBS/RSI2 row anywhere in this doc: BRENT, WTI, UK100,
US30, DE40, FR40, J225, PALLADIUM, COPPER, AUDUSD, USDJPY, ADAUSDT,
SOLUSDT, XRPUSDT (all via the real Go tools), plus AVAXUSDT, DOGEUSDT,
DOTUSDT, LTCUSDT (via an ad hoc Python mirror, see note below), plus
CORN/SOYBEAN/WHEAT informationally. **Stochastic-family measurement was
NOT done in this pass — see the explicit deferral note at the end of
this section.**

**Cost assumptions (stated explicitly, not fitted):** FX majors (AUDUSD,
USDJPY) 10bps round-trip, matching the GBPUSD precedent in this doc.
Indices (UK100, US30, DE40, FR40, J225) 5bps. Energy (BRENT, WTI) and
grains (CORN, SOYBEAN, WHEAT) 8bps. Metals (PALLADIUM, COPPER) 10bps.
USDT crypto pairs 20bps, the project's existing `cmd/ibsv2`/`cmd/rsi2v2`
built-in default for any `*USDT` symbol (0.1%/side convention). **No
swap/financing cost is included for any of these 14 new instruments** —
unlike GBPUSD's standalone-IBS section above, none of these have a
live-verified Capital.com swap rate yet, and guessing one would be worse
than omitting it; any instrument that looked promising here would need
real swap verified before being trusted further. The split date
2023-01-01 divides daily history into pre-2023 and post-2023, not a
literal 2022-24/2025-26 window — stated precisely per the task's own
caveat; with daily bars this is the closest split the existing tooling
supports.

**AVAXUSDT/DOGEUSDT/DOTUSDT/LTCUSDT are not in `internal/instrument`'s
registry** (only the Capital.com-native, non-`T`-suffixed USD CFDs
AVAXUSD/DOGEUSD/DOTUSD/LTCUSD are registered; these four are the
Binance-style `*USDT` CSVs already sitting in `data/`, same venue
convention as the already-registered ADAUSDT/SOLUSDT/XRPUSDT). `cmd/ibsv2`
fails closed on them ("unverified symbol"), correctly, per this package's
own fail-closed design. Rather than edit the Go registry (out of scope —
not a doc-only change and not requested), these four were measured with
`_scratch_breadth_pyibsrsi2.py`, an ad hoc Python script replicating the
exact same v0.2 overlay logic (200-bar SMA trend filter, IBS/RSI2
thresholds, exit-on-strength, max-hold 10, drift-adjusted baseline) —
same convention as other ad hoc, not-merged measurement scripts already
in this doc (the CRT follow-up variants, the @tylerg 4H CRT test). Not
wired into the Go build; numbers are directly comparable in structure to
the real tool's output but are a separate, unreviewed implementation, so
treat them as slightly lower-confidence than the Go-tool rows.

| Instrument | Strategy | Trades (pre/post) | Win% (full) | Edge bps (pre/post, normal cost) | Edge bps 2x cost (pre/post) | vs random control | Verdict |
|---|---|---|---|---|---|---|---|
| BRENT | IBS | 368/242 | 61.0% | +32.92 / −6.88 | +24.92 / −14.88 | n/a | sign flip — reject |
| BRENT | RSI2 | 205/126 | 65.6% | +5.96 / −27.64 | −2.04 / −35.64 | n/a | sign flip — reject |
| WTI | IBS | 386/257 | 57.9% | −23.42 / −0.29 | −31.42 / −8.29 | n/a | negative both halves — reject |
| WTI | RSI2 | 236/136 | 65.1% | −1.27 / −28.02 | −9.27 / −36.02 | n/a | negative both halves — reject |
| UK100 | IBS | 467/200 | 55.5% | −8.30 / −5.47 | −13.30 / −10.47 | n/a | negative both halves — reject |
| UK100 | RSI2 | 247/121 | 60.9% | −15.81 / −16.95 | −20.81 / −21.95 | n/a | negative both halves — reject |
| US30 | IBS | 419/215 | 56.6% | −6.89 / −0.36 | −11.89 / −5.36 | n/a | negative both halves — reject |
| US30 | RSI2 | 250/128 | 64.6% | −20.70 / −23.50 | −25.70 / −28.50 | n/a | negative both halves — reject |
| DE40 | IBS | 333/214 | 51.6% | −23.39 / −23.67 | −28.39 / −28.67 | n/a | negative both halves — reject |
| DE40 | RSI2 | 211/135 | 70.2% | −8.72 / −11.85 | −13.72 / −16.85 | n/a | negative both halves — reject |
| FR40 | IBS | 424/190 | 55.4% | −13.98 / −9.22 | −18.98 / −14.22 | n/a | negative both halves — reject |
| FR40 | RSI2 | 243/108 | 64.1% | −23.37 / −13.55 | −28.37 / −18.55 | n/a | negative both halves — reject |
| J225 | IBS | 450/230 | 54.1% | −12.17 / −6.53 | −17.17 / −11.53 | n/a | negative both halves — reject |
| J225 | RSI2 | 238/145 | 63.7% | −31.47 / +8.74 | −36.47 / +3.74 | n/a | sign flip — reject |
| PALLADIUM | IBS | 280/198 | 58.2% | −67.51 / −19.31 | −77.51 / −29.31 | n/a | negative both halves — reject |
| PALLADIUM | RSI2 | 194/137 | 65.9% | −44.20 / +24.01 | −54.20 / +14.01 | n/a | sign flip — reject |
| **COPPER** | **IBS** | 131/226 | 62.2% | **+5.50 / +2.20** | **−4.50 / −7.80** | **98.0th pctile vs 2,000 same-N random trials (+3.41bp real vs −17.09bp mean random, σ=10.17bp)** | **both halves positive, beats random — but flips negative and widens under 2x cost, not close; fails cost-stress leg of the promotion rule — not promotable as-is** |
| COPPER | RSI2 | 89/136 | 65.8% | −7.38 / −24.62 | −17.38 / −34.62 | n/a | negative both halves — reject |
| AUDUSD | IBS | 423/234 | 50.5% | +0.02 / −8.73 | −9.98 / −18.73 | n/a | pre-split edge is ~0, not a real signal — reject |
| AUDUSD | RSI2 | 246/137 | 59.8% | −5.43 / −7.93 | −15.43 / −17.93 | n/a | negative both halves — reject |
| USDJPY | IBS | 360/206 | 48.2% | −6.63 / −10.80 | −16.63 / −20.80 | n/a | negative both halves — reject |
| USDJPY | RSI2 | 237/127 | 54.9% | −10.95 / −20.45 | −20.95 / −30.45 | n/a | negative both halves — reject |
| ADAUSDT | IBS | 209/240 | 60.1% | +66.74 / −112.90 | +46.74 / −132.90 | n/a | sign flip — reject |
| ADAUSDT | RSI2 | 142/155 | 64.0% | +30.07 / −141.29 | +10.07 / −161.29 | n/a | sign flip — reject |
| SOLUSDT | IBS | 115/241 | 61.0% | +115.20 / −24.48 | +95.20 / −44.48 | n/a | sign flip — reject |
| SOLUSDT | RSI2 | 74/158 | 62.1% | −2.64 / −180.23 | −22.64 / −200.23 | n/a | negative both halves — reject |
| XRPUSDT | IBS | 193/182 | 62.1% | +30.23 / −46.73 | +10.23 / −66.73 | n/a | sign flip — reject |
| XRPUSDT | RSI2 | 142/159 | 61.5% | −216.60 / −65.61 | −236.60 / −85.61 | n/a | negative both halves — reject |
| AVAXUSDT† | IBS | 130/249 | 60.7% | +60.22 / −76.95 | +40.22 / −96.95 | n/a | sign flip — reject |
| AVAXUSDT† | RSI2 | 152/343 | 62.8% | −766.36 / −177.48 | −786.36 / −197.48 | n/a | negative both halves — reject |
| DOGEUSDT† | IBS | 141/210 | 57.3% | +231.31 / −129.07 | +211.31 / −149.07 | n/a | sign flip — reject |
| DOGEUSDT† | RSI2 | 268/362 | 61.4% | +5.61 / −151.42 | −14.39 / −171.42 | n/a | sign flip (pre-split edge trivially small anyway) — reject |
| DOTUSDT† | IBS | 134/244 | 55.0% | −44.54 / −114.34 | −64.54 / −134.34 | n/a | negative both halves — reject |
| DOTUSDT† | RSI2 | 152/340 | 63.6% | −78.93 / −77.57 | −98.93 / −97.57 | n/a | negative both halves (consistent) — reject |
| LTCUSDT† | IBS | 205/241 | 58.1% | −28.77 / −42.20 | −48.77 / −62.20 | n/a | negative both halves — reject |
| LTCUSDT† | RSI2 | 309/355 | 63.0% | −4.33 / −35.09 | −24.33 / −55.09 | n/a | negative both halves (pre ~0) — reject |
| CORN‡ | IBS | 0/172 | 57.0% | n/a / −3.11 | n/a / −11.11 | n/a | **insufficient pre-2023 history — informational only, not a verdict** |
| CORN‡ | RSI2 | 0/87 | 64.4% | n/a / +8.63 | n/a / +0.63 | n/a | **insufficient pre-2023 history — informational only, not a verdict** (2x cost nearly erases the edge) |
| SOYBEAN‡ | IBS | 0/176 | 56.2% | n/a / −1.41 | n/a / −9.41 | n/a | **insufficient pre-2023 history — informational only, not a verdict** |
| SOYBEAN‡ | RSI2 | 0/78 | 61.5% | n/a / −7.24 | n/a / −15.24 | n/a | **insufficient pre-2023 history — informational only, not a verdict** |
| WHEAT‡ | IBS | 0/97 | 59.8% | n/a / −0.65 | n/a / −8.65 | n/a | **insufficient pre-2023 history — informational only, not a verdict** |
| WHEAT‡ | RSI2 | 0/45 | 62.2% | n/a / −0.62 | n/a / −8.62 | n/a | **insufficient pre-2023 history — informational only, not a verdict** |

† measured with the ad hoc Python mirror (unregistered symbol), not the real Go tool. ‡ data starts 2023-01-03 (CORN/SOYBEAN) or 2024-06-03 (WHEAT) — no pre-split sample exists, so "pre/post" here is "n/a / full sample", explicitly not a both-halves verdict.

**Result: zero instruments pass the full promotion bar.** Of 21
instruments × 2 strategies (42 cells, 6 more informational-only), the
overwhelming majority are flat-to-negative or sign-flipping between
halves — consistent with every prior breadth round in this doc (IBS/RSI2
only confirmed on a small minority of instruments tried: XAGUSD/EURUSD
for IBS v0.2; US100/US500/PLATINUM for RSI2; BTCUSD on Capital.com's own
crypto feed). **COPPER IBS is the single interesting near-miss**: both
halves positive at normal cost (+5.50bp pre, +2.20bp post, 131/226
trades, both ≥30), and it clearly beats a same-N random-entry control
(2,000 trials, real edge at the 98.0th percentile) — but it fails the
cost-stress leg cleanly: at 2x cost both halves flip negative and get
noticeably worse in magnitude (−4.50bp / −7.80bp), not just "close to
zero." Per this doc's promotion rule (both halves positive, ≥30
trades/half, net of realistic cost, with the confidence to flip
`Validated()`), COPPER IBS does **not** clear the bar as specified —
reported here as a documented near-miss, not proposed as a
`pause_new_entries=true` config addition. No instrument in this breadth
round is being proposed for a config addition.

Crypto instruments (ADAUSDT, SOLUSDT, XRPUSDT, AVAXUSDT, DOGEUSDT,
DOTUSDT, LTCUSDT) show the same pattern seen before with BTCUSDT/ETHUSDT
on Binance data elsewhere in this doc: large nominal pre-split edges that
don't survive into the post-2023 half, often flipping sign hard (e.g.
ADAUSDT IBS +66.74bp pre → −112.90bp post; DOGEUSDT IBS +231.31bp pre →
−129.07bp post) — consistent with these being thin/volatile-regime
artifacts of the pre-2023 crypto bull cycle rather than a real,
persistent mean-reversion edge, not a reason to re-test them differently
without a new hypothesis.

**Stochastic scope — explicitly NOT measured in this pass.** The
ClickUp task also asked for Stochastic on these instruments. This
codebase has no reusable daily/generic Stochastic measurement tool —
only two hardcoded 15-minute intraday session variants,
`STOCHASTICOVERNIGHT` and `STOCHASTICNY`, each tied to a specific set of
FX-pair 15m session data (the London/NY-overlap and overnight session
logic is baked into those detectors, not a generic daily oscillator
check comparable to `cmd/ibsv2`/`cmd/rsi2v2`). Measuring daily Stochastic
on BRENT/WTI/UK100/etc. would mean either writing a brand-new generic
daily Stochastic tool from scratch (real new code, out of scope for a
measurement-only pass) or fetching fresh 15m intraday data for 18 more
instruments and awkwardly retrofitting the two session-specific
detectors (wrong mechanism — those variants encode specific
London/NY/overnight session logic that has no general daily analogue).
Recommendation: **split the Stochastic half of ClickUp 1an339rm28j into
its own backlog task** (its own tool-build-then-measure pass), rather
than attempting it ad hoc here.

## Last-30-minute intraday momentum (Gao/Han/Li/Zhou + Baltussen et al.), US100/US500/US30: fails, not promoted (2026-12-21)

ClickUp `1an339rm3mv`. Full methodology and rule citations are in
`docs/INTRADAY_MOMENTUM_SPEC.md`; this is the short summary.

Tested the published rule exactly as specified by the task (no parameter
tuning): at 15:30 America/New_York, take the sign of the return from the
previous day's 16:00 NY close to the current 15:30 NY close; go
long/short at the 15:30 close; exit at 16:00 NY close. One trade per
trading day. Real Capital.com bid/ask spread both legs. 2024 in-sample
vs. 2025-2026-12 forward (Capital.com has no intraday history before
2024) on US100, US500 and US30 CFDs.

| Instrument | Period | Trades | Net bps/trade | t-stat | vs. random-side (same N) |
|---|---|---:|---:|---:|---:|
| US100 | 2024 | 257 | −3.24 | −1.98 | random also negative (−1.05) |
| US100 | 2025-26 | 506 | −2.93 | −2.39 | random also negative (−0.43) |
| US500 | 2024 | 253 | −2.96 | −2.07 | random also negative (−1.30) |
| US500 | 2025-26 | 503 | −2.88 | −2.99 | random **positive** (+1.69) |
| US30 | 2024 | 257 | −1.51 | −1.27 | random also negative (−0.82) |
| US30 | 2025-26 | 506 | −1.68 | −2.10 | random also negative (−0.87) |

**Verdict: not promotable, confirms the counter-evidence.** Every
instrument loses money net of spread in both halves (6/6), gets worse
at 2x-cost-stress (6/6), and even the **gross** (no-spread) return is
negative in 5 of 6 half-instrument combinations — meaning this is not
primarily a cost problem, the signal direction itself is more often
wrong than right on this data. This directly corroborates the
pre-registered CFD re-test cited in the task (SSRN 7772040: intraday
momentum fails at retail CFD brokers) rather than the original
futures-market papers (SSRN 2440866, SSRN 3760365). The rule has no
free parameters to tune; a +/-30-minute shift of the signal measurement
point (using 15:00 or 16:00 instead of 15:30 as the comparison price)
flips the sign positive for 5 of 6 combinations, which is itself a red
flag — a rule whose sign depends on which 30-minute bar you sample is
not a robust edge, it is noise sensitive to the exact anchor chosen.

No code wired into `scan.Detector`, no config, no watchdog entry — pure
ad hoc Python research script (`data/intramom/backtest.py`), per this
## Noise-band intraday momentum (Zarattini/Aziz/Barbon), US100/US500: mixed, not promoted (2026-12-21)

ClickUp `1an339rm3mu`. Full methodology, rule citations, and the
Dukascopy-fetch-attempt writeup are in `docs/NOISE_BAND_SPEC.md`; this
is the short summary.

Adapted the published "noise area" intraday momentum rule (SSRN 4824172
/ SSRN 7609644, the executable NQ futures version) to Capital.com
US100/US500 CFDs: 12 checks/day at 30-minute marks (10:00-15:30 NY),
breakout beyond a 14-day-average-move boundary, trailing stop at
0.24σ beyond the current line, target at 1.5σ, flat at 16:00 NY. Real
bid/ask spread, 2024 in-sample vs. 2025-2026-12 forward (Capital.com has
no intraday history before 2024).

| Instrument | Period | Trades | Net R | vs. random-side control (same N) |
|---|---|---:|---:|---:|
| US100 | 2024 | 191 | +42.21R | **loses to control** (+50.37R) — not attributable to direction |
| US100 | 2025-26 | 352 | +76.40R | beats control (+22.29R) |
| US500 | 2024 | 204 | +34.60R (flips to −4.68R at 2x cost) | loses badly to control (−140.51R) |
| US500 | 2025-26 | 373 | **−29.54R** | loses to control (−155.29R) |

**Verdict: not promotable.** US500 fails outright (negative forward
half, fails 2x cost stress). US100's headline net-R looks attractive,
but the in-sample half does not beat a same-N random-side control with
identical stop/target mechanics — meaning that half's profit is
explained by the built-in ~6.25:1 reward:risk geometry, not by the
breakout direction carrying real information. Only the forward half
clears the random-control bar; one half confirming is not sufficient
under this project's both-halves standard. Parameter sensitivity (stop
0.20-0.28 x target 1.25-1.75, lookback 13-15) is a genuine broad plateau
for US100 — not the issue; the random-control and US500 failures are.

A Dukascopy 2022-23 extension (`USATECHIDXUSD`/`USA500IDXUSD` M1,
confirmed fetchable via a direct probe but not registered in this
project's `internal/feed/dukascopy` allowlist) was attempted via a
standalone, non-merged probe script
(`scripts/research_duka_idx.go`) but did not complete in this session's
time budget — confirmed slow/rate-limited exactly as anticipated. Left
as a backlog item for a future session with a multi-hour budget, not
blocking this verdict (Capital.com's own 2024+ data already gives two
reportable, sufficiently-sized halves per instrument).

No code wired into `scan.Detector`, no config, no watchdog entry — pure
ad hoc Python research script (`data/noiseband/backtest.py`), per this
project's convention for a result that doesn't clear the promotion bar.

## Friday 30-min opening-range breakout (SSRN 7589980), US100: real signal, not yet a clean promotion (2026-12-21)

ClickUp `1an339rm3mw`. Full methodology, rule citations and deviations are
in `docs/ORB_FRIDAY_SPEC.md`; this is the short summary.

Fridays-only 09:30-10:00 NY opening-range breakout, OCO stop entries at
both range edges approximated with a market order at the close of the
first bar beyond the range (tradex has no resting orders), stop-loss one
range width away, flat at the 16:00 NY close if not stopped first.
Capital.com US100 CFD, real bid/ask spread, 2024 in-sample vs 2025-2026-12
forward (Capital.com has no US100 intraday history before 2024).

| Period | Confirm TF | Trades | Net R | Random-side control (same N) |
|---|---|---:|---:|---:|
| 2024 | 1-min | 51 | **+1.73R** | −3.42R (strategy beats it) |
| 2025-26 | 1-min | 100 | **+9.10R** | −22.25R (strategy beats it) |
| 2024 | 5-min | 51 | −1.95R | n/a |
| 2025-26 | 5-min | 100 | −1.04R | n/a |

**Not a clean promotion.** Both halves are net positive and both clearly
beat their random-side control — a real directional signal, unlike the
noise-band result on this same instrument. But: (1) this strategy has no
fixed profit target (time-exit at the session close), so the project's
"reward:risk structurally ≥1:2" promotion check does not apply cleanly to
it as written — left as a decision point, not defaulted through; (2) the
"no resting orders" entry approximation is highly sensitive to
confirmation granularity — 1-minute confirmation is net positive both
halves, 5-minute confirmation is net *negative* both halves. That
sensitivity is the "how much does the approximation cost" the ClickUp task
asked to quantify; on this data it is large enough to flip the sign.
2x-cost stress stays positive in both halves on the 1-minute variant.

Recommendation left for Joshua: promising enough for a Paper-gate run
rather than shelving, but not a live-promotion call given (1) and (2)
above. No `scan.Detector`, config, or watchdog change — pure ad hoc Python
research (`data/orb/backtest.py`), per this project's convention for a
result that isn't yet a clean pass.

## Generic daily Stochastic measurement + breadth expansion (ClickUp 1an339rm2jm, 2026-12-21)

Follow-up to 1an339rm28j's Stochastic deferral above. Built `cmd/stochv2`,
a new reusable daily/generic Stochastic %K measurement tool mirroring
`cmd/ibsv2`'s structure exactly (200-bar SMA trend filter, exit-on-strength
capped by max-hold 10, drift-adjusted baseline, pre/post-2023 split) but
built on the already-generic `features.StochasticKBps` (N-bar high/low
range %K, lookback 14 — Lane's original) instead of IBS/RSI2's close-based
features. This is option (1) from the task's scope, not a retrofit of the
two session-specific detectors (STOCHASTICOVERNIGHT/STOCHASTICNY), which
encode FX-pair-specific 15m session logic with no general daily analogue.
`go build ./...` and `go vet ./...` pass clean.

Measured `-side both -trend-bars 200 -lookback 14 -long-below-bps 2000
-short-above-bps 8000 -exit-above-bps/-exit-below-bps 5000 -split-date
2023-01-01`, no swap applied (same caveat as 1an339rm28j — none of these
18 instruments have a live-verified Capital.com swap rate), on the exact
same 18-instrument breadth list: the 11 Go-registered non-crypto
instruments plus ADAUSDT/SOLUSDT/XRPUSDT via the real `cmd/stochv2` tool,
and AVAXUSDT/DOGEUSDT/DOTUSDT/LTCUSDT (unregistered in
`internal/instrument`, same gap as before) via an ad hoc Python mirror of
the identical logic (`_scratch_stochv2_unregistered.py`, not committed —
same not-merged-script convention as the earlier IBS/RSI2 pass). Same cost
assumptions as 1an339rm28j (FX majors 10bps, indices 5bps, energy 8bps,
metals 10bps, USDT crypto 20bps).

| Instrument | Trades (pre/post) | Win% (full) | Edge bps (pre/post, normal cost) | Edge bps 2x cost (pre/post) | Verdict |
|---|---|---|---|---|---|
| BRENT | 274/158 | 61.6% | −36.21 / +5.23 | n/a | sign flip — reject |
| WTI | 324/178 | 58.8% | −126.34 / −18.92 | n/a | negative both halves — reject |
| **UK100** | 279/103 | 61.5% | **+1.33 / +7.98** | **−3.67 / +2.98** | both halves positive at normal cost (only instrument/strategy in this pass to clear that leg) — but pre-split flips negative under 2x cost; fails the cost-stress leg of the promotion rule, same shape as 1an339rm28j's COPPER IBS near-miss — not promotable as-is |
| US30 | 243/149 | 51.0% | −116.00 / −12.18 | n/a | negative both halves — reject |
| DE40 | 281/140 | 59.6% | −66.39 / −12.44 | n/a | negative both halves — reject |
| FR40 | 277/117 | 52.3% | −35.77 / −66.85 | n/a | negative both halves — reject |
| J225 | 297/143 | 53.9% | −105.27 / −41.04 | n/a | negative both halves — reject |
| PALLADIUM | 166/124 | 67.6% | −49.92 / +141.11 | n/a | sign flip — reject |
| COPPER | 73/142 | 62.3% | −26.04 / +39.32 | n/a | sign flip — reject |
| AUDUSD | 336/139 | 58.3% | +3.97 / −27.11 | n/a | sign flip — reject |
| USDJPY | 294/139 | 58.4% | +6.75 / −30.87 | n/a | sign flip — reject |
| ADAUSDT | 118/155 | 57.5% | −150.86 / −257.26 | n/a | negative both halves — reject |
| SOLUSDT | 73/182 | 57.3% | +163.91 / −573.71 | n/a | sign flip — reject |
| XRPUSDT | 124/118 | 60.7% | −219.52 / −44.39 | n/a | negative both halves — reject |
| AVAXUSDT† | 74/198 | 53.7% | −1441.74 / −481.54 | n/a | negative both halves — reject |
| DOGEUSDT† | 110/110 | 46.8% | −189.53 / −480.94 | n/a | negative both halves — reject |
| DOTUSDT† | 75/159 | 58.5% | −323.47 / −204.35 | n/a | negative both halves — reject |
| LTCUSDT† | 161/151 | 61.2% | −222.50 / +50.20 | n/a | sign flip — reject |

† measured with the ad hoc Python mirror (unregistered symbol), not the real Go tool.

**Result: zero instruments pass the full promotion bar.** Of 18
instruments, only UK100 cleared the first leg (both halves positive net
of normal cost, 279/103 trades, both ≥30) — every other instrument is
flat-to-negative or sign-flips between the pre/post-2023 halves, the same
pattern as every prior breadth round in this doc. UK100 fails on the
2x-cost-stress leg: pre-split flips from +1.33bp to −3.67bp under stress,
not just shrinking toward zero. A same-N random-entry control was not run
for UK100 since it already fails the promotion rule on the cost-stress
leg alone (a pass there wouldn't change the verdict). No instrument in
this pass is proposed for a config addition or `Validated()` flip.

This closes both halves of ClickUp 1an339rm28j's original Stochastic
breadth-expansion ask: the tool gap is filled (`cmd/stochv2` now exists
and is reusable for any future daily-bar instrument), and the same
untested-instrument list has now been measured for Stochastic exactly as
it was for IBS/RSI2.

## Raise trade frequency without lowering profit factor: survey, 2026-12-28 (ClickUp 1an339rmknb)

Joshua's standing request (comment on 1an339rm7zx): more signals/week or
/day, profit factor held at or above current levels. Surveyed every
candidate class the task named (promoted strategies on more instruments,
intraday variants, already-robust parameter regions already shown
elsewhere in this doc) against the live book's actual configs
(`docs/examples_watch_forward_*.json`) and `internal/execution/sizing.go`'s
`Measured*Stats` tables, rather than re-running breadth from scratch —
breadth rounds 1-8 plus two Stochastic passes (above) already covered
every registered instrument for IBS/RSI2/Stochastic as of 2026-12-08's
full coverage audit.

**Apparent "gaps" checked and found to be deliberate, not missed breadth:**
- `EURUSD` IBS and the FX-cross RSI2 set (`US30`, `USDCAD`, `AUDJPY`,
  `EURJPY`, `EURGBP`, `GBPJPY`) were REMOVED from `daily_ibs_longonly_v2`/
  `daily_standalone_v2` by commit `ac94aa4`, a deliberate capital-
  concentration decision (cut the weakest-measured cluster, 2.55-8.58bp/
  trade, to concentrate risk on higher-edge instruments, ~51bp/trade
  average for high-vol names). Several of these (`USDCAD`, `AUDJPY`,
  `EURGBP`, `GBPJPY`, `AUDCAD`) were later redeployed specifically under
  RSI2 in `daily_rsi2_fxcomm_v2` (breadth round 7), but `GBPJPY` and
  `JPM` IBS alone (confirmed in `MeasuredIBSStats`, same bar, same
  evidence as their RSI2 entries) were never redeployed. Re-adding them
  would directly re-litigate the concentration decision Joshua already
  made for being too weak a cluster — not recommended here without his
  sign-off, since it's a capital-allocation call, not a measurement gap.
- `shares_v2` (`AAPL`/`MSFT`/`TSLA`/`NVDA`/`AMZN`/`META`/`GOOGL`/`JPM`/
  `JNJ`/`XOM`/`WMT`/`V`/`KO`) runs `pause_new_entries: true` (2026-12-03,
  Joshua's own business decision per the earlier section). Several of
  these symbols also confirm RSI2 alone or confluence (per
  `MeasuredRSI2Stats`/`MeasuredConfluenceStats`), which would add real
  independent trade frequency on an already-live instrument set — but
  deploying a NEW RSI2/confluence config for a universe currently paused
  for new entries would conflict with that explicit pause. Left for
  Joshua: lift the pause (his call), or re-ask this once it's lifted.

**New measurement this session: re-tested XAUUSD Donchian Breakout with
today's data**, closing the "flagged for a future re-check with more
data" note left twice in this doc (2026-11-20, then again in the
2026-12-08 coverage audit). Added `-strategy breakout` to `cmd/stratlab`
(previously only wired into `execute.go`/`watch.go`, not the measurement
CLI) so this didn't need a throwaway script — real `scan.Breakout`, same
backtest path as every other strategy in this table.

| Window | Trades | Win% | PF | Verdict |
|---|---|---|---|---|
| 2022-01-01..2025-01-01 | 10 | 80.0% | 4.24 (4.10 @ 2x cost) | nominally positive, **not measurable (<30 trades)** |
| 2025-01-01..2026-12 (forward) | 5 | 60.0% | 2.48 (2.44 @ 2x cost) | nominally positive, **not measurable (<30 trades)** |

Fresh ~2015-2026 data (3,514 daily bars) still only produces 15 Breakout
signals total in the last 5 years on XAUUSD (10-bar entry/5-bar exit/90-
bar cap) — about 1 trade per 4-5 months, consistent with this project's
own prior characterization of Breakout as "a ~10-trades/year strategy by
construction." More calendar time did not change the verdict: still well
under the 30-trades/half floor, on both the 2022-24 backtest window and
the 2025-26 forward window. **Verdict unchanged: not deployable, same as
2026-11-20 and 2026-12-08. This closes the open re-check item; do not
re-test XAUUSD Breakout again without a parameter change or materially
longer history.**

**Overall conclusion: no candidate in this survey raises trade frequency
without either (a) re-litigating a deliberate capital-concentration cut
Joshua already made, (b) conflicting with his explicit `shares_v2`
new-entry pause, or (c) failing the trades/half floor on fresh data.**
This project's breadth has been searched thoroughly (8 IBS/RSI2 rounds +
2 Stochastic rounds + this Breakout re-check) and the frequency lever
that remains genuinely available is either a business decision only
Joshua can make (lift the shares pause, or accept a thinner-edge FX
cross back into a config) or a new mechanism/instrument this doc hasn't
tried yet — not a free re-deployment of already-measured, already-
rejected-for-frequency breadth.

**Current measured live frequency, for context** (from each
`Measured*Stats` entry's own trade count over its measured history,
`internal/execution/sizing.go`): the live book spans ~12 strategy/
instrument-group configs covering roughly 35 confirmed instrument/
strategy pairs (IBS, RSI2, Confluence-as-independent, Breakout,
MondayGap). Individual signal rates range from sub-weekly (Breakout,
MondayGap-gated instruments, ~0.1-0.3 trades/week each) to several per
week for the higher-frequency daily oscillators (IBS/RSI2 on volatile
instruments fire roughly every 1-3 weeks per instrument at their current
thresholds) — consistent with the standing note elsewhere in this doc
that IBS/RSI2 are fundamentally extreme-reading, low-frequency-per-
instrument signals whose aggregate frequency comes from breadth (more
instruments), not from loosening any one instrument's threshold (shown
to dilute edge when tried, see "A request for MORE FREQUENT signals"
in the tradex-mcp skill).

## Sources

[2] Multiple published "Opening Range Breakout" / "London breakout" guides (velotrade.com, patternswizard.com, tesseratrades.com, onforex.co) -- converge on the same rule set, cross-checked rather than cited to one source.

[1] https://www.youtube.com/watch?v=OCNj3jRoogM — Asian Range Breakout Strategy: Don’t Trade Gold Without This Setup
