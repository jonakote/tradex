# Forward-test scorecard: live demo vs backtest expectation (2026-12-20)

`spec: forward-test-scorecard-0.1.0`

ClickUp 1an339rm28k: "compare the live demo results in `data/demo_executions.jsonl`
(win%, avg R/bp, trade count, trades per week) against its `MeasuredStats`
backtest expectation... flag anything whose live results are statistically
outside the backtest range once n >= 20, and anything trading much less
often than the backtest predicted."

## Headline finding: the entire existing demo sample predates a same-day
## re-entry bug fix, and no clean post-fix sample exists yet

`data/demo_executions.jsonl` has 288 `close` events as of this check.
**All 288 predate commit `9ba2f12` (2026-12-18T22:56:55Z)**, which carried
`openTradesFile.LastEntryDay` — the same-day re-entry guard Joshua's own
commit message calls "the KO/NATGAS 2026-12-01 incident fix." The last
close in the file is `2026-12-18T11:03:26Z`, about 12 hours *before* the
fix landed. **Zero closes have happened since.** The 13 live `tradex
execute` processes currently running were all started today
(2026-12-20T20:15 UTC, confirmed via `ps aux`), on a binary built from
current `main` (which includes the fix) — but that's only ~2 hours of
runtime at the time of this check, not enough for a single daily-bar
strategy to complete a round trip yet.

**Practical consequence: there is currently no sample of real demo trades
that reflects the strategies as they actually run today.** Every number
below is pre-fix and, for the daily-interval strategies, contaminated by
the bug this section explains. This scorecard documents that clearly
rather than drawing false conclusions from it, and proposes re-running it
once a real post-fix sample exists (backlog item filed, see bottom).

### The bug, in the live data

`cmd/tradex/execute.go`'s exit-management loop re-evaluates every open
position's exit condition on every hourly poll (`poll_interval: "1h"`)
even though the daily-bar strategies (IBS/RSI2/Confluence) are only
supposed to re-enter a symbol once per trading day. Before the fix, a
position that exited intraday on `strategy_exit` (the oscillator
crossing back through its exit threshold mid-day, using the still-forming
daily candle) was immediately eligible to re-enter the *same* day's
still-"valid" signal — repeating every ~1h for the rest of the day. Each
of these repeat trades only captures a sliver of intraday noise around the
daily pivot, not the real multi-day IBS/RSI2 edge the backtest measured.

This is visible directly in the timestamps. Examples pulled from the raw
journal (all pre-fix):

- **KO (IBS, shares batch)**: 28 closes on 2026-12-01/12-02/12-03, almost
  one every hour (00:28, 01:13, 03:28, 05:28, 06:43, 07:28, 07:49, ...),
  every one a `strategy_exit`, pnl ranging -$0.02 to -$1.94. 3.6% win rate,
  -32.1bp/trade average.
- **NATGAS (IBS)**: 23 closes, same hourly pattern on 2026-12-03 (plus a
  few stray late-November and a 12-17 one after process restarts), 4.3%
  win rate, -17.9bp/trade average.
- **AMZN/META/JNJ/MSFT/V/AAPL (RSI2 and IBS, shares batch)**: same pattern,
  clustered on 2026-12-02/12-03 — this is the exact incident that
  triggered `pause_new_entries: true` on the shares config on 2026-12-03
  (already recorded in `docs/STRATEGY_SUITE.md`'s shares section), now with
  its root cause confirmed in the raw data.
- **US100/PLATINUM (IBS, confluence)**: 73 and 32 closes respectively
  across Nov 17 – Dec 17, same hourly-cadence pattern. Win rate on US100
  across both strategy-tagged and untagged closes (`IBS` 45 + untagged 28
  = 73) is reasonably close to backtest (62-71% live vs 66.1% backtest),
  because US100's edge happens to be large enough on a daily basis that
  even a truncated intraday slice is often still a small win — but the
  average edge per trade (1.6bp tagged, 25.8bp untagged — two different
  measurement windows, pre- and post- a mid-stream metric change) is far
  below the backtest's expected ~31.6bp/trade (0.661×107.87 −
  0.339×117.23), because each "trade" is really a fragment of one real
  signal cut short by the bug, not the full ~10-day hold the backtest
  measured.

None of this is a backtest-vs-reality divergence in the sense the task
was looking for (a real edge failing to show up live). **It is a known,
already-fixed execution-layer bug that inflated trade count roughly
5-20x and shrank average trade size roughly 10-20x for every daily-bar
strategy's live sample to date.** No current action is needed on the fix
itself — it is already on `main` and already running. The action needed
is waiting for a clean post-fix sample (see Recommendation below).

## Per strategy/symbol breakdown (pre-fix sample, for the record)

