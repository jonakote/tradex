# Friday 30-min Opening-Range Breakout (ORB) on US100 — spec & result (ClickUp 1an339rm3mw)

## Source

- SSRN 7589980: QQQ 2018-2026, +0.199R/trade net, t=3.05, survives White's
  Reality Check and a deflated Sharpe check. On NQ futures the effect holds
  only after 2018 and not on S&P futures.
- Counter-evidence cited in the ClickUp task: a pre-registered NQ ORB test
  (SSRN 7785739) found "consistent with an edge, not confirmed"; FX ORB is
  decisively negative (SSRN 7435081). Included in the suite mainly because
  it has the strongest snooping controls of anything found so far.

## Published rule (as stated in the ClickUp task; no access to the full PDF
beyond the task's summary and the publicly available abstract/writeups was
needed because the rule is fully specified there)

1. Fridays only.
2. Opening range = the high/low of the first 30 minutes of the NY cash
   session: 09:30-10:00 America/New_York.
3. Two OCO stop orders at the range edges: buy-stop at the range high,
   sell-stop at the range low.
4. Stop-loss is placed one range width away from entry (risk = exactly one
   range width by construction, so every trade's R unit is that day's
   range).
5. No published profit target — exit at the close.

## tradex adaptation (explicit deviations)

- **No resting orders.** tradex's execution model only fires on a closed
  bar, so the breakout entry is approximated with a market order at the
  close of the first bar (after the opening range) whose close breaks a
  range edge. The task asked this approximation's cost to be measured: see
  "confirmation timeframe" below.
- **Intrabar stop.** The entry trigger needs the close-based approximation,
  but once a position is open the stop-loss is checked against every
  subsequent 1-minute bar's low/high (long) or high/low (short) — this
  mirrors a real resting stop order triggering intrabar, which the "no
  resting orders" limitation does not apply to (we are not placing the
  stop as our own resting order against the venue; we are simulating where
  a real stop would have filled).
- **"Exit at the close"** is read as the NY cash-session close (16:00
  America/New_York), matching the flat-by-session-close convention used in
  this repo's other NY-session research (`docs/NOISE_BAND_SPEC.md`).
- **Range measured conservatively across the spread**: range high = max of
  *bid* highs over 09:30-10:00; range low = min of *ask* lows over the same
  window. This widens the opening range slightly versus a mid-price range,
  making the breakout trigger modestly harder to clear — a deliberate bias
  against manufacturing false breakouts out of spread noise, disclosed here
  because it is a choice, not a mechanical consequence of the published
  rule.
- Fills use the correct book side: ask for a long entry/short exit, bid for
  a short entry/long exit — the same convention as every other spread-aware
  ad hoc backtest in this repo.
- **No parameter tuning.** The only "parameter" exposed by a strict
  replication is the stop multiple (fixed at 1.0x range width by the
  published rule); ±1-step sensitivity (0.8x, 1.2x) is reported for
  robustness only, never selected on.

## Data

Capital.com US100 CFD, 1-minute bid and ask candles, fetched per-Friday
(`scripts/research_orb_fetch.go`, standalone/`go:build ignore`, not built
by default) for the 09:00-16:10 America/New_York window of every Friday
from 2024-01-01 through 2026-12-19 (155 Fridays). Capital.com's intraday
history for US100 only starts in 2024 (confirmed by the prior noise-band
task, ClickUp 1an339rm3mu), so there is no 2022-23 data to extend this
with; a slow Dukascopy M1 fetch for the same window was **not** attempted
in this session because the related follow-up task (ClickUp 1an339rm3uc)
already found that fetch needs a multi-hour background job and is
separately tracked. Fetch completed cleanly: 65,182 bid bars + 65,182 ask
bars, zero HTTP errors across 155×2 requests (this Friday-window approach
avoids the day-range/503-rate-limit problem the noise-band and Dukascopy
tasks hit with continuous multi-year fetches).

2024 = in-sample, 2025-2026(Dec) = forward, reported separately per
project convention.

## Result

`data/orb/backtest.py` (ad hoc, research-only, not merged into the Go
codebase — same convention as `data/noiseband/backtest.py`).

| Period | Confirm TF | Trades | Win% | Net R | Gross R | 2x-cost R | Random-side control (same N) |
|---|---|---:|---:|---:|---:|---:|---:|
| 2024 (in-sample) | 1-min | 51 | 43.1% | **+1.73R** | +2.37R | +1.08R | **−3.42R** |
| 2024 (in-sample) | 5-min | 51 | 41.2% | −1.95R | — | — | — |
| 2025-26 (forward) | 1-min | 100 | 45.0% | **+9.10R** | +9.91R | +8.29R | **−22.25R** |
| 2025-26 (forward) | 5-min | 100 | 44.0% | −1.04R | — | — | — |

Stop-multiple sensitivity (1-min confirm, not selected on):

