#!/usr/bin/env python3
"""Last-30-minute intraday momentum backtest (ClickUp 1an339rm3mv).

Ad hoc, research-only (not merged into the Go codebase), per project
convention for one-off strategy probes.

Sources:
  - Gao, Han, Li, Zhou (SSRN 2440866, JFE 2018): the first half-hour
    return (prior close to 10:00 ET) predicts the last half-hour return.
  - Baltussen, Da, Lammers, Martens (SSRN 3760365, JFE 2021): the
    rest-of-day return predicts the last 30 minutes across 60+ futures.
  - Counter-evidence (SSRN 7772040): a CFD re-test across 19 CFDs,
    2012-2026, found spread/slippage make intraday momentum
    unprofitable at a retail broker. This test exists to confirm or
    refute that specifically on Capital.com's own spread, per the
    ClickUp task -- not expected to be a winner.

Rule implemented, exactly as specified in the ClickUp task (no parameter
tuning):
  1. At 15:30 America/New_York, compute ret = close(15:30) / close(prev
     session) - 1, where close(prev session) is the previous trading
     day's 16:00 NY close (the last 30m bar of that day) and close(15:30)
     is the 30m bar spanning 15:00-15:30 NY (i.e. the price AT 15:30).
  2. side = long if ret > 0, short if ret < 0. (ret == 0 => no trade;
     essentially never happens with real floats.)
  3. Enter at the 15:30 NY price, exit at the 16:00 NY price (the 30m
     bar spanning 15:30-16:00). One trade/day, every trading day --
     this is an always-in-the-market directional bet, not a
     breakout/threshold signal, so there is no tunable entry threshold
     and MAX_LOSSES_PER_DAY / stop / target do not apply.
  4. Fills: buy at ask, sell at bid (real spread), both legs -- same
     convention as every other ad hoc backtest in this project (see
     data/noiseband/backtest.py).

tradex has no resting/stop orders and this rule needs none -- entry and
exit are both scheduled market fills at known times, so there is no
approximation to flag here (unlike the ORB task in the same batch).

No free parameters exist in the published rule (the reference points --
prior close, 15:30, 16:00 -- are fixed), so "+/-1 step" sensitivity is
approximated by shifting the signal window by +/-30 minutes (comparing
prior-close-to-15:00 and prior-close-to-16:00 against the baseline
prior-close-to-15:30), holding the exit at 16:00 fixed.
"""
import csv
import json
import random
import statistics
import sys
from datetime import datetime, timezone
from zoneinfo import ZoneInfo

NY = ZoneInfo("America/New_York")
UTC = timezone.utc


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
    ask_by_t = {r["t"]: r for r in ask_rows}
    out = {}
    for b in bid_rows:
        a = ask_by_t.get(b["t"])
        if a is None:
            continue
        out[b["t"]] = {
            "mid_close": (b["close"] + a["close"]) / 2,
            "bid_close": b["close"], "ask_close": a["close"],
        }
    return out


def ny_slot(dt_utc):
    local = dt_utc.astimezone(NY)
    return local.date(), local.strftime("%H:%M")


# 30m bar open times: "14:30" bar spans 14:30-15:00 (close(15:00));
# "15:00" bar spans 15:00-15:30 (close(15:30)); "15:30" bar spans
# 15:30-16:00 (close(16:00)).
NEEDED_SLOTS = ["14:30", "15:00", "15:30"]


def build_day_index(bars):
    days = {}
    for t, bar in bars.items():
        d, tm = ny_slot(t)
        days.setdefault(d, {})[tm] = bar
    valid_days = []
    for d, slots in days.items():
        if all(s in slots for s in NEEDED_SLOTS):
            valid_days.append(d)
    valid_days.sort()
    return days, valid_days


