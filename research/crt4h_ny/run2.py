from crt4h import *
D="/home/jonakote/Projects/tradex/data/"
h=load(D+"US100_h1_capital_2022_2026.csv")
base=dict(need_fvg=False,entry="open",target="range",exit_at="c3")
print("=== base (no FVG, 10am open, range target, exit 14:00) — cost views ===")
for m,l in ((0.0,"gross (no spread)"),(1.0,"real spread"),(2.0,"2x spread")):
    report(l, run(h,60,spread_mult=m,**base))
print("=== direction ===")
report("long only", run(h,60,side_filter=1,**base)); report("short only", run(h,60,side_filter=-1,**base))
print("=== neighbouring anchors (C1 open hour ET) ===")
for a in (0,1,2,3,4):
    s=summ(run(h,60,anchor=a*60,**base)); print(fmt(f"anchor {a:02d}:00 -> entry {a+8:02d}:00",s))
print("=== by year ===")
tr=run(h,60,**base)
for y in range(2022,2027): print(fmt(str(y), summ([t for t in tr if t['date'].year==y])))
