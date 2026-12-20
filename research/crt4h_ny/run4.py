from crt4h import *
import random, statistics
D="/home/jonakote/Projects/tradex/data/"
m=load(D+"US100_m15_capital_2024_2026.csv")
yrs={2024,2025,2026}
act=run(m,15,need_fvg=True,entry="fvg",target="R",rmult=2.0,exit_at="ny",years=yrs)
risks=[t["risk"] for t in act]; N=len(act); A=sum(t["R"] for t in act)
days=[d for d in m if d.year in yrs and d.weekday()<5]
def rnd_trade(rng):
    while True:
        d=rng.choice(days); s3=window(m[d],600,960)
        if len(s3)<20 or s3[0]["m"]!=600: continue
        side=rng.choice((1,-1)); risk=rng.choice(risks)
        ep=s3[0]["ao"] if side==1 else s3[0]["bo"]; stop=ep-side*risk; tp=ep+side*2*risk
        xp=None
        for b in s3:
            if side==1:
                if b["bl"]<=stop: xp=stop;break
                if b["bh"]>=tp: xp=tp;break
            else:
                if b["ah"]>=stop: xp=stop;break
                if b["al"]<=tp: xp=tp;break
        if xp is None: xp=s3[-1]["bc"] if side==1 else s3[-1]["ac"]
        return (xp-ep)*side/risk
rng=random.Random(7); sims=[sum(rnd_trade(rng) for _ in range(N)) for _ in range(2000)]
sims.sort(); pct=sum(s<A for s in sims)/len(sims)*100
print(f"actual 15m-FVG 2R variant: N={N} totR={A:+.2f}")
print(f"random same-N (10am entry, random side, same risk dist, 2R, exit 16:00): median={statistics.median(sims):+.2f} 5%={sims[100]:+.2f} 95%={sims[1900]:+.2f}  actual percentile={pct:.1f}")
