#!/usr/bin/env bash
# Watchdog for the live `tradex execute` demo-trading processes.
# Run periodically (via cron, see docs/MEANREVERSION_SPEC.md) — checks
# each one is actually running, restarts it if not, and logs every
# check/restart so a silent stop (the thing this script exists to catch)
# leaves a record instead of being invisible.
set -euo pipefail
cd "$(dirname "$0")/.."

LOG="data/watchdog.log"
mkdir -p data

check_and_restart() {
    local config="$1"
    local logfile="$2"
    if pgrep -f "bin/tradex execute $config" > /dev/null 2>&1; then
        echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) OK: $config is running" >> "$LOG"
    else
        echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) DOWN: $config is NOT running — restarting" >> "$LOG"
        nohup ./bin/tradex execute "$config" >> "$logfile" 2>&1 &
        disown
        sleep 2
        if pgrep -f "bin/tradex execute $config" > /dev/null 2>&1; then
            echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) RESTARTED: $config is back up" >> "$LOG"
        else
            echo "$(date -u +%Y-%m-%dT%H:%M:%SZ) FAILED TO RESTART: $config — manual attention needed" >> "$LOG"
        fi
    fi
}

check_and_restart "docs/examples_watch_forward_daily_ibs_longonly_v2.json" "data/execute_longonly_v2.log"
# Daily RSI2 has zero wins in its 28 closed 1d trades (0W/28L); retire
# the daily RSI2-only processes and remove RSI2 from mixed daily configs.
check_and_restart "docs/examples_watch_forward_daily_confluence_both_v2.json" "data/execute_confluence_both_v2.log"
check_and_restart "docs/examples_watch_forward_daily_confluence_longonly_v2.json" "data/execute_confluence_longonly_v2.log"
check_and_restart "docs/examples_watch_forward_daily_standalone_v2.json" "data/execute_standalone_v2.log"
# Breakout was removed from the BTC config; the daily RSI2-only process
# is retired because that 1d ruleset recorded 0W/28L.
# Shares execution remains supervised only to manage/reconcile open positions.
# pause_new_entries in its config blocks all new stock orders until resumed.
check_and_restart "docs/examples_watch_forward_daily_shares_v2.json" "data/execute_shares_v2.log"
# Originally added for crypto breadth round 8; keep the IBS-only process.
check_and_restart "docs/examples_watch_forward_daily_crypto_v2.json" "data/execute_crypto_v2.log"
# XRPUSD daily RSI2 was retired under the zero-win screen; do not restart.
# MONDAYGAP re-measured 2026-12-08 on fresh data with the project's
# standard split (2023-11-10): EURUSD and AUDUSD still both-halves-robust,
# but GBPUSD and USDJPY now sign-flip across the split and BTCUSD is a
# clean loser on both halves -- those 3 stay retired. Redeployed narrowed
# to [EURUSD, AUDUSD] only; see docs/STRATEGY_SUITE.md for the full
# writeup. Their MeasuredMondayGapStats entries are untouched (historical
# record); GBPUSD/USDJPY/BTCUSD just aren't run live.
check_and_restart "docs/examples_watch_forward_mondaygap_v1.json" "data/execute_mondaygap_v1.log"
# Added 2026-11-28: the first intraday (15m) strategy this project has
# deployed -- RSI2, late-session (16-21 UTC), EURUSD/USDJPY.
check_and_restart "docs/examples_watch_forward_intraday_rsi2_v1.json" "data/execute_examples_watch_forward_intraday_rsi2_v1.log"
# RSI2OVERNIGHT re-measured 2026-12-08 with cmd/rsi2overnightv2 (production
# features.RSI2Bps, real bid/ask spread, once-per-rollover swap, strict
# sequential trades) on all 4 original symbols: ALL FOUR now show a
# negative drift-adjusted edge (EURJPY -1.36bp, EURGBP -2.24bp, USDCAD
# -1.54bp, GBPJPY -1.22bp). Root cause: the 2026-11-28 "robust" numbers (66-81% win
# rate, 6-16bp avg win/loss) match the EXACT bug class this project's own
# Dec 4 commit (d5ceb01) found and fixed for the sibling late-session RSI2
# strategy -- an EMA-smoothed RSI2 research script, not this project's
# real features.RSI2Bps. That fix was applied to EURUSD/USDJPY only; this
# overnight sibling was never re-checked. On the real raw-2-bar RSI2, the
# signal reverses in 2-6 bars (30-90min) capturing sub-1bp gross moves
# that the real 2-3bp round-trip spread swamps completely. Stays retired
# -- do not restart. See docs/STRATEGY_SUITE.md for the full writeup.
# Added 2026-11-28: third intraday mechanism, Stochastic %K, same
# overnight session (21-01 UTC), CHFJPY/EURCAD/GBPAUD/EURNZD/USDCHF/GBPCAD.
check_and_restart "docs/examples_watch_forward_intraday_stochastic_overnight_v1.json" "data/execute_examples_watch_forward_intraday_stochastic_overnight_v1.log"
# Added 2026-11-29: fourth intraday variant, Stochastic %K, NY/London
# overlap session (12-16 UTC), CADJPY/AUDNZD.
check_and_restart "docs/examples_watch_forward_intraday_stochastic_ny_v1.json" "data/execute_examples_watch_forward_intraday_stochastic_ny_v1.log"
# BREAKOUT (BTCUSD) re-measured 2026-12-08 on fresh 2020-11 to 2026-12-08
# Capital.com daily data, split 2023-11-10: still both-halves-robust
# (+76.73bp/+198.53bp, 30 trades/half, 30-43% win rate -- low-win-rate/
# big-winner trend profile, as expected). Originally retired 2026-12-04
# not for a bad edge but zero LIVE signals in the window it ran (a
# ~10-trades/year strategy by construction, so that's expected, not
# alarming). Redeployed as its own config (it had been removed from the
# shared BTC RSI2 config, which stays retired separately under the daily
# RSI2 zero-win screen). See docs/STRATEGY_SUITE.md.
check_and_restart "docs/examples_watch_forward_breakout_v2.json" "data/execute_breakout_v2.log"