def run_backtest(days, valid_days, signal_slot="15:00", gross=False, cost_mult=1.0,
                  randomize_side=False, seed=0):
    """signal_slot is the bar whose close is compared to the prior day's
    16:00 close to form the signal; the trade always enters at the
    15:30 close and exits at the 16:00 close (fixed by the rule)."""
    rng = random.Random(seed)
    trades = []
    for i, d in enumerate(valid_days):
        if i == 0:
            continue
        prev_d = valid_days[i - 1]
        prior_close = days[prev_d]["15:30"]["mid_close"]  # prev day's 16:00 NY close
        signal_bar = days[d][signal_slot]
        signal_price = signal_bar["mid_close"]
        ret = signal_price / prior_close - 1
        if ret == 0:
            continue
        side = "long" if ret > 0 else "short"
        if randomize_side:
            side = rng.choice(["long", "short"])

        entry_bar = days[d]["15:00"]   # close(15:30) -- the fixed entry point
        exit_bar = days[d]["15:30"]    # close(16:00) -- the fixed exit point
        entry_mid = entry_bar["mid_close"]
        exit_mid = exit_bar["mid_close"]

        if gross:
            entry_price, exit_price = entry_mid, exit_mid
        else:
            e_bid, e_ask = entry_bar["bid_close"], entry_bar["ask_close"]
            x_bid, x_ask = exit_bar["bid_close"], exit_bar["ask_close"]
            e_spread, x_spread = (e_ask - e_bid), (x_ask - x_bid)
            if side == "long":
                entry_price = entry_mid + e_spread / 2 * cost_mult
                exit_price = exit_mid - x_spread / 2 * cost_mult
            else:
                entry_price = entry_mid - e_spread / 2 * cost_mult
                exit_price = exit_mid + x_spread / 2 * cost_mult

        pnl = (exit_price - entry_price) if side == "long" else (entry_price - exit_price)
        bps = pnl / entry_price * 10000
        trades.append({"day": str(d), "side": side, "pnl": pnl, "bps": bps, "ret_signal": ret})
    return trades


def summarize(trades, label):
    n = len(trades)
    if n == 0:
        print(f"{label}: 0 trades")
        return None
    wins = sum(1 for t in trades if t["pnl"] > 0)
    bps_list = [t["bps"] for t in trades]
    net_bps = sum(bps_list)
    avg_bps = net_bps / n
    stdev = statistics.pstdev(bps_list) if n > 1 else 0.0
    tstat = (avg_bps / (stdev / (n ** 0.5))) if stdev > 0 else float("nan")
    print(f"{label}: n={n} win%={100*wins/n:.1f} net_bps={net_bps:.1f} "
          f"avg_bps/trade={avg_bps:.3f} t={tstat:.2f}")
    return {"n": n, "win_pct": 100 * wins / n, "net_bps": net_bps,
            "avg_bps": avg_bps, "tstat": tstat}


def main():
    base = "data/intramom"
    configs = [("US100", "2024"), ("US100", "fwd"),
               ("US500", "2024"), ("US500", "fwd"),
               ("US30", "2024"), ("US30", "fwd")]
    results = {}
    for sym, period in configs:
        bid = load_csv(f"{base}/{sym}_full_bid_30m.csv")
        ask = load_csv(f"{base}/{sym}_full_ask_30m.csv")
        merged = merge_bid_ask(bid, ask)
        days, valid_days = build_day_index(merged)
        if period == "2024":
            valid_days = [d for d in valid_days if d.year == 2024]
        else:
            valid_days = [d for d in valid_days if d.year >= 2025]

        print(f"\n=== {sym} {period}: {len(valid_days)} valid trading days ===")
        net = run_backtest(days, valid_days, gross=False, cost_mult=1.0)
        gross = run_backtest(days, valid_days, gross=True)
        net2x = run_backtest(days, valid_days, gross=False, cost_mult=2.0)
        rand = run_backtest(days, valid_days, gross=False, cost_mult=1.0,
                             randomize_side=True, seed=42)

        r_net = summarize(net, f"{sym} {period} NET (real spread)")
        r_gross = summarize(gross, f"{sym} {period} GROSS (mid, no spread)")
        r_2x = summarize(net2x, f"{sym} {period} NET 2x-spread-stress")
        r_rand = summarize(rand, f"{sym} {period} RANDOM-SIDE control (same N)")
        results[(sym, period)] = dict(net=r_net, gross=r_gross, net2x=r_2x, rand=r_rand)

        # No free parameters in the published rule; sensitivity check
        # shifts the signal measurement point +/-30min (entry/exit fixed).
        for alt_slot, label in [("14:30", "signal@15:00(-30m)"), ("15:30", "signal@16:00(+30m)")]:
            tr = run_backtest(days, valid_days, signal_slot=alt_slot)
            summarize(tr, f"{sym} {period} {label}")

    print("\n=== JSON SUMMARY ===")
    out = {f"{s}_{p}": v for (s, p), v in results.items()}
    print(json.dumps(out, indent=2))


if __name__ == "__main__":
    main()
