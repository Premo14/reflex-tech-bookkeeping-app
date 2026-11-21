#!/usr/bin/env python3
"""Score a results .jsonl against labels.json. usage: score.py results/x.jsonl"""
import json,re,sys,collections
L=json.load(open(__file__.rsplit('/',1)[0]+'/labels.json')); L.pop('_note',None)
def nv(s): return re.sub(r'[^a-z0-9]','',(s or '').lower())
def tend(t):
    t=(t or '').lower()
    return {'visa':'card','mastercard':'card','amex':'card','debit':'card','credit':'card','ach':'transfer'}.get(t,t)
def num(x):
    try: return float(str(x).replace(',',''))
    except: return 0.0
stats=collections.defaultdict(lambda:collections.Counter()); bad=[]
for l in open(sys.argv[1]):
    d=json.loads(l)
    try: r=json.loads(d['resp'])
    except: r={}
    g=L.get(d['file']);
    if not g: continue
    got={'date':(r.get('timestamp') or '')[:10],'vendor':r.get('vendor') or '','total':num(r.get('amount')),
         'tax':num(r.get('taxAmount')),'currency':r.get('currencyCode') or '','tender':tend(r.get('tender'))}
    for k,gv in g.items():
        v=got[k]
        if k=='vendor': ok=(nv(v)==nv(gv)) or (nv(gv) and nv(gv) in nv(v)) or (nv(v) and nv(v) in nv(gv)); blank=not v
        elif k in('total','tax'): ok=abs(v-gv)<0.005; blank=(v==0 and gv!=0)
        else: ok=(v==gv); blank=(v=='')
        c=stats[k]; c['n']+=1
        if ok: c['correct']+=1
        elif blank: c['blank']+=1
        else:
            c['WRONG']+=1; bad.append((d['file'],d['run'],k,gv,v))
print(f"{'field':9} {'n':>3} {'correct':>8} {'blank':>6} {'WRONG':>6}")
for k,c in stats.items(): print(f"{k:9} {c['n']:>3} {c['correct']:>8} {c['blank']:>6} {c['WRONG']:>6}")
print('\nwrong values (file,run,field,expected,got) — run 1 only:')
for b in bad:
    if b[1]==1 and b[2] in('total','tax','date','vendor'): print(' ',b)
