# Mean reversion — Internal Bar Strength — `meanrev-0.1.0` (detector unchanged,
v0.2 adds a trend filter + exit-on-strength overlay, see below)

Status: **the strongest signal measured in this project to date, but still short of
full promotion.** Real win-rate improvement (55-68%, up from v0.1's raw
45-55%) and a net-of-cost edge over the drift baseline confirmed on one
genuine fresh holdout (XAGUSD) and one mechanism retest on a previously-flat
instrument (EURUSD). Not promoted: the two instruments v0.1 found positive
(XAUUSD, ETHUSDT) now disagree in sign between halves under the same v0.2
overlay, so only 2 of 5 tested instruments confirm — not yet the breadth the
project's own promotion rule expects before trusting it in practice.

Detector: `internal/features/meanreversion.go` (`IBSBps`)
Harness: `internal/research/mrlab`, `cmd/mrlab`

## Live-instrument coverage audit (2026-12-06)

Checked which of the instruments `tradex execute` is actually running IBS
live (demo) on right now had ever been through this spec's own validation.
Live IBS instruments as of 2026-12-06: NATGAS, US100, PLATINUM, XAUUSD,
GBPUSD, BRENT, WTI, COPPER, J225, SOLUSD, DOGEUSD, plus 13 paused shares.
Of those, only XAUUSD had ever been tested — the rest were trading live
with no supporting measurement at all, in either direction.

Tested what local data allowed, using the EXACT live overlay config
(`ibs_hold: 10`, `ibs_trend_filter_bars: 200`, `ibs_long_below_bps: 2000`,
cost ~10bp) rather than the v0.1/v0.2 hold-1 tests above — `cmd/stratlab`'s
R-based IBS backtest needs a per-instrument `-risk-unit-ticks` calibration
this session didn't have, and guessing produced nonsense R values (e.g.
XAUUSD -15.341R/trade, maxDD 6805R) on every instrument except one, where
it happened to look plausible by chance — not trustworthy, so that path
was abandoned. Used `cmd/mrlab`'s bps-based (scale-invariant) output
instead, with `-hold 10 -trend-filter-bars 200` as the closest
approximation mrlab's flags allow (it has no `-strength-exit-bps` flag, so
this is still not an exact replica of the deployed early-exit rule):

| Instrument | Trades | Full | First half | Second half | Verdict |
| --- | --- | --- | --- | --- | --- |
| XAUUSD (live) | 145 | +33bp | +48bp | +25bp | **positive both halves** — live trading has real support, more than the original v0.1 "marginal" read suggested |
| SOLUSD (live) | 69 | +551bp | +641bp | +88bp | **positive both halves** — kept live |
| DOGEUSD (live) | 62 | +930bp | +1944bp | -325bp | **not robust, halves disagree wildly** — removed from `docs/examples_watch_forward_daily_crypto_v2.json` and the live process restarted SOLUSD-only |
| EURUSD (not live) | 108 | +1bp | -3bp | +6bp | not robust |
| BTCUSDT (not live) | 75 | +6bp | -89bp | +19bp | not robust |
| ETHUSDT (not live) | 75 | -53bp | +4bp | -70bp | negative — flips from v0.1's "strong, correctly signed" read under this hold=10 overlay; not live so no action needed, but worth remembering before ever adding it |

**Still unvalidated, with no local way to check them:** NATGAS, US100,
PLATINUM, BRENT, WTI, COPPER, J225. `dukafetch` only covers FX majors/crosses
and XAUUSD/XAGUSD — no commodity or index coverage — and no Capital.com
historical-price client exists in this codebase, so there is currently no
way to backtest these offline. They remain live on pure structural-prior
trust, not measurement. Building a Capital.com historical-prices fetcher
(the broker client has no `/api/v1/prices/{epic}` support at all right
now) is the prerequisite to closing this gap, not something this session
had time for.

`data/GBPUSD_1d.csv` is still empty — attempted to refetch it via
`dukafetch`, but the underlying Dukascopy datafeed host timed out from
this network (confirmed with a direct `curl`, not a tool bug). GBPUSD (live
in the confluence_longonly config) remains untested; retry the fetch when
network conditions allow.

## Built the missing fetcher, closed most of the gap (2026-12-06, same session)

`cmd/tradex candles` already existed (`internal/feed/capital.go`'s
`History()` plus a thin CSV-export wrapper) — no new code was needed,
just invoking what was already there against NATGAS/US100/PLATINUM/BRENT/
WTI/COPPER/J225. Two real snags, both resolved: (1) a `to` date in the
future returns `error.invalid.daterange` from Capital.com, not an
obviously-future-dated error — easy to misread as a window-size limit;
stay inside the data vendor's actual last close. (2) COPPER has at least
two corrupt bars in its 2015 history (`invalid candle OHLC geometry` at
2015-02-25 and 2015-04-23) that the fetcher correctly refuses to write;
worked around by starting COPPER's fetch at 2020-01-01 instead of 2015.

Tested all 7 against the same deployed overlay (`-hold 10
-trend-filter-bars 200`, mrlab bps-based, same caveat as above about not
exactly replicating the strength-exit rule):

| Instrument | Trades | Full | First half | Second half | Verdict | Action |
| --- | --- | --- | --- | --- | --- | --- |
| US100 | 170 | +73bp | +99bp | +36bp | **positive both halves** | kept live (`confluence_both_v2`) |
| WTI | 109 | +81bp | +33bp | +48bp | **positive both halves** | kept live (`confluence_longonly_v2`) |
| J225 | 158 | +0bp | -32bp | +22bp | negative, "mean-reversion trap" (49.4% win, 0 net) | **paused** — `examples_watch_forward_daily_standalone_v2.json` is J225-only, so `pause_new_entries: true` on the whole config |
| NATGAS | 116 | +29bp | -53bp | +41bp | not robust | **paused** — same treatment, `examples_watch_forward_daily_ibs_longonly_v2.json` is NATGAS-only |
| PLATINUM | 99 | +35bp | -24bp | +85bp | not robust | **removed** from `confluence_both_v2`'s symbol list (US100 kept) |
| BRENT | 103 | +27bp | +8bp | -32bp | not robust | **removed** from `confluence_longonly_v2`'s symbol list |
| COPPER | 86 | +14bp | +0bp | +34bp | not robust (shorter 2020-2026 sample too) | **removed** from `confluence_longonly_v2`'s symbol list |

