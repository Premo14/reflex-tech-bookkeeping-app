#!/bin/bash
RUNS=${1:-1}
DIR="$(cd "$(dirname "$0")" && pwd)"
OUT="$DIR/results/phase1_$(date +%Y%m%d_%H%M%S).jsonl"
CATS=$(docker exec postgres psql -U user -d reflex-tech-bookkeeping-app-postgres-db -Atc "select json_agg(json_build_object('id',id,'code',code,'name',name,'description',description) order by code) from chart_accounts where type='EXPENSE' and active=true;")
echo "$CATS" > /tmp/eval_cats.json
docker cp /tmp/eval_cats.json file-processor:/tmp/eval_cats.json >/dev/null
for f in "$DIR"/cases/*; do
  b=$(basename "$f")
  docker cp "$f" file-processor:/tmp/eval_$b >/dev/null
  for i in $(seq 1 $RUNS); do
    s=$(date +%s)
    r=$(docker exec file-processor curl -sS -m 600 -F "document=@/tmp/eval_$b" -F "categories=</tmp/eval_cats.json" http://localhost:8081/process)
    echo "{\"file\":\"$b\",\"run\":$i,\"secs\":$(( $(date +%s)-s )),\"resp\":$(echo "$r" | python3 -c 'import sys,json;print(json.dumps(sys.stdin.read()))')}" >> "$OUT"
  done
  docker exec file-processor rm -f /tmp/eval_$b
done
echo "$OUT"