| Period | stop=0.8x | stop=1.0x (published) | stop=1.2x |
|---|---:|---:|---:|
| 2024 | +2.54R | +1.73R | +7.18R |
| 2025-26 | +13.51R | +9.10R | +15.83R |

## Observations and verdict

**Both halves are net positive and both clearly beat their same-N
random-side control** (2024: +1.73R vs −3.42R; 2025-26: +9.10R vs
−22.25R) — this is a real directional signal, not a reward:risk-geometry
artifact (unlike the noise-band result on this same instrument, which
failed exactly that check in-sample). Both halves clear ≥30 trades (51 and
100) and the 2x-cost stress stays positive in both halves.

Two things stop this from being a clean promotion call, both left for
Joshua:

1. **This strategy has no fixed profit target** — it exits on a
   time-stop (session close) or the stop-loss, never a target. The
   project's Promotion bar v2 (`docs/TRADING_BOT_PLAN.md` §7.4) requires
   "reward:risk structurally ≥ 1:2 (target distance ≥ 2x stop distance)".
   That check, as literally written, assumes a fixed-target strategy and
   does not apply cleanly to a time-exit strategy — the realized R here is
   whatever the market did by 16:00, not a designed ratio. Positive net R
   plus beating a random-side control is a legitimate alternative evidence
   standard, but it is not the one the bar's text specifies, so this is a
   decision point rather than something to default through.
2. **Confirmation timeframe matters a lot**: the 1-minute approximation of
   the paper's resting-order entry is net positive in both halves; the
   5-minute approximation is net *negative* in both halves. The published
   rule uses real resting stop orders that fill exactly at the breakout
   price, not a delayed bar-close confirmation — tradex's "no resting
   orders" approximation is necessarily a deviation from the paper, and
   this result shows the deviation's size/direction depends heavily on
   which confirmation granularity is chosen. This is the "report how much
   the approximation costs" the task asked for: on this data, it is the
   difference between a positive and a negative result, i.e. large.

**Recommendation (not a promotion decision — Joshua's call per project
convention):** the 1-minute-confirm result is promising enough to be worth
a Paper-gate run per §7.4 rather than shelving outright, but given (1) and
(2) above it should not be promoted straight to live. No `scan.Detector`,
config, or watchdog change made — pure ad hoc Python research, consistent
with this project's convention for a result that is not yet a clean
positive-both-halves-plus-structural-RR pass.

## Robustness check: 2/3/4-minute confirmation (ClickUp 1an339rm7ec)

Follow-up to resolve observation (2) above. Reran `data/orb/backtest.py`
with 2-, 3- and 4-minute confirmation (1-minute bars resampled; same data,
same cost-stress and random-side-control protocol as the 1m/5m runs).

| Period | Confirm TF | Trades | Win% | Net R | 2x-cost R | Random-side control |
|---|---|---:|---:|---:|---:|---:|
| 2024 (in-sample) | 1-min | 51 | 43.1% | +1.73R | +1.08R | −3.42R |
| 2024 (in-sample) | 2-min | 51 | 41.2% | **−0.05R** | −0.68R | −1.29R |
| 2024 (in-sample) | 3-min | 51 | 43.1% | +6.15R | +5.47R | −0.71R |
| 2024 (in-sample) | 4-min | 51 | 41.2% | **−0.39R** | −1.01R | −4.23R |
| 2024 (in-sample) | 5-min | 51 | 41.2% | −1.95R | — | — |
| 2025-26 (forward) | 1-min | 100 | 45.0% | +9.10R | +8.29R | −22.25R |
| 2025-26 (forward) | 2-min | 100 | 49.0% | +14.84R | +14.00R | −23.50R |
| 2025-26 (forward) | 3-min | 100 | 45.0% | +8.69R | +7.87R | −18.29R |
| 2025-26 (forward) | 4-min | 99 | 47.5% | +4.64R | +3.79R | −22.10R |
| 2025-26 (forward) | 5-min | 100 | 44.0% | −1.04R | — | — |

**Verdict: REJECT as setting-dependent**, per the task's pre-registered
rule ("if 2/3/4-minute confirmation are all positive in both halves, it's
robust … if it flips anywhere between 1 and 5 minutes, reject it"). The
2024 half flips sign twice inside that range: 2-minute confirm is net
negative (−0.05R) and 4-minute confirm is net negative (−0.39R), with only
1-minute and 3-minute confirm positive. The forward half alone (1/2/3/4m
all positive, only 5m negative) would have looked robust, but the
pre-registered rule requires both halves to hold, and 2024 does not. This
confirms observation (2): the result is highly sensitive to the "no
resting order" entry-confirmation approximation, which is tradex plumbing,
not the published rule — exactly the overfitting-to-an-implementation-detail
pattern the robustness check was designed to catch. **Final call: do not
promote; do not run a Paper-gate on this strategy.** No code/config change
required — Go backtest.py is ad hoc research, not wired into any
`scan.Detector`.