Treated "not robust" here exactly like DOGEUSD above: halves disagreeing
is the project's own stated bar for rejection, not a judgment call per
instrument. Caveat carried over from the audit above: this tested the IBS
long side only, with mrlab's `-hold -trend-filter-bars` approximation of
the deployed overlay (no `-strength-exit-bps` equivalent), and several of
these live configs also run RSI2 and/or a short side that were not
separately tested here.

Net live roster after this pass: XAUUSD, GBPUSD (still untested — data
fetch blocked, see above), WTI, US100, SOLUSD confirmed/kept; PLATINUM,
BRENT, COPPER, NATGAS, J225, DOGEUSD removed or paused for lacking
support under this project's own bar.

## Closed the remaining open risk (2026-12-07, same session)

GBPUSD: Dukascopy was unreachable, but `tradex candles` (Capital.com) got
it on the second try — the 2015-01-01 start hit the same corrupt-bar
problem seen on COPPER (`invalid candle OHLC geometry` at
2015-11-16), worked around by starting at 2016-01-01. Tested: 113 trades,
46.9% win, **-14 bps/trade, negative** — "a high win rate that loses"
doesn't apply here (sub-50% win too), just a clean loser. **Removed from
`confluence_longonly_v2`** (now `[XAUUSD, WTI]` only), process restarted
and confirmed via its own banner.

RSI2/short-side gap: re-read every live config's `strategies` array
directly instead of assuming from the presence of `rsi2_*` keys. Only
`daily_standalone_v2.json` (J225, already paused) has `rsi2` in its
`strategies` list — every other live config is `["ibs"]` only, so the
`rsi2_*` fields sitting in `confluence_both_v2`/`confluence_longonly_v2`
are inert, not a live gap. `confluence_both_v2` does run IBS on both
sides for US100 (`ibs_short_above_bps: 8000`) — tested the short side
specifically: 52 trades, 48.1% win, +28bps, confirms in both halves
alongside the long side. No changes needed there.

Live IBS roster is now fully evidence-backed: XAUUSD, WTI, US100, SOLUSD
all confirmed positive both halves (long side; US100 both sides). No
remaining instrument is trading on assumption. Paused for cause: NATGAS,
J225. Removed for cause: PLATINUM, BRENT, COPPER, GBPUSD, DOGEUSD.

## Expansion pass: found 2 new confirmed instruments (2026-12-07, same session)

