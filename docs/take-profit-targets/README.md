# Take-profit target research — incoming documents

This folder collects the source files and notes for strategy-specific take-profit research. Add each file sent by the user here as a separate file; preserve the original and record its source/name. Do not merge or alter source files without an explicit reason.

## Research objective

Test fixed broker-side profit targets against each active strategy's existing exits, protective stops, and execution costs. Only implement targets that survive chronological validation. Do not change live targets or execution settings based on an untested default.

## Required market data

For the active intraday RSI2 variant, the necessary candles are 15-minute OHLC for EURUSD (and USDJPY if evaluating that variant), from the earliest available date through the latest complete bar. Bid and ask sides should be captured/aligned where possible so entries, stops, targets, and spread are modeled realistically. Audit timestamp ordering, duplicates, gaps, OHLC validity, session coverage, and first/last bars.

The project already has a read-only Capital.com history adapter in `internal/feed/capital.go`: `feed.Capital.History()` maps `15m` to `MINUTE_15` and pages requests within the venue's bar/date-range limits. The prior study's available Capital.com 15-minute history began in 2024, so a 2022–2024 holdout may not exist for this intraday strategy. Report actual coverage rather than implying full 2022–2026 validation.

## Access note

Capital.com history credentials were already configured in the repository's ignored `.env` (mode 0600). The initial research command only read inherited process environment and did not source `.env`; that was an agent oversight, not missing user configuration. Later commands sourced it locally without printing secrets. Never put credentials in this folder or in chat.

## Superseded preliminary finding

The prior 15m stats shown in `internal/execution/sizing.go` (EURUSD 65.3% win / 5.05bp average win / 7.16bp average loss; USDJPY 67.5% / 6.99bp / 11.24bp) came from an exploratory RSI implementation using EMA-style smoothing with alpha=1/2. That is **not** the production `features.RSI2Bps`, which uses only the last two close-to-close moves. Do not use those stats as validation evidence for the current intraday live detector; the execution table remains unchanged pending a canonical remeasurement.

The average-win-derived target calculation in that preliminary screen is therefore also superseded. It was not a target backtest.

## Reconciliation — 2026-12-04

**Root cause of the trade-count mismatch:** two different RSI(2) equations were compared as if equivalent. Replaying the old study's exact equation and legacy lifecycle on the same bid bars, cut at the old study's final bar (2026-11-27), reproduces its stored counts and chronological-half means. Replacing only the equation with the production rolling two-move `features.RSI2Bps` changes the counts and results sharply:

- EURUSD: EMA version n=236, 65.3% wins, +0.807bp/trade, halves +1.250/+0.363bp; production equation n=1,745, 57.7% wins, -0.321bp/trade, halves -0.397/-0.245bp.
- USDJPY: EMA version n=200, 67.5% wins, +1.066bp/trade, halves +1.569/+0.564bp; production equation n=1,715, 58.8% wins, -0.267bp/trade, halves -0.368/-0.167bp.

That isolating replay used the old same-close entry/exit mechanics and static 0.64bp EURUSD / 0.75bp USDJPY costs. It is a diagnostic comparison, not deployable P&L. The prior EMA strategy and current Tradex RSI2 strategy are different signals; the old positive results do not validate the current one.

A separate research-only fixed-target overlay used the production rolling RSI2 equation, the active 16:00-21:00 UTC / 250-bps entry / 7,500-bps strength exit / 32-bar hold settings, next-bar ask entries, bid-side exits, the existing 4x-average-loss protective stop, a 2bp spread gate, stop-first intrabar adjudication, and one-position-per-symbol sequencing. It covered 2024-01-01 22:00 through the last available bar at 2026-12-04 00:00 UTC; 2022-2023 is absent. The run is exploratory: it is not yet ported to the canonical Tradex backtest path and does not include rollover financing or extra slippage.

Net mean bps/trade by period (2024; 2025-2026 through the latest bar):

- EURUSD: existing exit -0.359 / -0.295; fixed targets 0.25R -0.436 / -0.384, 0.50R -0.409 / -0.348, 0.75R -0.365 / -0.298, 1.00R -0.349 / -0.256, 1.50R -0.359 / -0.285, 2.00R -0.359 / -0.295.
- USDJPY: existing exit -0.596 / +0.096; fixed targets 0.25R -0.603 / -0.125, 0.50R -0.626 / -0.061, 0.75R -0.579 / -0.008, 1.00R -0.596 / +0.036, 1.50R -0.596 / +0.056, 2.00R -0.596 / +0.076. The slight positive later-period target results include only 4, 1, and 1 target exits respectively; 2024 remains negative.

**Decision:** no fixed target is supported for deployment. The underlying production-equation replay is negative under the matched legacy assumptions; the more realistic overlay is negative for EURUSD in both available periods, and USDJPY's small later-period positives are not robust. No live target or execution setting was changed. These windows do not satisfy the requested 2022-2024 split, and 2025-2026 is not a blind holdout because those data informed previous research.

## Canonical remeasurement — 2026-12-04

A second, independent script (`canonical_rsi2_remeasure.py`) remeasured the live config directly rather than reusing the target-overlay harness, with a concrete non-circular fixed protective stop (30bp EURUSD / 40bp USDJPY) instead of deriving the stop from the very average-loss figure being remeasured:

- EURUSD: n=1,743 (2024-01-01 to 2026-12-04), win 57.3%, avg_win 3.65bp, avg_loss 5.82bp, mean -0.318bp/trade, PF 0.868, both chronological halves negative (-0.385/-0.250bp). 2024 alone: n=584, mean -0.371bp. 2025-latest: n=1,159, mean -0.291bp.
- USDJPY: n=1,684, win 60.5%, avg_win 4.17bp, avg_loss 6.69bp, mean -0.071bp/trade, PF 0.972. 2024: n=586, mean -0.462bp (strongly negative). 2025-latest: n=1,098, mean +0.137bp, but that period's own second half is negative (-0.173bp) -- not a stable edge.

Neither symbol clears this project's half-Kelly sizing formula (`p - (1-p)/b > 0`) on these real numbers. Both `EURUSD` and `USDJPY` were **removed** from `internal/execution/sizing.go`'s `MeasuredRSI2Stats` (not merely flagged unrobust), so `RSI2RiskPct` and `IsValidated("RSI2", ...)` now correctly return false/unvalidated for both. `internal/execution/validated_test.go` was updated to match. `pause_new_entries` in `docs/examples_watch_forward_intraday_rsi2_v1.json` remains set as a second, independent safeguard. The running executor was rebuilt and restarted on the corrected binary.

**Status: the intraday RSI2 EURUSD/USDJPY strategy is rejected, not just paused.** Re-enabling it would require a new signal or parameter set that is remeasured and found positive on the production equation across both chronological halves, not a reversion to the old EMA-based numbers.

## Process for incoming files

1. Preserve each source file unchanged and record its source/date range/side/timeframe.
2. Inspect format and metadata; verify coverage, candle integrity, timestamp alignment, and gaps.
3. Use closed-bar/no-lookahead execution and stop-first resolution when stop and target both touch within one bar.
4. Compare target overlays with the strategy's existing exits after realistic spread/costs, in chronological windows; report win-rate denominators and expectancy separately.
5. Do not promote or deploy until a target is supported by reproducible results.
