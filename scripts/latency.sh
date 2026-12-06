#!/bin/bash
# Usage: scripts/latency.sh <broker-host> <topic-namespace>
# Publishes 12 marked readings (33.3 C) for sensor-001, 2 s apart, and prints publish -> SSE delay in ms.
# Needs the stack running (make up). The backend must be connected to the same broker you pass in.
H=$1; NS=$2; T="iot-assessment/$NS/devices/sensor-001/telemetry"
OUT=$(mktemp)
( curl -sN localhost:5174/api/stream | grep --line-buffered '"temperature_c":33.3' | while read -r l; do echo "$(date +%s%N) $l"; done > $OUT ) &
CP=$!
sleep 2
for i in $(seq 1 12); do
  ts=$(date -u +%Y-%m-%dT%H:%M:%S.%NZ)
  echo "{\"device_id\":\"sensor-001\",\"timestamp\":\"$ts\",\"temperature_c\":33.3,\"humidity_pct\":44.4,\"location\":{\"latitude\":31.316105,\"longitude\":73.755653}}"
  sleep 2
done | docker compose exec -T mosquitto mosquitto_pub -l -q 1 -h $H -t "$T"
sleep 2; pkill -P $$ curl; kill $CP 2>/dev/null
python3 - $OUT <<'PY'
import sys,re,datetime,statistics
v=[]
for line in open(sys.argv[1]):
    rx,rest=line.split(' ',1)
    m=re.search(r'"time":"([^"]+)"',rest)
    if not m: continue
    t=m.group(1)
    t=re.sub(r'(\.\d{6})\d*Z',r'\1Z',t)
    dt=datetime.datetime.fromisoformat(t.replace('Z','+00:00')).timestamp()
    v.append(int(rx)/1e9-dt)
v=[x*1000 for x in v]
print(f"n={len(v)} min={min(v):.0f} median={statistics.median(v):.0f} max={max(v):.0f} ms") if v else print("no samples")
PY