Audits above were defensive (prune what's broken). This pass went
looking for new signal instead, to offset the frequency lost from
pruning — the standing goal is more frequency without sacrificing win
rate, and that has to come from genuinely new evidence, not from
loosening the bar.

Searched `internal/instrument/instrument.go` for symbols that are
already venue-verified AND already have a `MinDealSize` entry (i.e.
immediately tradeable with zero extra broker-verification work) but
aren't in any live config: US500, US30 (indices), BTCUSD, XRPUSD
(crypto, via Binance USDT proxies). Tested all 4 against the same
overlay as everything above:

| Instrument | Trades | Full | First half | Second half | Verdict |
| --- | --- | --- | --- | --- | --- |
| US500 | 176 | +27bp | +29bp | +13bp | **positive both halves** — added to `confluence_longonly_v2` |
| US30 | 172 | +21bp | +17bp | +11bp | **positive both halves** — added to `confluence_longonly_v2` |
| BTCUSD (BTCUSDT proxy) | 75 | -3bp | -99bp | +9bp | negative, not added |
| XRPUSD (XRPUSDT proxy) | 65 | -2bp | +12bp | -193bp | negative, not added |

`confluence_longonly_v2` is now `[XAUUSD, WTI, US500, US30]`, restarted
and confirmed via its banner. Note US500/US30 are correlated with each
other and with US100 (already live in `confluence_both_v2`) — three
correlated US-equity-index IBS positions can now fire together; the
position/exposure caps raised earlier (8 positions / 45%) are the
backstop for that, not a separate control added here.

Other registered-but-unverified instruments exist (PALLADIUM, WHEAT,
CORN, SOYBEAN, COTTON, DE40, FR40, UK100, ETHUSD, ADAUSD, LTCUSD,
DOTUSD, AVAXUSD) but lack a `MinDealSize` entry — adding them would need
a live `GET /api/v1/markets/{epic}` broker-size verification first, not
just a backtest. Left untouched this session; a natural next expansion
target if this one proves out.

## Correction: mrlab gave false negatives, redone with the right tool (2026-12-07, same session)

Found this mid-expansion, cross-checking against `internal/execution/sizing.go`'s
`MeasuredIBSStats` table (the project's actual production-promotion ledger)
and noticing it already marked NATGAS, PLATINUM, COPPER, DOGEUSD, US500,
US30, WTI, and XAUUSD `Robust: true` — directly contradicting several of
today's `mrlab`-based "not robust" verdicts above (NATGAS, PLATINUM, COPPER,
DOGEUSD) that had already led to real config changes (pausing NATGAS,
removing PLATINUM/COPPER/DOGEUSD from live configs).

Root cause: `cmd/mrlab`'s `-hold -trend-filter-bars` flags, used throughout
this session as an approximation of the deployed overlay, have no
equivalent of `ibs_strength_exit_bps` (the real exit rule) and force every
trade to the full hold length. The real tool, `cmd/ibsv2`, confirmed
average hold is only ~1.7-2.0 bars (the strength exit fires on ~100% of
trades) — nothing like mrlab's forced 10-bar hold. mrlab was measuring an
entirely different, much slower-exiting strategy than what's actually
deployed, and its numbers cannot be trusted for anything with a
strength-exit rule. `cmd/ibsv2` also reports drift-adjusted edge (mean
return minus a same-N random-entry baseline), the project's real
robustness metric, not raw mean return — mrlab reports raw return only.

Redid every symbol touched this session through `cmd/ibsv2 -side long
-split-date 2023-11-10` (the methodology `MeasuredIBSStats`'s own comments
cite), reading the drift-adjusted `edge` column, both halves:

| Instrument | Pre-split edge | Post-split edge | Verdict | Correction |
| --- | --- | --- | --- | --- |
| NATGAS | +13.71bp | +7.08bp | robust | **restored** — unpaused `ibs_longonly_v2` |
| PLATINUM | +27.75bp | +79.98bp | robust | **restored** — back in `confluence_both_v2` |
| COPPER | +15.66bp | +27.40bp | robust | **restored** — back in `confluence_longonly_v2` |
| DOGEUSD | +488.68bp | +35.97bp | robust | **restored** — back in `crypto_v2` |
| US100 (both sides) | +15.82bp | +19.77bp | robust | no change, already live |
| US500 | +1.14bp | +16.45bp | robust (thin pre-split) | no change, already live |
| US30 | +3.04bp | +11.46bp | robust (thin pre-split) | no change, already live |
| XAUUSD | -1.25bp | +9.52bp | **not robust by this exact test** — but carries `Robust: true` in `MeasuredIBSStats` from the project's own prior, presumably differently-windowed measurement. Left live, flagged below, not touched on a single re-test. |
| WTI | +26.61bp | -46.85bp | **not robust by this exact test** — same situation as XAUUSD, carries `Robust: true` in the production ledger already. Left live, flagged below. |
| SOLUSD | +243.61bp | +78.10bp | robust | no change |
| ADAUSD | +168.02bp | +50.77bp | robust, clears the >=30-trades/half bar this time (round 8 rejected it only for sample thinness) | **added** to `MeasuredIBSStats`/`crypto_v2`, now actually tradeable (was in the config but not sized before this) |
| COTTON | +48.94bp | -113.30bp | not robust | **removed** from `confluence_longonly_v2` — today's earlier addition was wrong, mrlab's fault |
| XRPUSD, AVAXUSD | positive pre-split | negative post-split | not robust | re-confirmed correctly excluded (same verdict mrlab gave, for once) |
| BRENT, GBPUSD, J225 | — | — | not robust under ibsv2 too | no change — mrlab happened to get these three right |

**Open discrepancy, not resolved, flagged rather than acted on alone:**
XAUUSD and WTI fail a same-methodology, same-split-date retest done today,
yet both carry `Robust: true` in `MeasuredIBSStats` from earlier research
that likely used a different window or split point before more recent data
existed. Both are currently live. This needs a deliberate re-measurement
(not a drive-by correction) before touching either — XAUUSD in particular
is this spec's own flagship instrument. Left exactly as-is pending that.

Net roster after this correction: `confluence_longonly_v2` = [XAUUSD, WTI,
US500, US30, COPPER], `confluence_both_v2` = [US100, PLATINUM],
`ibs_longonly_v2` = [NATGAS] (unpaused), `crypto_v2` = [SOLUSD, ADAUSD,
DOGEUSD], `standalone_v2` = [J225] (still paused). All 9 watchdog processes
restarted and confirmed via their own banners' `tradeable` line.

Lesson for next time: `cmd/ibsv2`/`cmd/rsi2v2` are the only tools that
replicate the deployed overlay's exit rule; `mrlab` is a cruder, older
harness that should not be used to make live promotion/demotion decisions
on anything with a strength-exit rule, confluence, or swap cost. Use it
only for the oldest, simplest hold-N-bars v0.1 checks this doc opens with.

## XAUUSD/WTI resolved: one was never a real conflict, the other is real (2026-12-07, same session)

**XAUUSD was never actually contradicted — it's structurally inert, by
design, not by accident.** `internal/execution/sizing.go` marks XAUUSD
"CONFLUENCE-ONLY" (its IBS-alone edge sign-flips; only the IBS+RSI2
agreement bucket is validated), but `ConfluenceOnlySymbols`/
`ConfluenceBoostSymbols` are both empty maps with an explicit comment:
"Live confluence routing is disabled: the forward execution journal has
no closed CONFLUENCE trade with a win. Keep MeasuredConfluenceStats for
research, but leave these routing sets empty until confluence records a
demo win." That's a deliberate prior decision, not a bug — left exactly
as-is, not touched. Combined with XAUUSD having no `MeasuredIBSStats`
entry at all, this means XAUUSD's `execute.go` dispatch falls through
every case and silently drops every signal (`continue`) — confirmed via
`data/demo_executions.jsonl`: zero XAUUSD events, ever. It was listed as
"tradeable" in the startup banner (true only because it has a
`MeasuredConfluenceStats` entry) while mechanically never placing a
single order. Today's "not robust" IBS-alone retest is simply consistent
with why it was marked confluence-only in the first place — there was
never a real disagreement to reconcile. **Removed XAUUSD from
`confluence_longonly_v2`** since it contributed nothing and the
"tradeable" banner was misleading about it.

**WTI is a real, confirmed regression — removed.** Re-ran `cmd/ibsv2`
across 5 different split dates (2022-06-01 through 2024-01-01) to rule
out one-split-point noise: post-split edge is negative at every single
one (-17.74, -23.23, -24.58, -39.93bp), consistently, not a fluke of
where the line is drawn. WTI's `MeasuredIBSStats` entry (`Robust: true`,
measured in an earlier session) no longer reflects current data — the
edge has genuinely decayed or the regime has shifted since that
measurement. Treated this the same as every other "not robust" verdict
this session: **removed from `confluence_longonly_v2`** despite
disagreeing with the production ledger, because a fresh, properly-tooled,
multi-split-date retest is stronger evidence than an older single-point
measurement. `MeasuredIBSStats`'s WTI entry itself was deliberately left
untouched (not deleted) — this needs its own dedicated pass to decide
whether to update/retire the ledger entry, not a drive-by edit while
fixing a live config.

`confluence_longonly_v2` is now `[US500, US30, COPPER]`. Restarted,
confirmed via its banner. Net: the one standing "open discrepancy" from
the correction above is now fully resolved — one side was a
misunderstanding (XAUUSD), the other was real and acted on (WTI).

## The idea

Internal Bar Strength is where the close sits inside the bar's own range:
`IBS = (close − low) / (high − low)`, 0 at the low, 1 at the high. The
documented effect (Pagonidis 2013, US equity ETFs): low-IBS closes tend to
bounce, high-IBS closes tend to fade. One bar, no window, pure integer
arithmetic — the cheapest possible mean-reversion signal to test.

The literature warns twice over: the effect is documented only on US equity
ETFs (absent in UK/German/French/Australian index ETFs), and a high win rate
is not profit — mean reversion's per-trade edge is small, so cost takes a
larger share than from a trend trade.

## The decisive test: signal vs drift

A fixed-hold long after a low-IBS close looks profitable on any instrument
with upward drift (crypto, gold) for the same reason RSI-2 "works" on SPY: the
drift, not the signal. So the measurement that matters is the forward return
of signal bars MINUS the all-bar baseline (the drift). Daily bars, full
history to 2026-11:

| Instrument | All-bar next-day | IBS≤0.2 edge | IBS≥0.8 edge | Verdict |
| ---------- | ---------------- | ------------ | ------------ | ------- |
| EURUSD     | −0.1 bps         | −0.0 bps     | −0.9 bps     | no effect |
| XAUUSD     | +3.8 bps         | **+6.3 bps** | **−2.3 bps** | real, correctly signed |
| BTCUSDT    | +15.6 bps        | −2.6 bps     | −10.2 bps    | wrong sign — daily BTC continues, not reverts |
| ETHUSDT    | +18.7 bps        | **+16.7 bps**| **−16.5 bps**| strong, correctly signed |

"Edge" is the signal's forward return minus the drift. A real IBS effect needs
the low-IBS edge clearly positive AND the high-IBS edge clearly negative. That
holds on XAUUSD and ETHUSDT, not on EURUSD (flat) or BTCUSDT (wrong sign).

## Tradeability (why it is not promotable yet)

- **EURUSD**: no effect. Consistent with the "US-only" literature; FX majors
  do not show it.
- **BTCUSDT**: the daily positive is pure drift; the reversion edge is the
  wrong sign (low closes keep falling), so BTC daily is momentum, not
  reversion.
- **XAUUSD**: a genuine +6.3 bp reversion edge, but round-trip cost on gold is
  ~5 bp, so the net is marginal and the `mrlab` hold-1 run split +9 bp / −4 bp
  across halves — not robust as specified.
- **ETHUSDT**: the strongest signal (+16.7 / −16.5 bp), both halves positive
  net of a 20 bp crypto fee (+20 / +8 bp per trade, 55% win). But the long
  side leans on ETH's exceptional 2019-2026 drift as much as on reversion, and
  a 135%-of-return drawdown shows the risk profile is ugly. One instrument,
  one historic bull market — not yet an edge to trade.

The win rates observed (45-55% on a fixed 1-bar hold) are NOT the 70-85% the
marketing cites; those come from RSI-2 on SPY with a 200-SMA filter and an
exit-on-strength rule, i.e. equity drift plus a favourable exit, not IBS alone.

## What would make this promotable

1. Confirm the XAUUSD/ETHUSDT effect is not just 2020-2021 by re-measuring on a
   clean holdout after 2023.
2. Long-only with a trend filter (the literature's required overlay;
   `mrlab -trend-filter-bars`), which should cut the drawdown.
3. Tune the exit: Connors exits on a strength signal, not a fixed hold; a
   fixed hold understates both win rate and expectancy.
4. Stress the crypto cost at the fee for the median price, not a flat bp — the
   same gap that produced a fake continuation edge.

This is the first signal worth developing further. It is also still a long way
from a high-win-rate tradeable bot, and nothing emits to Telegram until a
holdout confirms it.

## v0.2 — trend filter + exit-on-strength, measured honestly

Implemented points 2-3 of the list above (`internal/strategy/scan.IBS`'s
`TrendFilterBars`/`StrengthExitBps` fields; `cmd/stratlab -ibs-trend-filter-bars
-ibs-strength-exit-bps`): long-only above a 200-bar SMA, exit as soon as a
later bar's own IBS crosses back to >=50% (instead of always holding a fixed
1 bar), capped at a 10-bar max hold. All three parameters are stated priors
from the published Connors RSI-2 methodology, decided before looking at any
new result, not fitted to this data.

Measured with `cmd/ibsv2` (percentage-of-price returns and a proper
unconditional-baseline drift comparison per holding length — `stratlab`'s
fixed `RiskUnitTicks` R-conversion is MISCALIBRATED for IBS on high-priced
instruments: it produced +24R and +119R on XAUUSD/BTCUSDT, nonsense numbers,
because a fixed tick risk unit doesn't scale with a $3,900 gold price or a
$76,000 BTC price. This is a known, separate, not-yet-fixed issue — use
`ibsv2`'s bps-of-price convention for any IBS measurement until `stratlab`'s
R-unit handling is corrected for this strategy):

| Instrument | Status | Full | 1st half | 2nd half | Win% |
|---|---|---|---|---|---|
| XAGUSD | **genuine fresh holdout, never used before** | +12.78bp edge | **+19.66bp** | **+4.37bp** | 56-60% |
| EURUSD | previously "no effect" under v0.1's raw signal | +6.89bp edge | +9.88bp | +3.32bp | 54-67% |
| XAUUSD | previously confirmed under v0.1 | +1.69bp edge | −1.83bp | +7.16bp | 57-62% |
| ETHUSDT | previously confirmed under v0.1 | +13.56bp edge | +40.94bp | −4.51bp | 60-65% |
| BTCUSDT | previously wrong-signed under v0.1 | −25.82bp edge | −37.92bp | −18.40bp | ~62%* |

`*` BTCUSDT's win rate is misleadingly high because mean return is small and
positive while drift is large — most of the "wins" are smaller than the
baseline, which the edge column (mean return minus baseline) correctly shows
as strongly negative. Win rate alone would be the wrong read here.

**Honest verdict: 2 of 5 instruments confirm (XAGUSD, EURUSD), both halves
positive net of cost — the project's cross-instrument bar on paper, but not
confident enough to flip `Validated()`.** The two instruments v0.1 found
promising (XAUUSD, ETHUSDT) flip sign between halves under this exact same
v0.2 overlay, and BTCUSDT remains wrong-signed. A result that confirms on a
genuine holdout plus one previously-negative instrument, while the
previously-positive instruments stop confirming, is not yet the stable,
broad effect needed before trusting it with real signals — it is the best
lead this project has produced, not a finished edge. `scan.IBS`'s
`Validated()` stays `false`; `TrendFilterBars`/`StrengthExitBps` default to 0
(disabled) so existing callers see no behavior change unless they opt in.

This is the strongest lever found this session. It is also still a long way
from a stable, broadly-confirmed tradeable bot, and nothing emits to Telegram
until more instruments confirm it.

## Negative results recorded elsewhere

- `continuation-0.1.0` (break-and-retest): negative, both entry modes — see
  `docs/CONTINUATION_SPEC.md`.
