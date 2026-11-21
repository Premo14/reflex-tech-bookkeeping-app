#!/bin/bash
# Baseline: send every case through the live file-processor N times, record raw JSON + timing.
# usage: eval/baseline.sh [runs=2]
RUNS=${1:-2}
DIR="$(cd "$(dirname "$0")" && pwd)"
OUT="$DIR/results/baseline_$(date +%Y%m%d_%H%M%S).jsonl"
for f in "$DIR"/cases/*; do
  b=$(basename "$f")
  docker cp "$f" file-processor:/tmp/eval_$b >/dev/null
  for i in $(seq 1 $RUNS); do
    s=$(date +%s)
    r=$(docker exec file-processor curl -sS -m 600 -F "document=@/tmp/eval_$b" http://localhost:8081/process)
    echo "{\"file\":\"$b\",\"run\":$i,\"secs\":$(( $(date +%s)-s )),\"resp\":$(echo "$r" | python3 -c 'import sys,json;print(json.dumps(sys.stdin.read()))')}" >> "$OUT"
  done
  docker exec file-processor rm -f /tmp/eval_$b
done
echo "$OUT"
