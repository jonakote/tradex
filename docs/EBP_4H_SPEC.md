# EBP 4h Trade Adaptation Specification

**Version:** `ebp-4h-research-adaptation-0.1.0`  
**Status:** Research-only, unvalidated; not enabled in live configuration.

## Source fidelity and novelty

The public clip illustrates a candle that sweeps the prior candle's high/low and closes through the prior candle's open. It does not establish a complete, reproducible trade method: the clip's chart timeframe/timezone, entry, stop, target, order expiry, time exit, costs, and trade ledger are not disclosed. The 4h setup and every execution rule below are therefore an explicit adaptation, not an exact replication or validation of the creator's claim.

This is a separately testable trigger from `amn-0.2.0`: one-candle sweep plus close through the previous open, no trend filter, midpoint retracement entry, stop outside the signal wick, and the signal candle's own opposite extreme as target. AMN instead uses a structural sweep/reclaim, trend filter, reclaimed-level entry, and prior-liquidity target. The concepts share the broad sweep/reclaim family, so positive results still require stability and fresh validation; this test must not be presented as evidence for liquidity-sweep strategies generally.

## Frozen baseline rules

- **Instrument/timeframe:** XAUUSD, EURUSD, GBPUSD, AUDUSD, BTCUSDT, ETHUSDT; complete UTC-aligned 4h bars constructed from four consecutive H1 bars.
- **Bull signal:** latest closed 4h low is below the previous 4h low and latest close is above the previous open.
- **Bear signal:** latest high is above the previous high and latest close is below the previous open. No setup if neither condition holds.
- **Entry:** limit at 50% retracement of the signal candle from its directional extreme; order valid for the next one 4h bar only.
- **Stop:** beyond the swept wick by 0.25 × ATR(14), with the buffer rounded upward to a tick.
- **Target:** the signal candle's opposite traded extreme (high for a bull; low for a bear). Reward/risk is an observed output, not imposed as a stop multiple.
- **Execution ambiguity:** do not adjudicate exits on the same 4h bar that fills the limit. OHLC cannot prove the target occurred after the entry within that bar. The common backtest resolves later stop/target conflicts to the stop.
- **Time exit:** at most 12 subsequent 4h bars after fill. One position at a time per instrument, as enforced by `scan.Backtest`.
- **Cost floor:** skip setups whose stop risk is below 3× the assumed fixed spread when a spread-tick assumption is supplied. This is an assumed-spread filter, not a historical spread measurement.
- **Sizing:** results are in R with fixed per-trade risk; lot size is not optimized.

## Predeclared sensitivity grid

Test 25%, 50%, and 75% entry retracements; 0.10, 0.25, and 0.50 ATR stop buffers; and instrument-specific execution-cost sensitivity. Keep the 50% / 0.25 ATR model as the baseline. Do not select or promote the best same-sample grid cell; any candidate needs an untouched validation period/universe.

## Cost assumptions

- Gold: project baseline model of 500 spread ticks plus 100 slippage ticks per side; double both for stress.
- Forex: project baseline model of 7 spread ticks plus 2 slippage ticks per side; double both for stress.
- Because `cmd/stratlab` passes `-spread-ticks` both to the cost model and the 3× stop-risk floor, the doubled Gold/FX spread run is a combined cost/filter sensitivity, not a pure spread-cost change.
- Crypto spot: 10, 15, and 20 basis points per side charged against entry and exit notional. 10 bps is a baseline fee assumption; the extra 5/10 bps are execution-cost stress. These are not historical fee records or observed order-book spreads.
- Local Gold/FX OHLC files contain no historical bid/ask. The H1 headers do not record a provider identifier or whether OHLC is bid, ask, or mid; provenance and quote-side remain unverified. Crypto H1 data are Binance kline-style BTCUSDT/ETHUSDT spot series; no historical order book is present.

## Data processing and periods

Aggregate only exact four-hour UTC groups containing H1 bars at 00, 01, 02, and 03; 04–07; etc. Discard partial groups; do not synthesize missing candles or use volume as a strategy input. Detection time is the 4h candle close. Evaluate signals by detected-at time in 2022–2024 and 2025–latest available 2026 separately. Include trailing bars only to resolve trades already entered before the signal-window end; no new setups are admitted in the tail. In the 2025–2026 run, exclude signals from the final 13 complete 4h bars so a 1-bar entry expiry and 12-bar maximum hold can resolve before the data end.

The H1 input audit found strictly increasing timestamps and valid OHLC for all six files. It did find 20 missing-hour intervals shared by BTCUSDT and ETHUSDT (one to ten hours, 2019–2021 plus one one-hour gap in March 2023); their cause is not established. Partial UTC-aligned H4 bins were discarded (XAUUSD 2,596; EURUSD 895; GBPUSD 895; AUDUSD 902; BTCUSDT/ETHUSDT 26 each). Gold/FX gap schedules have not been fully reconciled against each venue's trading calendar. The local files have not been cross-checked candle-by-candle against an independent source. Gold/FX source and quote side remain unknown; Binance crypto inputs end 2026-11-06 11:00 UTC at H1, while Gold/FX end 2026-10-30 20:00 UTC. Thus the later period is not full 2026 and all results remain provisional.