- `crt-0.1.0` (Candle Range Theory): no edge — see `docs/CANDLE_RANGE_SPEC.md`.
- ICT named patterns (order blocks, fair value gaps, liquidity sweeps, Silver
  Bullet): no public mechanical test shows an edge, and several lose with
  significance; the one survivor (Optimal Trade Entry) reduces to "buy a
  pullback in a trend" with its Fibonacci precision shown to be irrelevant.
  Not built here; recorded so it is not re-litigated without new evidence.

## US equity indices — US100 confirms, US500/US30 do not survive a longer sample

The literature this whole detector is based on (Pagonidis 2013) documents
the IBS effect on US equity ETFs/indices specifically — an asset class this
project had never actually tested; `instrument.go` carried US500/US100/US30
as `Unverified` leftovers outside the research universe. Verified their
real Capital.com epics (`GET /api/v1/markets`: tickSize 0.1, pipPosition 0,
scalingFactor 1 on all three — 1 decimal place, corrected from the carried-
over 2-digit guess) and tested the same v0.2 config as the confirmed FX/
metals result (`trend_bars=200`, `ibs_long_below=2000bps`,
`ibs_exit_above=5000bps`, `max_hold=10`, 2bp cost):

| Instrument | Sample | Full edge | Pre-split | Post-split | Verdict |
|---|---|---|---|---|---|
| US500 | 2y (60 trades) | +20.82bp | +38.42bp (13 trades) | +15.95bp (47) | looked great, too few trades/half |
| US500 | **6y (228 trades)** | +6.91bp | **−6.81bp** (89) | +15.70bp (139) | **not robust** |
| US100 | 2y (56 trades) | +19.38bp | +47.04bp (13) | +11.02bp (43) | looked great, too few trades/half |
| US100 | **6y (205 trades)** | +14.34bp | **+15.95bp** (77) | **+13.37bp** (128) | **confirms, both halves, proper sample** |
| US30 | 2y (68 trades) | +29.17bp | +15.03bp (17) | +33.89bp (51) | looked great, too few trades/half |
| US30 | **6y (219 trades)** | +4.49bp | **−12.79bp** (86) | +15.66bp (133) | **not robust** |

The lesson repeats one more time, in the opposite direction from usual: a
short 2-year window made ALL THREE indices look like a clean confirmation
(60-85% win rates, every half positive) — but that sample only had 13-17
trades per half, under this project's own 30-trade floor. Re-run on 6 years
with proper statistical power (77-139 trades/half), US500 and US30 both
flip negative in their first half and don't survive; only **US100
(Nasdaq)** holds up in both halves on a real sample.

**US100 is a genuine third confirming instrument**, alongside XAGUSD and
EURUSD — a different asset class entirely, which is the kind of breadth
the project's promotion rule is actually looking for. It is not perfectly
independent of US500/US30 (same equity-index family), so one more fresh
confirmation outside all three families already tried (FX, metals, US
equity indices) would still be the stronger bar to clear before flipping
`Validated()`. Added to the live daily IBS forward test
(`docs/examples_watch_forward_daily_ibs_v2.json`) alongside XAGUSD/EURUSD —
still labelled UNVALIDATED, now collecting real forward data on 3
confirmed instruments instead of 2.

## Breadth search, round 2 — non-US indices and more FX crosses: nothing new

Tried to widen the confirmed set further, same locked v0.2 config, same
discipline:

- **GBPUSD, AUDUSD, USDCAD, USDJPY** (2y daily, same threshold): all
  negative full-sample edge (−2.35 to −12.35bp). No new FX confirmations.
- **DE40 (DAX), J225 (Nikkei), FR40 (CAC40), UK100 (FTSE)** — verified
  real Capital.com epics (same `GET /api/v1/markets` check, tickSize 0.1),
  6-year sample: DE40 outright negative; J225/FR40/UK100 all show the
  identical halves-flip pattern as US500/US30 (negative first half,
  positive second) — not robust. The "equity index" asset class edge does
  NOT generalize beyond US100 specifically.

## Important correction — XAGUSD's confirmation does not survive a harder retest

Re-tested XAGUSD on a uniform 6-year window (2020-11 to 2026-11, split at
the midpoint, same as every other instrument in this document) instead of
whatever window/split produced the original "genuine fresh holdout"
result above. Result: full-sample edge is still positive (+4.24bp,
152 trades), but **the first half is strongly negative (−35.72bp, 59
trades)** — it does not clear the both-halves bar on this window. This
contradicts the earlier claimed confirmation and must be stated plainly
rather than quietly kept: XAGUSD's result is split-point-sensitive, the
same fragility every other "lead" in this project has shown. It stays in
the live forward test (more real data is the only way to settle this), but
is NOT treated as equally confirmed to EURUSD/US100 going forward — see
`internal/execution/sizing.go`, where it is explicitly flagged
`Robust: false` and sized down accordingly.

## Threshold widening (more frequent signals) — tested, dilutes the edge

Asked whether loosening the IBS trigger (30%/70% instead of 20%/80%, i.e.
acting on more "near-extreme" readings) gets more trades without losing
the edge, same 6-year windows:

| Instrument | Config | Trades | Full edge | First half | Second half |
|---|---|---|---|---|---|
| EURUSD | 20/80 (baseline) | 149 | +6.32bp | +7.58bp | +5.60bp |
| EURUSD | 30/70 (widened) | 231 | +2.67bp | +1.76bp | +3.08bp |
| US100 | 20/80 (baseline) | 205 | +14.34bp | +15.95bp | +13.37bp |
| US100 | 30/70 (widened) | 326 | +3.01bp | **+0.85bp** | +4.24bp |
| XAGUSD | 20/80 (baseline) | 152 | +4.24bp | −35.72bp | +29.60bp |
| XAGUSD | 30/70 (widened) | 249 | −4.26bp | −35.35bp | +13.64bp |

**More trades, but every instrument's edge shrinks, and US100's first half
nearly vanishes (+0.85bp — noise).** This is exactly the expected
mean-reversion tradeoff (a more extreme IBS reading is a stronger signal;
a near-average one is weaker), not a surprise, but it means the threshold
is NOT a free lever for frequency — not deployed. The live config stays at
the tight 20%/80% threshold.

## Realistic trade frequency on what is actually confirmed

EURUSD: 149 trades / 6y ≈ 25/yr ≈ 1 every 2 weeks. US100: 205/6y ≈ 34/yr ≈
1 every 1.5 weeks. XAGUSD: unstable, don't count on it. Combined across
all 3 (independent fire conditions, so roughly additive): realistically
**1-3 signals a week**, not multiple a day — this is a mean-reversion
signal on daily bars; it fires when a bar closes at an extreme, which by
definition does not happen every day. There is no version of this specific
edge that fires more often without diluting itself, per the threshold test
above.

