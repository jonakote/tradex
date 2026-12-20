"""4H CRT (2am/6am/10am New York) backtest, US100, Capital.com bid/ask bars.

Mechanised from the @tylerg video:
  C1 = 4H candle opening at A ET (default 02:00), C2 = A+4h (06:00), C3 = A+8h (10:00).
  Long : C2.low < C1.low (sweep), C2.close > C1.low (closed back inside), C2.high <= C1.high.
  Short: mirror.  Signal geometry on MID prices.
  Imbalance: 3-bar FVG in the reversal direction, the third bar inside C2 and at/after
             the sweep-extreme bar (bull: low[i] > high[i-2]).
  Entry: "open" = market at C3 open (ask for longs, bid for shorts)  <- executable in tradex
         "fvg"  = market at the close of the first C3 bar that trades into the FVG
  Stop : C2 sweep extreme.  Target: "range" = C1 opposite extreme, or N R.
  Exit : stop/target on the correct side of the book (stop wins same-bar ties),
         else time exit at C3 close ("c3") or 16:00 ET ("ny").
  spread_mult: extra cost = (mult-1) x the entry spread, charged per trade (2x cost stress).
"""
import csv, sys, random, datetime as dt
from zoneinfo import ZoneInfo
from collections import defaultdict

NY = ZoneInfo("America/New_York")


def load(path):
    days = defaultdict(list)
    with open(path) as f:
        r = csv.reader(f); next(r)
        for row in r:
            t = dt.datetime.fromisoformat(row[0]).replace(tzinfo=dt.timezone.utc).astimezone(NY)
            bo, bh, bl, bc, ao, ah, al, ac = map(float, row[1:])
            days[t.date()].append(dict(m=t.hour * 60 + t.minute, bo=bo, bh=bh, bl=bl, bc=bc,
                                       ao=ao, ah=ah, al=al, ac=ac,
                                       o=(bo + ao) / 2, h=(bh + ah) / 2, l=(bl + al) / 2, c=(bc + ac) / 2))
    return days


def window(bars, a, b):
    return [x for x in bars if a <= x["m"] < b]


def ohlc(seg):
    return seg[0]["o"], max(x["h"] for x in seg), min(x["l"] for x in seg), seg[-1]["c"]


def run(days, barmin, anchor=120, need_fvg=False, entry="open", target="range", rmult=2.0,
        exit_at="c3", spread_mult=1.0, years=None, side_filter=0):
    need = 240 // barmin
    trades = []
    for d in sorted(days):
        if d.weekday() >= 5 or (years and d.year not in years):
            continue
        bars = days[d]
        s1 = window(bars, anchor, anchor + 240)
        s2 = window(bars, anchor + 240, anchor + 480)
        if len(s1) < need * 0.75 or len(s2) < need * 0.75:
            continue
        o1, h1, l1, c1 = ohlc(s1)
        o2, h2, l2, c2 = ohlc(s2)
        side = 0
        if l2 < l1 and c2 > l1 and h2 <= h1:
            side = 1
        elif h2 > h1 and c2 < h1 and l2 >= l1:
            side = -1
        if not side or (side_filter and side != side_filter):
            continue
        seq = s1 + s2
        ext = min(range(len(s1), len(seq)), key=lambda i: seq[i]["l"]) if side == 1 else \
            max(range(len(s1), len(seq)), key=lambda i: seq[i]["h"])
        fvg = None
        for i in range(max(ext, 2), len(seq)):
            if side == 1 and seq[i]["l"] > seq[i - 2]["h"]:
                fvg = (seq[i - 2]["h"], seq[i]["l"])
            if side == -1 and seq[i]["h"] < seq[i - 2]["l"]:
                fvg = (seq[i]["h"], seq[i - 2]["l"])
        if need_fvg and not fvg:
            continue
        c3s = anchor + 480
        end = c3s + 240 if exit_at == "c3" else 16 * 60
        s3 = window(bars, c3s, end)
        if not s3 or s3[0]["m"] != c3s:
            continue
        stop = l2 if side == 1 else h2
        k0 = 0
        if entry == "open":
            ep = s3[0]["ao"] if side == 1 else s3[0]["bo"]
            spread = s3[0]["ao"] - s3[0]["bo"]
        else:
            if not fvg:
                continue
            k0 = None
            for k, b in enumerate(s3):
                if (side == 1 and b["bl"] <= stop) or (side == -1 and b["ah"] >= stop):
                    break
                if (side == 1 and b["l"] <= fvg[1]) or (side == -1 and b["h"] >= fvg[0]):
                    k0 = k + 1
                    ep = b["ac"] if side == 1 else b["bc"]
                    spread = b["ac"] - b["bc"]
                    break
            if k0 is None or k0 >= len(s3):
                continue
        risk = (ep - stop) * side
        if risk <= 0:
            continue
        tp = (h1 if side == 1 else l1) if target == "range" else ep + side * rmult * risk
        if (tp - ep) * side <= 0:
            continue
        xp = None; amb = False
        for b in s3[k0:]:
            if side == 1:
                hs, ht = b["bl"] <= stop, b["bh"] >= tp
                if hs: xp = stop; amb = ht; break
                if ht: xp = tp; break
            else:
                hs, ht = b["ah"] >= stop, b["al"] <= tp
                if hs: xp = stop; amb = ht; break
                if ht: xp = tp; break
        if xp is None:
            xp = s3[-1]["bc"] if side == 1 else s3[-1]["ac"]
        gross = (xp - ep) * side - (spread_mult - 1) * spread
        trades.append(dict(date=d, side=side, risk=risk, pts=gross, R=gross / risk, amb=amb,
                           spread=spread, fvg=bool(fvg)))
    return trades


def summ(tr):
    n = len(tr)
    if not n:
        return dict(n=0)
    R = sum(t["R"] for t in tr)
    gp = sum(t["R"] for t in tr if t["R"] > 0); gl = -sum(t["R"] for t in tr if t["R"] < 0)
    return dict(n=n, win=100 * sum(t["R"] > 0 for t in tr) / n, totR=R, avgR=R / n,
                pts=sum(t["pts"] for t in tr), pf=gp / gl if gl else float("inf"),
                amb=sum(t["amb"] for t in tr))


def fmt(label, s):
    if not s["n"]:
        return f"{label:44s} n=0"
    return (f"{label:44s} n={s['n']:4d} win={s['win']:5.1f}% totR={s['totR']:+7.2f} "
            f"avgR={s['avgR']:+.3f} PF={s['pf']:4.2f} pts={s['pts']:+8.1f} amb={s['amb']}")


def report(label, tr):
    a = [t for t in tr if t["date"].year <= 2024]
    b = [t for t in tr if t["date"].year >= 2025]
    print(fmt(label + " ALL", summ(tr)))
    print(fmt("   2022-24 (in-sample)", summ(a)))
    print(fmt("   2025-26 (forward)", summ(b)))
