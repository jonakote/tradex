#!/usr/bin/env bash
# Commits and pushes the real-trade/signal journals -- the only durable
# record of what the live system actually did, not reproducible from the
# vendor. Run daily via cron; a no-op commit when nothing changed is fine
# (git exits cleanly either way, checked below).
#
# All other changes reach main through squash-merged PRs, so the local
# checkout is routinely behind origin/main at 02:00. Rebase onto it
# before pushing; a plain push is rejected as non-fast-forward and the
# archive commit is left stranded locally (this happened on 2026-12-22).
set -euo pipefail
cd "$(dirname "$0")/.."

LOG=data/journal_archive.log
ts() { date -u +%Y-%m-%dT%H:%M:%SZ; }

git add data/demo_executions.jsonl data/forward_signals_daily_*.jsonl 2>/dev/null || true

if git diff --cached --quiet; then
    echo "$(ts) no journal changes to archive" >> "$LOG"
    exit 0
fi

git commit -m "chore(journal): archive journals $(date -u +%Y-%m-%d)" >/dev/null

if ! git pull --rebase --autostash origin main >/dev/null 2>&1; then
    git rebase --abort >/dev/null 2>&1 || true
    echo "$(ts) FAILED: could not rebase onto origin/main; archive commit kept locally, needs manual attention" >> "$LOG"
    exit 1
fi

if ! git push origin main >/dev/null 2>&1; then
    echo "$(ts) FAILED: push to origin/main rejected; archive commit kept locally, needs manual attention" >> "$LOG"
    exit 1
fi
echo "$(ts) archived journal changes, pushed to main" >> "$LOG"
