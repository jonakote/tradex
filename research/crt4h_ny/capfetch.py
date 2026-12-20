import json, urllib.request, sys, time, datetime as dt, csv
env={}
for l in open('/home/jonakote/Projects/tradex/.env'):
    l=l.strip()
    if l and not l.startswith('#') and '=' in l: k,v=l.split('=',1); env[k]=v.strip().strip('"')
B=env['CAPITAL_BASE_URL']; H=json.load(open('.capsess'))
res, start, end, out = sys.argv[1], dt.datetime.fromisoformat(sys.argv[2]), dt.datetime.fromisoformat(sys.argv[3]), sys.argv[4]
step = {"HOUR":dt.timedelta(days=40),"MINUTE_15":dt.timedelta(days=10)}[res]
rows={}
cur=start
while cur<end:
    nxt=min(cur+step,end)
    u=f"{B}/api/v1/prices/US100?resolution={res}&max=1000&from={cur:%Y-%m-%dT%H:%M:%S}&to={nxt:%Y-%m-%dT%H:%M:%S}"
    for a in range(5):
        try:
            d=json.load(urllib.request.urlopen(urllib.request.Request(u,headers=H),timeout=30)); break
        except urllib.error.HTTPError as e:
            if e.code==404: d={'prices':[]}; break
            time.sleep(2+a*2)
    for p in d['prices']:
        rows[p['snapshotTimeUTC']]=[p['snapshotTimeUTC']]+[p[k][s] for s in ('bid','ask') for k in ('openPrice','highPrice','lowPrice','closePrice')]
    if len(d['prices'])>=1000: print("WARN truncated",cur,flush=True)
    cur=nxt; time.sleep(0.15)
with open(out,'w',newline='') as f:
    w=csv.writer(f); w.writerow(['utc','bo','bh','bl','bc','ao','ah','al','ac'])
    for k in sorted(rows): w.writerow(rows[k])
print(res,len(rows),min(rows),max(rows))