## Position sizing (`internal/execution/sizing.go`)

Every daily IBS signal now carries a `suggested_risk_pct` (also shown in
the delivered text as "risk X% of equity"), computed per-instrument from
real `ibsv2` win-rate/avg-win/avg-loss stats via half-Kelly, hard-capped
at 2% of equity, and discounted to 25% of that for any instrument whose
backtest halves disagree (currently just XAGUSD, per the correction
above). EURUSD and US100's raw half-Kelly outputs (8.4% and 14.4%) both
hit the 2% ceiling — a reminder that literal Kelly off a ~150-200 trade
sample routinely overstates what's sane to risk, which is exactly why the
ceiling exists rather than trusting the formula on its own.

## Breadth search, round 3 — crypto, commodities, more FX crosses

Continued the breadth search with the three asset classes not yet tried.

- **Crypto (BTCUSDT, ETHUSDT, ~7.8y Binance daily)**: matches the original
  v0.1 finding exactly, now re-measured with the real avg-win/avg-loss
  numbers — BTCUSDT wrong-signed (edge −25.82bp), ETHUSDT halves disagree
  (+47.74bp / −31.06bp). No change.
- **Commodities beyond gold/silver**: verified real Capital.com epics
  (`OIL_CRUDE`, `OIL_BRENT`, `NATURALGAS`, `COPPER` — none matched the old
  2-digit "Unverified" energy guess; corrected precision to 3/3/4/5 digits
  respectively). 6-year sample:

  | Instrument | Trades | Full edge | First half | Second half | Verdict |
  |---|---|---|---|---|---|
  | WTI | 124 | −11.13bp | +23.57bp | **−50.60bp** | not robust |
  | BRENT | 115 | +42.37bp | +126.61bp | **−43.33bp** | not robust |
  | **NATGAS** | **185** | **+9.22bp** | **+9.31bp** | **+9.14bp** | **confirms — both halves close and positive** |
  | COPPER | 188 | +15.03bp | **−6.32bp** | +26.32bp | not robust |

  **NATGAS is a fourth confirming instrument** — a commodity outside every
  family tried so far (FX, metals, US equity index), with the most
  internally consistent halves of anything measured in this document
  (+9.31 / +9.14bp — nearly identical, not just both-positive). Added to
  the live daily IBS forward test and the sizing table.

- **More FX crosses (EURGBP, EURJPY, GBPJPY, AUDJPY, NZDUSD, USDCHF, 2y)**:
  all have too few trades (16-34 total, well under the ≥30-per-HALF floor)
  to say anything. Several look exciting full-sample (AUDJPY +11.08bp,
  USDCHF +7.29bp) but with 7-16 trades per half that is noise, not
  evidence — not pursued further; would need several more years of data
  before these crosses are even measurable, let alone confirmed.

Updated live config: `["XAGUSD", "EURUSD", "US100", "NATGAS"]`, still all
labelled UNVALIDATED pending one more instrument confirmation outside
these four families (FX, metals, US equity index, energy) before
`Validated()` is considered.

## Breadth search, round 4 — more commodities: PLATINUM confirms (5th instrument)

Continued the commodity sweep that found NATGAS: verified 6 more real
Capital.com epics (PLATINUM, PALLADIUM, WHEAT, CORN, SOYBEAN, COTTON via
`USCOTTON`). Note: WHEAT's own Capital.com history has a persistent data
defect — `tradex candles` rejected it with "invalid candle OHLC geometry"
at three different start dates tried (2020, 2022, 2023); skipped rather
than worked around, since silently patching a vendor's bad bar is exactly
the kind of thing this project's candle validation exists to catch, not
bypass.

| Instrument | Sample | Trades | Full edge | First half | Second half | Verdict |
|---|---|---|---|---|---|---|
| **PLATINUM** | 6y | **128** | **+58.32bp** | **+22.22bp** (40) | **+74.72bp** (88) | **confirms — both halves positive** |
| PALLADIUM | 6y | 94 | −6.78bp | −135.05bp | +42.26bp | not robust |
| CORN | ~4.4y | 77 | −28.82bp | — | — | negative |
| SOYBEAN | ~4.4y | 88 | −2.89bp | — | — | negative |
| COTTON | ~4.4y | 101 | −48.58bp | −77.78bp | +23.92bp | not robust |

**PLATINUM is a fifth confirming instrument** (pre-split 40 trades is
just over the 30-trade floor — thinner than the others, worth another
look once more data accumulates, but both halves genuinely positive, not
a coin flip). Added to the live daily IBS forward test and the sizing
table. Live config is now 5 instruments: `["XAGUSD", "EURUSD", "US100",
"NATGAS", "PLATINUM"]`, spanning FX, metals (two: silver AND platinum),
US equity index, and energy.

## Critical correction — the short side was never measured, and real swap cost matters

Asked to check real overnight financing before trusting any of the above
with money. Two things surfaced, the first bigger than the second:

**`cmd/ibsv2` only ever measured the LONG side.** The live `scan.IBS`
detector fires both long (`LongBelowBps`) AND short (`ShortAboveBps`), and
every live config this whole session has had `ibs_short_above_bps: 8000`
enabled — meaning roughly half the signals actually delivered to Telegram
all week (every SELL IBS signal) had NO measured backtest behind them at
all. Extended `ibsv2` with `-side long|short|both` to fix this gap, then
measured the short side on all 5 instruments (6y, same config):

| Instrument | Short trades | Full edge | First half | Second half | Verdict |
|---|---|---|---|---|---|
| **US100** | 111 | +43.49bp | +46.84bp (91) | +28.25bp (20, thin) | confirms |
| **PLATINUM** | 147 | +10.60bp | +4.00bp (83) | +19.17bp (64) | confirms |
| EURUSD | 179 | +1.26bp | +10.23bp | **−11.18bp** | not robust |
| NATGAS | 169 | −4.54bp | −18.05bp | +3.70bp | not robust |
| XAGUSD | 139 | **−36.99bp** | −40.01bp | −30.45bp | negative, both halves |

**Real overnight swap rates** (pulled live from `GET
/api/v1/markets/{epic}` on 2026-11-10, in bps/day, positive = cost):

