#!/usr/bin/env python3
"""Noise-band intraday momentum backtest (ClickUp 1an339rm3mu).

Ad hoc, research-only (not merged into the Go codebase), per project
convention for one-off strategy probes. Implements the Zarattini/Aziz/
Barbon "noise area" rule (SSRN 4824172) as adapted for Nasdaq futures by
SSRN 7609644 / the public "NQ noise bands" writeup (orderblock.net/nq),
applied to Capital.com's US100 and US500 CFDs.

Rules implemented (see docs/NOISE_BAND_SPEC.md for the full citation):
  1. Session = 09:30-16:00 America/New_York. 12 checks/day: the 30-minute
     bar closes at 10:00, 10:30, ..., 15:30 NY.
  2. For each check time, sigma = mean of the past 14 trading days' abs
     move from that day's 09:30 open to the same check time.
  3. UpperBound = max(Open, PrevClose) * (1+sigma)
     LowerBound = min(Open, PrevClose) * (1-sigma)
  4. A check bar closing above Upper = long signal; below Lower = short.
     tradex adaptation: fill at the SAME bar's close (not the published
     next-bar open) -- matches every other detector in this codebase
     ("signal knowable only at the confirming bar's close"), explicitly
     flagged as a deviation from the published spec.
  5. Stop = 0.24*sigma beyond the CURRENT check's line (trails as the
     lines step forward every 30 min), floored/capped at a max distance
     (58.5 index points, the NQ-specific published cap, applied to
     US100 only -- no published S&P-scale equivalent exists for US500,
     flagged as a deviation). Target = 1.5*sigma from entry.
  6. Stops/targets are evaluated only at the next semi-hourly checks
     (matches the published "stops trigger only at semi-hourly
     intervals"), never intrabar.
  7. Flat at 16:00 NY. No new entries after 4 losing trades same day.
     After a stop, flat until the next check (no immediate re-entry).

Signals are built on MID prices; fills use the correct side of the book
(ask on a buy, bid on a sell) -- same convention as the project's other
spread-aware ad hoc backtests (see the @tylerg CRT test in
STRATEGY_SUITE.md).
"""
import csv
import math
import random
import statistics
import sys
from datetime import datetime, timedelta, timezone
from zoneinfo import ZoneInfo

NY = ZoneInfo("America/New_York")
UTC = timezone.utc

LOOKBACK = 14
STOP_MULT = 0.24
TARGET_MULT = 1.5
MAX_LOSSES_PER_DAY = 4
NQ_STOP_CAP_POINTS = 58.5  # published hard cap, NQ/US100 scale only


def load_csv(path):
    rows = []
    with open(path) as f:
        r = csv.DictReader(f)
        for row in r:
            rows.append({
                "t": datetime.fromtimestamp(int(row["open_time_ms"]) / 1000, tz=UTC),
                "open": float(row["open"]), "high": float(row["high"]),
                "low": float(row["low"]), "close": float(row["close"]),
            })
    rows.sort(key=lambda x: x["t"])
    return rows


def merge_bid_ask(bid_rows, ask_rows):
    """Return dict keyed by UTC open_time -> {open/high/low/close mid, bid, ask}."""
    ask_by_t = {r["t"]: r for r in ask_rows}
    out = {}
    for b in bid_rows:
        a = ask_by_t.get(b["t"])
        if a is None:
            continue
        out[b["t"]] = {
            "mid_open": (b["open"] + a["open"]) / 2,
            "mid_close": (b["close"] + a["close"]) / 2,
            "bid_close": b["close"], "ask_close": a["close"],
        }
    return out


def ny_slot(dt_utc):
    """Return (ny_date, ny_time_str) for a bar's OPEN time in UTC."""
    local = dt_utc.astimezone(NY)
    return local.date(), local.strftime("%H:%M")

CHECK_TIMES = ["10:00", "10:30", "11:00", "11:30", "12:00", "12:30",
               "13:00", "13:30", "14:00", "14:30", "15:00", "15:30"]
