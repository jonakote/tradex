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
# Retired at the user's direction after the forward review: no closed
# trade was recorded for MONDAYGAP, so do not restart its process.
# The config remains in docs for audit/history.
# Added 2026-11-28: the first intraday (15m) strategy this project has
# deployed -- RSI2, late-session (16-21 UTC), EURUSD/USDJPY.
check_and_restart "docs/examples_watch_forward_intraday_rsi2_v1.json" "data/execute_examples_watch_forward_intraday_rsi2_v1.log"
# Retired at the user's direction after the forward review: RSI2OVERNIGHT
# had one closed loss and no wins; do not restart its process. The config
# remains in docs for audit/history.
# Added 2026-11-28: third intraday mechanism, Stochastic %K, same
# overnight session (21-01 UTC), CHFJPY/EURCAD/GBPAUD/EURNZD/USDCHF/GBPCAD.
check_and_restart "docs/examples_watch_forward_intraday_stochastic_overnight_v1.json" "data/execute_examples_watch_forward_intraday_stochastic_overnight_v1.log"
# Added 2026-11-29: fourth intraday variant, Stochastic %K, NY/London
# overlap session (12-16 UTC), CADJPY/AUDNZD.
check_and_restart "docs/examples_watch_forward_intraday_stochastic_ny_v1.json" "data/execute_examples_watch_forward_intraday_stochastic_ny_v1.log"
