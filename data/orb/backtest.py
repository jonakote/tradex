#!/usr/bin/env python3
"""Friday 30-min opening-range breakout (ORB) backtest (ClickUp 1an339rm3mw).

Ad hoc, research-only (not merged into the Go codebase), per project
convention for one-off strategy probes (see data/noiseband/backtest.py for
the prior example of this pattern).

Source: SSRN 7589980 (Zarattini/Barbon-style Friday ORB, QQQ 2018-2026,
+0.199R/trade net, t=3.05, survives White's Reality Check and a deflated
Sharpe check). Counter-evidence noted in the ClickUp task: a pre-registered
NQ ORB test (SSRN 7785739) found "consistent with an edge, not confirmed";
FX ORB is decisively negative (SSRN 7435081).

Rules implemented exactly as specified in ClickUp 1an339rm3mw:
  1. Fridays only.
  2. Opening range = high/low of the 09:30-10:00 America/New_York window
     (the 30 minutes starting at the 09:30 cash open).
  3. Two OCO stop orders at the range edges: buy-stop at the range high,
     sell-stop at the range low. tradex has no resting orders, so this is
     approximated with a market entry at the close of the first bar (after
     the opening range) whose close breaks the corresponding edge. Only
     one side can trigger (OCO); if price never breaks out by the session
     close, there is no trade that day.
  4. Stop-loss is ONE range width away from entry (risk = range width,
     i.e. R = 1 range width by construction). Evaluated intrabar (every
     subsequent 1-min/5-min bar's low/high against the stop price) -- more
     granular than the entry trigger because a resting stop order really
     does trigger intrabar, unlike the entry which needed the "no resting
     orders" approximation.
  5. No fixed profit target in the published rule -- exit at the close
     (last bar at/before 16:00 America/New_York) if the stop is not hit
     first.
  6. One trade per Friday, long or short, never both.

Fills use the correct side of the book: ask for a long entry/short exit,
bid for a short entry/long exit -- same convention as every other
spread-aware ad hoc backtest in this repo.

Confirmation timeframe: run both 1-min and 5-min breakout confirmation to
measure the cost of the "no resting order" approximation that the ClickUp
task asked for explicitly.
"""
import csv
import random
import statistics
import sys
from datetime import datetime, time as dtime, timezone
from zoneinfo import ZoneInfo

NY = ZoneInfo("America/New_York")
UTC = timezone.utc

RANGE_START = dtime(9, 30)
RANGE_END = dtime(10, 0)      # range covers [09:30, 10:00) NY
SESSION_CLOSE = dtime(16, 0)  # flat at NY cash close, same convention as
                               # the noise-band backtest's 16:00 flat rule.
STOP_MULT = 1.0                # one range width, per the published rule


def load_csv(path):
    rows = []
    with open(path) as f:
        for row in csv.DictReader(f):
            rows.append({
                "t": datetime.fromtimestamp(int(row["open_time_ms"]) / 1000, tz=UTC),
                "open": float(row["open"]), "high": float(row["high"]),
                "low": float(row["low"]), "close": float(row["close"]),
            })
    rows.sort(key=lambda x: x["t"])
    return rows


def merge_bid_ask(bid_rows, ask_rows):
    ask_by_t = {r["t"]: r for r in ask_rows}
    out = []
    for b in bid_rows:
        a = ask_by_t.get(b["t"])
        if a is None:
            continue
        out.append({
            "t": b["t"],
            "bid_o": b["open"], "bid_h": b["high"], "bid_l": b["low"], "bid_c": b["close"],
            "ask_o": a["open"], "ask_h": a["high"], "ask_l": a["low"], "ask_c": a["close"],
            "mid_c": (b["close"] + a["close"]) / 2,
        })
    return out


