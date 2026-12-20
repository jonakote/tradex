from crt4h import *
import random
D="/home/jonakote/Projects/tradex/data/"
m=load(D+"US100_m15_capital_2024_2026.csv")
h=load(D+"US100_h1_capital_2022_2026.csv")
yrs={2024,2025,2026}
print("=== 15m bars 2024-2026 (finer stop/target resolution + 15m FVG) ===")
report("base 15m (no FVG, 10am open)", run(m,15,years=yrs))
report("base 1H same years (consistency)", run(h,60,years=yrs))
for ent in ("open","fvg"):
  for ex in ("c3","ny"):
    report(f"15m FVG req, entry={ent}, exit={ex}", run(m,15,need_fvg=True,entry=ent,exit_at=ex,years=yrs))
for r in (1.0,2.0,3.0):
    report(f"15m FVG req, entry=fvg, {r}R target, exit ny", run(m,15,need_fvg=True,entry="fvg",target="R",rmult=r,exit_at="ny",years=yrs))
report("15m FVG req, entry=fvg, gross", run(m,15,need_fvg=True,entry="fvg",spread_mult=0,years=yrs))
report("15m FVG req, entry=fvg, 2x spread", run(m,15,need_fvg=True,entry="fvg",spread_mult=2,years=yrs))
print("=== neighbour anchors, 15m, FVG req, entry=fvg ===")
for a in (1,2,3):
    print(fmt(f"anchor {a:02d}:00", summ(run(m,15,anchor=a*60,need_fvg=True,entry="fvg",years=yrs))))