| Instrument | Long swap | Short swap |
|---|---|---|
| EURUSD | +1.584 | −0.762 (credit) |
| US100 | +2.221 | +0.002 |
| NATGAS | +1.096 | +1.096 |
| PLATINUM | +1.363 | −0.541 (credit) |
| XAGUSD (SILVER) | +3.799 | −2.977 (credit) |

None of the bp numbers reported anywhere in this document before today
included this — only spread + slippage. Re-measured every instrument with
real swap applied (avg hold ~1.7-2.0 days = 1-2 overnight charges/trade):

- **US100 (both sides + swap)**: 316 trades, edge +22.44bp, halves
  +31.09/+12.63bp — survives.
- **PLATINUM (both sides + swap)**: 275 trades, edge +31.87bp, halves
  +9.35/+50.10bp — survives.
- **EURUSD (long only + swap)**: 149 trades, edge +2.95bp (down from
  +6.32 without swap), halves +4.03/+2.35bp — survives, but thinner.
- **NATGAS (long only + swap)**: 185 trades, edge +7.32bp, halves
  +7.54/+7.13bp — survives, barely changed.
- **XAGUSD (long only + swap)**: edge flips to **−2.50bp full-sample**
  (was +4.24 without swap), halves still disagree (−43.76/+23.67bp).

**Action taken:**
- **XAGUSD removed entirely** from both the live forward test and the
  sizing table. Three independent checks have now gone against it (the
  uniform-6y-window retest, the short-side test, and now real swap cost)
  — that is no longer "shaky," it is rejected.
- **EURUSD and NATGAS**: kept LONG ONLY. Short-side signals disabled
  (`ibs_short_above_bps: 0`) — they were firing live with no measured
  basis, and now measured, they don't confirm. Moved to a separate config,
  `docs/examples_watch_forward_daily_ibs_longonly_v2.json`.
- **US100 and PLATINUM**: kept trading BOTH sides — the only two
  instruments where both long and short independently confirm, and both
  survive real swap cost. `docs/examples_watch_forward_daily_ibs_v2.json`.
- `internal/execution/sizing.go` rewritten to match exactly what each live
  config now emits, with stats net of real swap cost, not just spread.

This is the single most consequential check performed on this strategy to
date — it is the difference between "a measured edge" and "a measured
edge on one side of the trade, running both sides live by accident."

## Intraday IBS (1h / 15m) — tested, not confirmed

The literature's IBS effect is documented on DAILY bars only; it was worth
checking whether it survives at the timeframes `tradex watch` can actually
poll fast on (15m, 1h), same parameters as the v0.2 daily config
(`trend_bars=200`, `ibs_long_below=2000bps`, `ibs_exit_above=5000bps`,
`max_hold=10` — bar counts carried over unchanged, not recalibrated per
timeframe):

| Instrument | Timeframe | Sample | Full edge | Pre-split | Post-split | Verdict |
|---|---|---|---|---|---|---|
| EURUSD | 15m | 327 trades, ~60d | −2.63bp | −2.93bp | −2.54bp | negative, consistent |
| EURUSD | 1h | 115 trades, ~60d | −2.18bp | −0.93bp | −3.50bp | negative, consistent |
| XAGUSD | 15m | 334 trades, ~60d | −0.91bp | −4.16bp | +1.68bp | halves disagree |
| XAGUSD | 1h | 188 trades, ~180d | +4.36bp | **−0.01bp** | **+8.46bp** | halves disagree |

EURUSD's daily edge does not transfer intraday at all (negative at both 15m
and 1h, both halves). XAGUSD's 1h run looked promising on a short ~60-day
sample (85 trades, +8.25bp, pre-split +7.36bp/77 trades) — but re-run on a
proper ~180-day split, the first half flattens to +/-0bp and only the
second half carries the edge. Same pattern as every other "confirms on one
cut of the data" result in this project: not promotable. The daily
timeframe remains the only one with a measured, if still narrow (2/5
instruments), IBS edge.

## First real demo execution (2026-11-11)

Built `tradex execute` — the first code in this project with order
authority at all. `internal/feed` stays read-only (unchanged, still
guarded by its own test); a brand new `internal/broker` package is the
only thing allowed to place or close a position, and it hard-refuses to
construct unless the configured base URL contains "demo" — not a config
flag, a code-level refusal.

**Risk controls** (`internal/execution/risk.go`), all hard gates, not
advisory:
- Per-trade risk: existing half-Kelly sizing, capped at 2% of equity.
- Max 4 open positions at once, max 25% of equity committed as margin.
- Soft daily loss cap (5% of equity): blocks new entries for the rest of
  the UTC day, persisted across restarts so a crash/restart can't reset
  the counter to zero.
- Hard daily loss cap (9%): force-closes every open position immediately,
  in addition to blocking entries.
- Manual kill switch: presence of `data/KILL_SWITCH` blocks all new
  entries, independent of everything else working correctly.
- A second, independent notional backstop (never >15% of equity in one
  trade) in case the margin-factor math itself has a unit error.
- Every protective stop is MANDATORY and broker-side — `PlaceOrder`
  refuses to submit without one. This is NOT the backtested exit rule
  (IBS has no price stop at all, by design, only time/condition exits) —
  it's a safety floor added specifically for real orders, sized at 3x the
  instrument's measured average loss so it essentially never fires under
  normal conditions.

**A real bug caught during verification, not a hypothetical one**:
Capital.com's `/api/v1/confirms/{dealReference}` endpoint returned a
`dealId` that did NOT match the actual open position's `dealId` — closing
by that ID would have silently failed to find the position, every time.
Caught by placing one real $111-notional EURUSD demo order, confirming it
in `/api/v1/positions`, and discovering the IDs didn't match. Fixed by
having `PlaceOrder` look the real position up by epic/direction/size
match instead of trusting the confirm's own field. Re-verified end to end:
placed, confirmed open with the correct ID and stop level, closed,
confirmed gone. Deleted the one-off manual test afterward; the fix and a
permanent demo-URL-refusal test are what's committed.

**Live now, both switched from `watch` to `execute`** (places real demo
orders in addition to the same Telegram/journal delivery `watch` always
did): `docs/examples_watch_forward_daily_ibs_v2.json` (US100, PLATINUM,
both sides) and `docs/examples_watch_forward_daily_ibs_longonly_v2.json`
(EURUSD, NATGAS, long only). Only symbols present in
`execution.MeasuredIBSStats` are ever traded — an unmeasured symbol in a
config gets no order, by construction.