| Strategy | Symbol | n | Win% | Avg bp/trade (live) | Backtest Win% | Backtest avg bp (net, from WinRate/AvgWin/AvgLoss) | Note |
|---|---|---|---|---|---|---|---|
| IBS | KO | 28 | 3.6% | -32.12 | 64.1% | +19.7 | same-day re-entry bug (shares incident) |
| IBS | NATGAS | 23 | 4.3% | -17.88 | 55.1% | +18.5 | same-day re-entry bug |
| IBS | AMZN | 15 | 13.3% | -24.16 | 62.5% | +20.0 | same bug, n<20 |
| IBS | META | 13 | 0.0% | -23.45 | 63.1% | +76.0 | same bug, n<20 |
| IBS | US100 | 45 | 62.2% | +1.62 | 66.1% | +31.6 | same bug; win% close, edge/trade far thin |
| IBS | PLATINUM | 9 | 44.4% | +2.53 | 63.3% | +42.6 | same bug, n<20 |
| RSI2 | AAPL/JNJ/MSFT/V | 7-8 each | 0.0% | -10 to -50 | 58-67% | +20 to +50 | same bug, all n<20 |
| RSI2 | EURUSD | 9 | 77.8% | +1.15 | 53.7% | 0 (see note) | n<20; EURUSD is the intraday-migrated entry, table context differs |
| STOCHASTIC (overnight) | EURCAD/GBPCAD/USDCHF | 5-8 each | 28-63% | -0.7 to -4.5 | 73-81% | +1 to +4 | n<20 in every cell; not the daily-bar bug (session/bar-count gated, not calendar-day gated) — too small to call either way |
| STOCHASTIC (overnight) | EURNZD | 9 | 77.8% | +8.23 | 78.2% | ~+4 to +6 | n<20, but win% and sign both line up with backtest |
| STOCHASTIC (overnight) | GBPAUD | 2 | 100% | +13.07 | 81.0% | ~+4 | n=2, directionally consistent, far too small to confirm |
| STOCHASTICNY | AUDNZD | 6 | 33.3% | +0.62 | 64.8% | ~+2 | n<20, win% looks low but sample is tiny |
| STOCHASTICNY | CADJPY | 0 | — | — | 63.8% | ~+2 | zero live trades in ~3 weeks; see note below — not flagged as a bug |

No strategy/symbol combination has **n >= 20 post-fix** trades, so per the
task's own statistical bar, nothing here can be honestly flagged as a
live-vs-backtest divergence yet — the two n>=20 pre-fix cells (KO,
NATGAS) are fully explained by the known bug above, and US100 (n=45-73)
is the same explanation with less extreme symptoms because its daily edge
is unusually large relative to intraday noise.

### CADJPY: zero trades, but not a silent gating bug

`grep CADJPY data/demo_executions.jsonl` returns nothing at all — no
entries, no `entry_blocked`, no `entry_failed`. Checked
`data/execute_examples_watch_forward_intraday_stochastic_ny_v1.log`
directly: every restart's startup banner confirms `instruments [CADJPY
AUDNZD] @ 15m` and `tradeable [CADJPY AUDNZD]` — the symbol is correctly
loaded and in scope every cycle. `tradeableSymbols()` in `execute.go`
includes it via `MeasuredStochasticNYStats["CADJPY"]`. The entry condition
(`%K<=10`, same threshold as AUDNZD, which HAS fired 6 times) is simply
rare enough that zero fires in ~3 weeks of live running is plausible,
not evidence of a bug — AUDNZD firing while CADJPY doesn't is consistent
with two independently-rare signals, not proof of a difference in
treatment. Not filing a backlog item for this; flagging it here so a
future scorecard pass checks whether it stays at zero for much longer.

### Operational note: a ~90-minute Capital.com API DNS outage, 2026-12-19

Nearly every process log shows `dial tcp: lookup
demo-api-capital.backend-capital.com: Temporary failure in name
resolution` repeating between roughly 2026-12-19T20:21Z and 21:47Z,
across all 13 processes simultaneously — a host/network-level DNS
resolution failure, not per-strategy. Every process correctly failed
closed (`new_entries_blocked_safety` / `broker_positions_check_failed` /
`hard_cap_check_skipped`, no trades placed on bad data) and recovered on
its own once DNS resolution came back; all 13 processes are confirmed
healthy and running now. This is a different outage from the earlier,
already-closed Telegram DNS issue (ClickUp 1an339rkzd7) — same symptom
class (DNS resolution), different hostname/service. Not actionable as a
code fix (nothing to fix in `tradex` for a transient host-DNS blip that
already fails closed correctly), so not filed as its own backlog item;
noted here for the record in case it recurs and becomes a pattern worth
investigating at the host/network level.

## Recommendation

**Re-run this scorecard once a genuine post-fix sample exists.** A
new ClickUp backlog item is filed for this (see below) rather than
re-measuring now, because measuring now would just reproduce this same
"everything is pre-fix" finding. Daily-bar strategies (IBS/RSI2/
Confluence) need their process to run for roughly 2+ weeks post-fix
before the first full ~10-day hold even completes once per symbol, let
alone enough for n>=20 per symbol; the 15m intraday strategies
(Stochastic overnight/NY) will accumulate a usable sample faster since
they trade more often, but are not implicated in the same-day bug anyway
(they are session/bar-count gated, not calendar-day gated) and their
current pre-fix sample is small enough that it doesn't need rejecting —
just growing.