def resample(bars_1m, minutes):
    """Resample ascending 1-min merged bars into `minutes`-min OHLC bars."""
    if minutes == 1:
        return bars_1m
    out = []
    bucket = None
    bucket_key = None
    for b in bars_1m:
        local = b["t"].astimezone(NY)
        bucket_minute = (local.hour * 60 + local.minute) // minutes * minutes
        key = (local.date(), bucket_minute)
        if key != bucket_key:
            if bucket is not None:
                out.append(bucket)
            bucket_key = key
            bucket = dict(b)
            bucket["bid_h"], bucket["bid_l"] = b["bid_h"], b["bid_l"]
            bucket["ask_h"], bucket["ask_l"] = b["ask_h"], b["ask_l"]
        else:
            bucket["bid_h"] = max(bucket["bid_h"], b["bid_h"])
            bucket["bid_l"] = min(bucket["bid_l"], b["bid_l"])
            bucket["ask_h"] = max(bucket["ask_h"], b["ask_h"])
            bucket["ask_l"] = min(bucket["ask_l"], b["ask_l"])
            bucket["bid_c"] = b["bid_c"]
            bucket["ask_c"] = b["ask_c"]
            bucket["mid_c"] = b["mid_c"]
            bucket["t"] = bucket["t"]  # keep bucket start time
    if bucket is not None:
        out.append(bucket)
    return out


def group_by_day(bars):
    days = {}
    for b in bars:
        d = b["t"].astimezone(NY).date()
        days.setdefault(d, []).append(b)
    return days


def run_backtest(days_1m, confirm_minutes=1, stop_mult=STOP_MULT, cost_mult=1.0,
                  gross=False, randomize_side=False, seed=0, period_filter=None):
    rng = random.Random(seed)
    trades = []
    for d, bars1m in sorted(days_1m.items()):
        if d.weekday() != 4:  # Friday
            continue
        if period_filter is not None and not period_filter(d):
            continue
        bars = resample(bars1m, confirm_minutes) if confirm_minutes != 1 else bars1m
        # Opening range from 1-min data regardless of confirmation timeframe
        # (the range itself is a fixed published rule, not an approximation).
        range_bars = [b for b in bars1m
                      if RANGE_START <= b["t"].astimezone(NY).time() < RANGE_END]
        if len(range_bars) < 25:  # require most of the 30 one-min bars present
            continue
        range_high = max(b["bid_h"] for b in range_bars)  # conservative: bid high
        range_low = min(b["ask_l"] for b in range_bars)   # conservative: ask low
        range_width = range_high - range_low
        if range_width <= 0:
            continue

        post_range = [b for b in bars if b["t"].astimezone(NY).time() >= RANGE_END]
        entry = None
        for b in post_range:
            local_t = b["t"].astimezone(NY).time()
            if local_t >= SESSION_CLOSE:
                break
            long_trig = b["bid_c"] > range_high  # conservative close vs range edge
            short_trig = b["ask_c"] < range_low
            if long_trig or short_trig:
                side = "long" if long_trig else "short"
                if long_trig and short_trig:
                    side = "long"  # shouldn't happen; keep deterministic
                if randomize_side:
                    side = rng.choice(["long", "short"])
                fill_mid = b["mid_c"]
                if gross:
                    entry_price = fill_mid
                else:
                    spread = b["ask_c"] - b["bid_c"]
                    entry_price = fill_mid + spread / 2 * cost_mult if side == "long" \
                        else fill_mid - spread / 2 * cost_mult
                risk = stop_mult * range_width
                stop_price = entry_price - risk if side == "long" else entry_price + risk
                entry = {"t": b["t"], "side": side, "entry_price": entry_price,
                          "risk": risk, "stop_price": stop_price}
                entry_idx = post_range.index(b)
                break
        if entry is None:
            continue

        side = entry["side"]
        exit_price = None
        exit_reason = None
        # Walk subsequent 1-min bars (intrabar stop granularity, independent
        # of the confirmation timeframe used for the entry trigger).
        for b in bars1m:
            if b["t"] <= entry["t"]:
                continue
            local_t = b["t"].astimezone(NY).time()
            if local_t >= SESSION_CLOSE:
                break
            if side == "long" and b["bid_l"] <= entry["stop_price"]:
                exit_price = entry["stop_price"]
                exit_reason = "stop"
                break
            if side == "short" and b["ask_h"] >= entry["stop_price"]:
                exit_price = entry["stop_price"]
                exit_reason = "stop"
                break
        if exit_price is None:
            # Flat at the close: last 1-min bar before 16:00 NY.
            close_bars = [b for b in bars1m if b["t"].astimezone(NY).time() < SESSION_CLOSE]
            if not close_bars:
                continue
            last = close_bars[-1]
            fill_mid = last["mid_c"]
            if gross:
                exit_price = fill_mid
            else:
                spread = last["ask_c"] - last["bid_c"]
                exit_price = fill_mid - spread / 2 * cost_mult if side == "long" \
                    else fill_mid + spread / 2 * cost_mult
            exit_reason = "close"

        pnl = (exit_price - entry["entry_price"]) if side == "long" else (entry["entry_price"] - exit_price)
        r = pnl / entry["risk"] if entry["risk"] > 0 else 0.0
        trades.append({"day": d, "side": side, "pnl": pnl, "r": r,
                        "reason": exit_reason, "range_width": range_width})
    return trades


