from crt4h import *
D="/home/jonakote/Projects/tradex/data/"
h=load(D+"US100_h1_capital_2022_2026.csv")
print("H1 days", len(h), min(h), max(h))
print("=== 1H bars, 2022-2026 (Capital.com bid/ask) ===")
for fvg in (False, True):
  for ent in (("open","fvg") if fvg else ("open",)):
    for tgt in ("range",):
      for ex in ("c3","ny"):
        report(f"fvg={fvg} entry={ent} tgt={tgt} exit={ex}", run(h,60,need_fvg=fvg,entry=ent,target=tgt,exit_at=ex))
print("=== fixed-R targets, fvg required, open entry, exit ny ===")
for r in (1.0,2.0,3.0):
    report(f"R={r}", run(h,60,need_fvg=True,target="R",rmult=r,exit_at="ny"))