OPEN_TIME = "09:30"


def build_day_index(bars):
    """Group bars by NY trading day; return {date: {time_str: bar}} and sorted dates."""
    days = {}
    for t, bar in bars.items():
        d, tm = ny_slot(t)
        days.setdefault(d, {})[tm] = bar
    valid_days = []
    for d, slots in days.items():
        if OPEN_TIME in slots and all(c in slots for c in CHECK_TIMES):
            valid_days.append(d)
    valid_days.sort()
    return days, valid_days


def run_backtest(days, valid_days, stop_mult=STOP_MULT, target_mult=TARGET_MULT,
                  lookback=LOOKBACK, use_stop_cap=False, cost_mult=1.0, gross=False,
                  randomize_side=False, seed=0):
    rng = random.Random(seed)
    trades = []
    # move[d][check] = abs(close_mid/open_mid - 1) for day d
    moves = {}
    opens = {}
    prevclose = {}
    for i, d in enumerate(valid_days):
        slots = days[d]
        o = slots[OPEN_TIME]["mid_open"]
        opens[d] = o
        moves[d] = {c: abs(slots[c]["mid_close"] / o - 1) for c in CHECK_TIMES}
        if i > 0:
            prev_d = valid_days[i - 1]
            prevclose[d] = days[prev_d]["15:30"]["mid_close"]

    for i, d in enumerate(valid_days):
        if i < lookback or d not in prevclose:
            continue
        slots = days[d]
        o = opens[d]
        pc = prevclose[d]
        losses_today = 0
        position = None  # dict with side, entry_price, entry_sigma, stop_dist, target_dist
        for ci, c in enumerate(CHECK_TIMES):
            sigma = statistics.mean(
                moves[valid_days[i - k]][c] for k in range(1, lookback + 1)
            )
            ub = max(o, pc) * (1 + sigma)
            lb = min(o, pc) * (1 - sigma)
            bar = slots[c]
            mid_close = bar["mid_close"]

            if position is not None:
                # Evaluate exit at this check: trailing stop / target / crossover.
                side = position["side"]
                stop_dist = stop_mult * sigma
                if use_stop_cap:
                    stop_dist = min(stop_dist, NQ_STOP_CAP_POINTS / o)
                # Trailing stop: 0.24*sigma beyond the CURRENT check's line
                # (the line itself steps forward every 30 min with the new
                # sigma for that check, so the stop trails automatically).
                if side == "long":
                    stop_price = ub * (1 - stop_mult * sigma)
                    hit_stop = mid_close <= stop_price
                    hit_target = mid_close >= position["target_price"]
                else:
                    stop_price = lb * (1 + stop_mult * sigma)
                    hit_stop = mid_close >= stop_price
                    hit_target = mid_close <= position["target_price"]

                exit_now = hit_stop or hit_target or ci == len(CHECK_TIMES) - 1
                if exit_now:
                    exit_fill_mid = mid_close
                    exit_bid, exit_ask = bar["bid_close"], bar["ask_close"]
                    if gross:
                        exit_price = exit_fill_mid
                    else:
                        spread = exit_ask - exit_bid
                        if side == "long":
                            exit_price = exit_fill_mid - spread / 2 * cost_mult  # sell at bid-ish
                        else:
                            exit_price = exit_fill_mid + spread / 2 * cost_mult
                    pnl = (exit_price - position["entry_price"]) if side == "long" else (position["entry_price"] - exit_price)
                    r_mult = pnl / position["risk"] if position["risk"] > 0 else 0.0
                    trades.append({
                        "day": d, "entry_check": position["entry_check"], "exit_check": c,
                        "side": side, "pnl": pnl, "r": r_mult, "risk": position["risk"],
                        "reason": "stop" if hit_stop else ("target" if hit_target else "flat_close"),
                    })
                    position = None
                    if pnl < 0:
                        losses_today += 1
                    continue  # flat until next check (no same-check re-entry)

            if position is None and losses_today < MAX_LOSSES_PER_DAY and ci < len(CHECK_TIMES) - 1:
                long_signal = mid_close > ub
                short_signal = mid_close < lb
                if not (long_signal or short_signal):
                    continue
                side = "long" if long_signal else "short"
                if randomize_side:
                    side = rng.choice(["long", "short"])
                entry_fill_mid = mid_close
                bid, ask = bar["bid_close"], bar["ask_close"]
                if gross:
                    entry_price = entry_fill_mid
                else:
                    spread = ask - bid
                    if side == "long":
                        entry_price = entry_fill_mid + spread / 2 * cost_mult
                    else:
                        entry_price = entry_fill_mid - spread / 2 * cost_mult
                stop_dist = stop_mult * sigma * o
                if use_stop_cap:
                    stop_dist = min(stop_dist, NQ_STOP_CAP_POINTS)
                target_dist = target_mult * sigma * o
                if side == "long":
                    target_price = entry_fill_mid + target_dist
                else:
                    target_price = entry_fill_mid - target_dist
                position = {
                    "side": side, "entry_price": entry_price, "entry_check": c,
                    "risk": stop_dist, "target_price": target_price,
                }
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
    import os
    base = "data/noiseband"
    configs = [("US100", "2024"), ("US100", "fwd"), ("US500", "2024"), ("US500", "fwd")]
    results = {}
    for sym, period in configs:
        bid = load_csv(f"{base}/{sym}_{period}_bid_30m.csv")
        ask = load_csv(f"{base}/{sym}_{period}_ask_30m.csv")
        merged = merge_bid_ask(bid, ask)
        days, valid_days = build_day_index(merged)
        use_cap = (sym == "US100")

        print(f"\n=== {sym} {period}: {len(valid_days)} valid trading days ===")
        net_trades = run_backtest(days, valid_days, use_stop_cap=use_cap, gross=False, cost_mult=1.0)
        gross_trades = run_backtest(days, valid_days, use_stop_cap=use_cap, gross=True)
        net2x_trades = run_backtest(days, valid_days, use_stop_cap=use_cap, gross=False, cost_mult=2.0)
        rand_trades = run_backtest(days, valid_days, use_stop_cap=use_cap, gross=False, cost_mult=1.0,
                                    randomize_side=True, seed=42)

        r_net = summarize(net_trades, f"{sym} {period} NET (real spread)")
        r_gross = summarize(gross_trades, f"{sym} {period} GROSS (mid, no spread)")
        r_2x = summarize(net2x_trades, f"{sym} {period} NET 2x-spread-stress")
        r_rand = summarize(rand_trades, f"{sym} {period} RANDOM-SIDE control (same N, same risk)")
        results[(sym, period)] = dict(net=r_net, gross=r_gross, net2x=r_2x, rand=r_rand)

        # Parameter sensitivity: +/-1 step on stop and target multiplier, and lookback.
        for stop_m in (0.20, 0.24, 0.28):
            for target_m in (1.25, 1.5, 1.75):
                if stop_m == STOP_MULT and target_m == TARGET_MULT:
                    continue
                tr = run_backtest(days, valid_days, stop_mult=stop_m, target_mult=target_m,
                                   use_stop_cap=use_cap)
                summarize(tr, f"{sym} {period} param stop={stop_m} target={target_m}")
        for lb in (13, 14, 15):
            if lb == LOOKBACK:
                continue
            tr = run_backtest(days, valid_days, lookback=lb, use_stop_cap=use_cap)
            summarize(tr, f"{sym} {period} param lookback={lb}")

    print("\n=== JSON SUMMARY ===")
    import json
    out = {f"{s}_{p}": v for (s, p), v in results.items()}
    print(json.dumps(out, indent=2))


if __name__ == "__main__":
    main()