def summarize(trades, label):
    n = len(trades)
    if n == 0:
        print(f"{label}: 0 trades")
        return None
    wins = sum(1 for t in trades if t["pnl"] > 0)
    net_r = sum(t["r"] for t in trades)
    avg_r = net_r / n
    print(f"{label}: n={n} win%={100*wins/n:.1f} net_R={net_r:.2f} avg_R/trade={avg_r:.4f}")
    return {"n": n, "win_pct": 100 * wins / n, "net_r": net_r, "avg_r": avg_r}


def main():
    base = "data/orb"
    bid = load_csv(f"{base}/US100_1m_bid.csv")
    ask = load_csv(f"{base}/US100_1m_ask.csv")
    merged = merge_bid_ask(bid, ask)
    days = group_by_day(merged)

    def is_2024(d):
        return d.year == 2024

    def is_fwd(d):
        return d.year >= 2025

    periods = [("2024", is_2024), ("fwd_2025_26", is_fwd)]
    results = {}

    for label, pf in periods:
        print(f"\n=== US100 {label} ===")
        net = run_backtest(days, confirm_minutes=1, period_filter=pf)
        gross = run_backtest(days, confirm_minutes=1, gross=True, period_filter=pf)
        net2x = run_backtest(days, confirm_minutes=1, cost_mult=2.0, period_filter=pf)
        rand = run_backtest(days, confirm_minutes=1, randomize_side=True, seed=42, period_filter=pf)
        net_5m = run_backtest(days, confirm_minutes=5, period_filter=pf)

        r_net = summarize(net, f"US100 {label} 1m-confirm NET (real spread)")
        r_gross = summarize(gross, f"US100 {label} 1m-confirm GROSS (mid, no spread)")
        r_2x = summarize(net2x, f"US100 {label} 1m-confirm NET 2x-spread-stress")
        r_rand = summarize(rand, f"US100 {label} 1m-confirm RANDOM-SIDE control (same entry bar logic)")
        r_5m = summarize(net_5m, f"US100 {label} 5m-confirm NET (real spread)")

        results[label] = dict(net=r_net, gross=r_gross, net2x=r_2x, rand=r_rand, net_5m=r_5m)

        # Robustness check (ClickUp 1an339rm7ec): same protocol (halves,
        # 2x cost, random-side control) at 2-, 3- and 4-minute confirmation
        # -- the settings between the 1m result (passed both halves) and
        # the 5m result (failed both halves) -- to see whether the edge
        # holds across the gap or flips somewhere in between.
        confirm_results = {}
        for cm in (2, 3, 4):
            cm_net = run_backtest(days, confirm_minutes=cm, period_filter=pf)
            cm_2x = run_backtest(days, confirm_minutes=cm, cost_mult=2.0, period_filter=pf)
            cm_rand = run_backtest(days, confirm_minutes=cm, randomize_side=True, seed=42, period_filter=pf)
            r_cm_net = summarize(cm_net, f"US100 {label} {cm}m-confirm NET (real spread)")
            r_cm_2x = summarize(cm_2x, f"US100 {label} {cm}m-confirm NET 2x-spread-stress")
            r_cm_rand = summarize(cm_rand, f"US100 {label} {cm}m-confirm RANDOM-SIDE control")
            confirm_results[f"{cm}m"] = dict(net=r_cm_net, net2x=r_cm_2x, rand=r_cm_rand)
        results[label]["confirm_sweep"] = confirm_results

        # Sensitivity: +/-1 step on stop multiple and range window length
        # is not applicable (range window is a fixed 30-min published
        # rule); vary the stop multiplier instead, the only free parameter
        # the strict replication exposes.
        for sm in (0.8, 1.0, 1.2):
            if sm == STOP_MULT:
                continue
            tr = run_backtest(days, confirm_minutes=1, stop_mult=sm, period_filter=pf)
            summarize(tr, f"US100 {label} param stop_mult={sm}")

    print("\n=== JSON SUMMARY ===")
    import json
    print(json.dumps(results, indent=2, default=str))


if __name__ == "__main__":
    main()