## Results

The completed-trade test uses the canonical Go `cmd/stratlab` → `scan.BacktestFiltered` path, not the exploratory event script. It was run with `-expiry-bars 1`, `-max-hold-bars 12`, and signal windows applied to the signal candle's close time. Every entry/stop variant was tested on both chronological periods; the 2025+ results are not blind because the event study had already exposed those dates. Baseline costs are the assumptions above; FX/Gold carry, financing, variable spread, market impact, and account-specific crypto fees are not modelled.

| Instrument | 2022–2024: trades / net win% / expectancy / PF | 2025–latest: trades / net win% / expectancy / PF | 9-cell expectancy range (2022–2024; 2025–latest) |
|---|---:|---:|---:|
| XAUUSD | 356 / 51.7% / −0.228R / 0.57 | 224 / 47.8% / −0.233R / 0.57 | −0.332…−0.164R; −0.345…−0.107R |
| EURUSD | 477 / 47.2% / −0.274R / 0.51 | 281 / 50.2% / −0.232R / 0.56 | −0.368…−0.156R; −0.345…−0.090R |
| GBPUSD | 470 / 47.9% / −0.253R / 0.53 | 285 / 52.6% / −0.173R / 0.65 | −0.333…−0.141R; −0.300…−0.126R |
| AUDUSD | 439 / 48.7% / −0.244R / 0.55 | 295 / 53.6% / −0.177R / 0.64 | −0.293…−0.067R; −0.313…−0.177R |
| BTCUSDT | 651 / 50.2% / −0.356R / 0.39 | 360 / 44.7% / −0.448R / 0.30 | −0.436…−0.224R; −0.630…−0.346R |
| ETHUSDT | 618 / 55.2% / −0.249R / 0.51 | 368 / 51.4% / −0.294R / 0.47 | −0.389…−0.173R; −0.480…−0.259R |

### Separate event-touch result (not trade performance)

One-next-H4-bar touch rate for the signal candle's opposite extreme versus 5,000 matched-control resamples (matched by direction, UTC time-of-day and signal-range quartile; no costs):

| Instrument | 2022–2024 signal / control (delta) | 2025–Oct signal / control (delta) |
|---|---:|---:|
| XAUUSD | 63.2% / 43.5% (+19.7 pp) | 58.2% / 44.4% (+13.8 pp) |
| EURUSD | 68.3% / 49.7% (+18.5 pp) | 68.0% / 48.4% (+19.6 pp) |
| GBPUSD | 68.0% / 50.1% (+18.0 pp) | 70.4% / 49.4% (+21.0 pp) |
| AUDUSD | 66.5% / 45.6% (+21.0 pp) | 67.4% / 46.4% (+21.0 pp) |
| BTCUSDT | 60.7% / 44.6% (+16.1 pp) | 65.4% / 44.2% (+21.2 pp) |
| ETHUSDT | 60.5% / 45.0% (+15.5 pp) | 59.3% / 44.5% (+14.8 pp) |

These are exploratory event-level touches, not significance tests, fills, win rates, or P&L. The touch can happen before an entry, after a stop, or without the limit ever filling.

The sensitivity grid was 25/50/75% retracement × 0.10/0.25/0.50 ATR stop buffer. For every instrument in both periods, all nine grid cells had negative expectancy (0/9 positive). Doubling Gold/FX spread and slippage, or raising crypto fees to 15/20 bps per side, made the 50% / 0.25 ATR baseline more negative in all cases. No setting is promoted; stop parameter tuning of this adaptation should stop here.

The later signal-window cutoff (UTC, exclusive) is XAUUSD 2026-10-28 12:00; EURUSD/GBPUSD/AUDUSD 2026-10-28 20:00; BTCUSDT/ETHUSDT 2026-11-04 12:00. The last 13 complete H4 bars were withheld from new signals to allow order expiry and the 12-bar time stop to resolve.

The prior event-touch screen showed one-next-H4-bar target touches above matched-control means on all six instruments. That is not a trade win rate: an opposite-extreme touch does not establish that the retracement order filled first, that the target preceded a stop, or that net R was positive. The trade test confirms the distinction—this event pattern did not survive the specified fills, exits, and costs.

## Implementation and guardrails

- Pure feature: `internal/features/ebp.go`.
- Shared detector: `internal/strategy/scan/ebp.go`.
- Measurement: `cmd/stratlab -strategy ebp -tf 4h`, using `scan.Backtest`/`scan.BacktestFiltered`.
- Machine-readable results and reproducibility scripts: `/home/jonakote/.hermes/profiles/cybertrades/cache/scratch/ebp_data/trade_test_results.json`, `prepare_ebp_h4_inputs.py`, and `run_ebp_trade_grid.py`.
- The updated CLI signal-window filters have UTC date/RFC3339 parsing tests; focused feature/backtest/CLI/MCP tests pass.
- Specification is registered read-only through the Tradex MCP resource list.
- `Validated()` remains false. Do not enable live signals, deploy, or change running configuration based on this research test.