**Known limitations, stated plainly:**
- Margin-factor and min-deal-size values are hardcoded from one live API
  check (2026-11-11) for exactly these 4 instruments — not re-verified
  periodically, could drift if Capital.com changes contract terms.
- `EURUSD`'s min deal size unit semantics (`POINTS`, value 100) are not
  fully understood — the notional backstop exists specifically to catch a
  misunderstanding here before it becomes an oversized order.
- There is a pre-existing, more mature broker abstraction
  (`internal/broker/ctrader`, `internal/broker/paper` — a different
  broker, with its own circuit breaker/safety-gate/idempotency machinery)
  already in this codebase, apparently from earlier unrelated work. Not
  consolidated with this new Capital.com client — worth doing later, not
  done now.
- This is demo money. Nothing here has been asked to run on a live
  account, and `internal/broker` cannot be pointed at one without a
  deliberate code change.

## Intraday RSI2 (15m, late session) — deployed 2026-11-28, REJECTED 2026-12-04

The project's first live intraday mean-reversion deployment: EURUSD/USDJPY,
15m, restricted to 16:00–21:00 UTC (NY afternoon into close) rather than
the full session, with `rsi2_long_below_bps=250`,
`rsi2_strength_exit_bps=7500`, 32-bar (8h) max hold, 2bp max-spread gate.
At deployment, `MeasuredRSI2Stats["EURUSD"/"USDJPY"]` showed EURUSD 236
trades (65.3% win, both halves positive +1.25/+0.36bp) and USDJPY 200
trades (67.5% win, +1.57/+0.56bp) — see `docs/examples_watch_forward_intraday_rsi2_v1.json`.

**What went wrong**: that measurement used an exploratory Python RSI(2)
implementation with EMA-style smoothing (alpha=1/2), not this project's own
production `features.RSI2Bps`, which uses only the last two close-to-close
moves with no carried state. The two equations select a different, mostly
non-overlapping set of signal bars (Jaccard overlap of only ~0.10-0.12
between the EMA and raw signal sets on the same data) — they are
genuinely different signals, not a rounding difference.

**Remeasured 2026-12-04** on the real production equation, same live
config, real Capital.com bid/ask 15m history (2024-01-01 22:00 through
2026-12-04, 2022–2023 unavailable from this feed), next-bar ask entry,
bid-side exit, stop-first intrabar resolution, and a concrete non-circular
fixed protective stop (30bp EURUSD / 40bp USDJPY, chosen well above any
observed average loss so it rarely binds):

| Symbol | Sample | Win% | Avg win | Avg loss | Mean/trade | PF | Chronological halves |
|---|---|---|---|---|---|---|---|
| EURUSD | 1,743 | 57.3% | 3.65bp | 5.82bp | −0.318bp | 0.868 | −0.385bp / −0.250bp (both negative) |
| USDJPY | 1,684 | 60.5% | 4.17bp | 6.69bp | −0.071bp | 0.972 | 2024 −0.462bp; 2025-latest +0.137bp but its own 2nd half −0.173bp |

Neither clears the project's half-Kelly admission test
(`p - (1-p)/b > 0`) on the real numbers. **Decision: rejected, not merely
paused.** `EURUSD`/`USDJPY` were removed outright from
`MeasuredRSI2Stats` (not left as `Robust: false`) so `RSI2RiskPct` and
`IsValidated("RSI2", ...)` both now correctly refuse these symbols;
`pause_new_entries` was also set on the live config as a second,
independent safeguard; the running executor was rebuilt and restarted on
the corrected binary. Existing open-position management/reconciliation
kept running throughout — only new entries were blocked. Full numeric
detail and the separate (also negative) fixed-target-overlay test are in
`docs/take-profit-targets/README.md`. A real edge here would need a new
signal or parameter set measured positive on the production equation
across both halves — not a reversion to the EMA-based numbers.

## Daily RSI2 FX crosses — independent remeasurement (2026-12-05)

USDCAD/AUDJPY/EURJPY/EURGBP were already excluded from live trading on
2026-11-26 for a capital-concentration reason (thin edge vs stronger
instruments), not because they were disproven — see the commit note under
"Breadth round 5" / `MeasuredRSI2Stats`'s comment. A fresh, independent
Dukascopy daily mid dataset (2021-01-03 to 2025-12-31, audited: 0
duplicate/nonincreasing timestamps, 0 invalid OHLC, no gaps >4 days) was
pulled to sanity-check whether that cut was leaving good edges on the
table or correctly deprioritizing weak ones.

Remeasured with `cmd/rsi2v2` on the production `features.RSI2Bps`
equation, published-default params (entry RSI2≤10, exit≥70, 200-day trend
filter, 10-day max hold), 2bp generic cost, REAL current Capital.com
overnight swap pulled live via `GET /api/v1/markets/{epic}` (not the
original measurement's swap — rates drift with interest-rate
differentials, so this is today's real rate, not a reproduction), split
at 2024-01-01:

| Symbol | Sample | Win% | Drift-adjusted edge (pre-2024 / post-2024) | Verdict |
|---|---|---|---|---|
| USDCAD | 111 | 64.9% | +2.29bp / +6.79bp | both halves positive — confirms again |
| AUDJPY | 94 | 68.1% | +12.24bp / +1.18bp | both halves positive — confirms, thinning |
| EURGBP | 67 | 64.2% | +4.47bp / +4.08bp | both halves positive — confirms again |
| EURJPY | 115 | 68.7% | **−6.70bp / +2.70bp** | **sign-flips — does NOT confirm on this independent cut** |

USDCAD/AUDJPY/EURGBP held up on fresh, independently-sourced data with a
different (shorter, no-historical-swap-reconstruction) method — the
2026-11-26 decision to deprioritize them for capital concentration looks
sound; they were never disproven, just thin. **EURJPY is the one
exception**: it flips sign on this cut, the same disqualifying pattern
used to reject other candidates throughout this document. It remains
excluded from every live config; this finding is a second, independent
reason not to re-add it without a full fresh remeasurement, on top of the
pre-existing concentration rationale. See `internal/execution/sizing.go`'s
`MeasuredRSI2Stats["EURJPY"]` comment for the same note in code.

No live config or stats entry was changed by this check beyond that
comment — none of these four symbols are in any currently running
`tradex execute` process.
