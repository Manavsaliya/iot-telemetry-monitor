# IoT Telemetry & Live Monitoring System — Phase Plan

Source: *Full Stack IoT Engineering Assignment Specification v1.0*.
Stack: **Go** (backend + simulator) · **React** (frontend) · **PostgreSQL + TimescaleDB** · **Local MQTT broker (Mosquitto 2.x)** · **MapLibre GL + Supercluster** · **Docker Compose**.

---

## 0. Decisions (with justification — these are graded)

| Area | Decision | Why |
|------|----------|-----|
| MQTT broker | **Eclipse Mosquitto 2.x** in Docker (alternates: NanoMQ, EMQX) | See below |
| Backend → browser transport | **SSE (Server-Sent Events)** | Push is one-way; SSE has native auto-reconnect + `Last-Event-ID`, plain HTTP, no extra deps. WebSocket is the documented fallback if bidirectional needs appear |
| DB | **PostgreSQL 16 + TimescaleDB** (`timescale/timescaledb:latest-pg16`) | Hypertable chunking by time, native compression, continuous aggregates, plain SQL |
| Go MQTT client | `eclipse/paho.mqtt.golang` (auto-reconnect, resubscribe on connect) | Mature; reconnect + `OnConnect` resubscribe is built in |
| Go DB driver | `jackc/pgx/v5` + `pgxpool` | Fast, batch/COPY support |
| Go HTTP | stdlib `net/http` (Go 1.22+ mux) + `slog` | Minimal deps, idiomatic |
| Frontend | React 18 + Vite + TypeScript, `zustand` for live state, `uPlot` (or Recharts) for chart | Selector-based store prevents whole-map re-renders; uPlot is very light for live series |
| Map | **MapLibre GL JS** + **OpenStreetMap** raster tiles | Open, no API key |
| Clustering | **supercluster** (`new Supercluster({radius, maxZoom})`, `getClusters(bbox, zoom)`, `getClusterExpansionZoom`) | Required by you; same pattern as the Nova GPS project |

### Broker research summary
- **Mosquitto 2.x — chosen.** Truly open source (EPL-2.0 / EDL-1.0), tiny footprint, one config file, built-in WebSocket listener, lowest CPU/RAM in EMQ's own comparison, and independent academic work found it scales well in local setups. Our load (≤5 devices @ 0.2 msg/s) is trivial; single-threaded is irrelevant here.
- **EMQX** — richest features + dashboard, but since v5.9 (May 2025) it is **BSL 1.1 (source-available, not OSI open source)** and 5.8 (last Apache-2.0 OSS) reached EOL on 2026-02-28. Overkill and a licensing caveat → rejected.
- **NanoMQ** — excellent multi-core throughput, MIT, good edge choice. Runner-up; swap via compose profile if desired.
- **HiveMQ CE** — Apache-2.0 but a JVM (heavy start-up/RAM) for no benefit here.
- Caveat: most published benchmarks are vendor-led (EMQ, 2023); none found covering all four in 2026. Choice is driven by license + simplicity, not raw throughput.
- Broker host/port/credentials stay **env-configurable**, so the public brokers from the PDF (`broker.emqx.io`, `test.mosquitto.org`, `broker.hivemq.com`) work by changing `.env` only.

Sources: [EMQX comparison of OSS brokers](https://www.emqx.com/en/blog/a-comprehensive-comparison-of-open-source-mqtt-brokers-in-2023) · [EMQX vs Mosquitto benchmark](https://www.emqx.com/en/blog/open-mqtt-benchmarking-comparison-emqx-vs-mosquitto) · [EMQX BSL notice](https://www.emqx.com/en/blog/adopting-business-source-license-to-accelerate-mqtt-and-ai-innovation) · [EMQX 5.8 EOL](https://www.emqx.com/en/news/a-notice-on-the-emqx-5-8-open-source-version) · [arXiv 2603.21600](https://arxiv.org/abs/2603.21600)

---

## 1. Repository layout

```
iot-telemetry-monitor/
├── PLAN.md
├── README.md                    # run steps, architecture, AI-usage notes
├── .env.example                 # every knob documented
├── docker-compose.yml           # Part 2: mosquitto + timescaledb + backend + frontend
├── docker-compose.simulator.yml # Part 1: simulator only (joins same broker)
├── mosquitto/mosquitto.conf     # 1883 TCP + 9001 WS, allow_anonymous (dev)
├── simulator/                   # Go module, own Dockerfile
│   ├── cmd/simulator/main.go
│   └── internal/{config,device,model,publisher}/
├── backend/                     # Go module, own Dockerfile
│   ├── cmd/server/main.go
│   ├── internal/{config,mqttingest,validate,store,hub,api}/
│   └── migrations/*.sql
└── frontend/                    # React + Vite, nginx Dockerfile
    └── src/{api,store,components/{Map,Bubble,Drawer,Chart},hooks}/
```

---

## Phase 1 — Foundations & Infrastructure
**Goal:** one command brings up broker + DB; contracts are frozen.

- [x] Repo scaffold, `.gitignore`, Go modules (`simulator`, `backend`), Vite app.
- [x] `mosquitto.conf`: listeners 1883 (MQTT) and 9001 (WebSockets, for debugging via MQTT Explorer); persistence on; healthcheck via `mosquitto_sub -t '$SYS/#' -C 1`.
- [x] TimescaleDB service with healthcheck (`pg_isready`), named volume.
- [x] **Topic contract:** `iot-assessment/${NAMESPACE}/devices/${DEVICE_ID}/telemetry` (NAMESPACE = your-name/uuid; backend subscribes `iot-assessment/${NAMESPACE}/devices/+/telemetry`). Satisfies *topic isolation*.
- [x] **Payload contract** (exact PDF schema): `device_id, timestamp (RFC3339 UTC), temperature_c, humidity_pct, location{latitude, longitude}`; QoS 1, not retained.
- [x] `.env.example` skeleton (see Phase 7 list).

**Exit:** `docker compose up mosquitto timescaledb` healthy; `mosquitto_pub/sub` round-trips on the namespaced topic.

---

## Phase 2 — Part 1: Multi-Instance Device Simulator (separate service)
**Goal:** fully adjustable fleet, independent of the app.

- [x] **Adjustable device count:** `SIM_DEVICE_COUNT` (default 5), **hard-clamped to 5** per assignment (`SIM_MAX_DEVICES=5`, logged when clamped). Unique IDs `sensor-001…`; optional `SIM_DEVICE_PREFIX`.
- [x] **One goroutine per device**, shared `context` for graceful shutdown (SIGINT/SIGTERM → publish stop, disconnect cleanly), `time.Ticker` at `SIM_INTERVAL=5s` (spec: every 5 s). Each device has its **own MQTT client ID** (`sim-sensor-001`) — duplicate client IDs would kick each other off.
- [x] **Geolocation:** at init each device picks fixed random lat/lon inside bbox `SIM_BBOX_MIN_LAT/MAX_LAT/MIN_LON/MAX_LON` (default: India). Seedable (`SIM_SEED`) for reproducible demos. Optional `SIM_MIN_SEPARATION_KM` so markers don't overlap.
- [x] **Realistic data:** per-device Ornstein–Uhlenbeck / bounded random-walk around a base value + slow diurnal sine; temperature 15–40 °C, humidity 20–90 %; **humidity inversely correlated** with temperature drift; max step per tick (≈0.3 °C, ≈1 %) so no jumps. Round to 1 decimal.
- [x] Per-device overrides without rebuilding: `SIM_DEVICES_JSON` (optional: id, lat, lon, base temp) for the demo.
- [x] MQTT resilience: auto-reconnect, buffer/drop-oldest while offline, log reconnects.
- [x] Own `Dockerfile` (multi-stage → `scratch`/distroless), `docker-compose.simulator.yml`, `SIM_LOG_LEVEL`.
- [x] Tests: model smoothness (|Δ| bound), bbox containment, clamp to 5, payload schema.

**Exit:** `docker compose -f docker-compose.simulator.yml up` → 5 devices publish every 5 s; verified with `mosquitto_sub`.

---

## Phase 3 — Database Schema & Persistence (TimescaleDB)
**Goal:** fast 1-hour range queries, cheap "latest per device".

```sql
CREATE EXTENSION IF NOT EXISTS timescaledb;

CREATE TABLE devices (
  device_id    TEXT PRIMARY KEY,
  latitude     DOUBLE PRECISION NOT NULL,
  longitude    DOUBLE PRECISION NOT NULL,
  first_seen   TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_seen    TIMESTAMPTZ NOT NULL,
  last_temp_c  REAL, last_humidity_pct REAL         -- latest snapshot, O(devices) read
);

CREATE TABLE telemetry (
  time          TIMESTAMPTZ NOT NULL,
  device_id     TEXT NOT NULL REFERENCES devices(device_id),
  temperature_c REAL NOT NULL,
  humidity_pct  REAL NOT NULL,
  latitude      DOUBLE PRECISION NOT NULL,
  longitude     DOUBLE PRECISION NOT NULL,
  UNIQUE (device_id, time)                          -- idempotent on QoS1 redelivery
);
SELECT create_hypertable('telemetry','time', chunk_time_interval => INTERVAL '1 day');
CREATE INDEX ON telemetry (device_id, time DESC);   -- serves WHERE device_id=$1 AND time > now()-'1h'
```

- [x] Migrations via `golang-migrate` (or embedded SQL) run on backend start.
- [x] Compression policy (>1 day, segmentby `device_id`), retention policy (e.g. 30 d) — configurable.
- [x] Optional continuous aggregate `telemetry_1m` (avg/min/max per minute) for longer ranges beyond the spec.
- [x] Write path: ingest channel → **batch writer** (flush every N rows or 500 ms) with `pgx.CopyFrom`/`Batch`, `ON CONFLICT DO NOTHING`; device upsert updates `last_*` only if `time >= last_seen` (handles out-of-order).
- [x] `EXPLAIN ANALYZE` of the 1-hour query captured in README as proof of index use.

**Exit:** inserts idempotent; 1-hour query uses index/chunk exclusion.

---

## Phase 4 — Part 2a: Go Backend
**Goal:** resilient ingest → persist → fan-out, plus REST.

**Concurrency model**
```
MQTT (paho) ─► validate ─► ingestCh (buffered) ─┬─► DB batch writer
                                                └─► Hub.Broadcast ─► per-client buffered chan ─► SSE
```
- [x] **MQTT ingestion:** `SetAutoReconnect`, `SetConnectRetry`, exponential backoff, `OnConnect` re-subscribes (clean-session pitfalls), `OnConnectionLost` logs; subscription to namespaced wildcard; QoS 1.
- [x] **Validation:** JSON decode with size limit, required fields, ranges (lat ±90, lon ±180, temp −50..100, humidity 0..100), timestamp parse + sane skew; `device_id` must match topic segment; invalid → counter + log, never crash.
- [x] **Hub (SSE):** register/unregister clients, non-blocking send (slow client dropped/skipped, never blocks ingest), heartbeat comment every 15 s, `Last-Event-ID` optional replay of latest snapshot on connect, CORS config.
- [x] **REST API**
  - `GET /api/devices` → metadata + latest values (from `devices` table).
  - `GET /api/devices/{id}` → single device.
  - `GET /api/devices/{id}/telemetry?window=1h` (default **1h**, max validated; optional `from/to`) → ascending time series; optional `bucket=` downsample.
  - `GET /api/stream` → SSE events: `telemetry` (per message), `device` (new device).
  - `GET /healthz` (liveness) and `GET /readyz` (DB ping + MQTT connected) for compose healthchecks.
- [x] **Graceful shutdown:** `signal.NotifyContext`, `http.Server.Shutdown`, close hub, stop MQTT, **drain & flush writer**, close pool; `errgroup` ties goroutines together.
- [x] Structured logging (`slog`), request IDs, config via env with validation at boot, fail-fast on bad config.
- [x] Tests: validator table tests, hub slow-consumer test, store integration test (testcontainers or compose DB), `-race`.

**Exit:** simulator running → rows in DB, `curl -N /api/stream` shows events ≤ ~100 ms after publish; kill/restart broker → backend recovers automatically.

---

## Phase 5 — Part 2b: React Frontend
**Goal:** flicker-free live map, bubbles, 1-hour drill-down.

- [x] **State (zustand):** `devices: Record<id, {meta, latest}>`; per-device selector hooks so only the affected marker/bubble re-renders. SSE hook (`EventSource`) with status indicator (connected / reconnecting), initial hydrate from `GET /api/devices`.
- [x] **Map (MapLibre GL, OSM raster style):** single map instance created once (`useRef`, never re-created); fit bounds to devices on first load.
- [x] **Clustering with Supercluster — ported from Nova GPS** (`nova-gps-tracker/resources/js/hooks/use-marker-clustering.ts`; deps `supercluster ^8`, `@types/supercluster`, `maplibre-gl ^5`):
  - `useViewportBounds(map)` → `{bounds, zoom}`: rAF + 250 ms throttle on `move`, forced on `moveend`/`zoomend`, zoom rounded to quarter steps so state doesn't change every zoom frame.
  - `useMarkerClustering` → `{clusters, singlePoints, getExpansionZoom, getMembers}`: GeoJSON point features `[lon, lat]` with `properties {deviceId, status, temp, humidity}`; `Supercluster({radius: 60, maxZoom: 20, minPoints: 2, map/reduce})` where `map/reduce` aggregates per-cluster **avg temperature/humidity** (Nova aggregates status counts here); query `getClusters(paddedBbox(bounds, zoom), Math.min(Math.ceil(zoom) + zoomOffset, maxZoom + 1))` (Nova uses `ceil`, not `floor`, to avoid "clustered for no reason" at fractional zooms).
  - `paddedBbox` grows the viewport (30 % / 50 % / 80 % by zoom) so small pans don't pop markers at the edge.
  - Index rebuilt on a `refreshMs` tick (2 s) from the latest positions held in a **ref**, not on every telemetry message; the index is memoized on the feature set + options. Devices are fixed-location here, so the index rebuilds only when the device set changes, and telemetry only touches bubble text.
  - Cluster click → `getExpansionZoom(clusterId)` → `map.easeTo({center, zoom})`; cluster popover/list via `getMembers`.
  - Selected device can be **pinned** (always its own marker, never absorbed into a cluster) while its drawer is open.
  - Unclustered points → device markers + bubbles.
  - Markers are keyed by `deviceId` / `cluster-<id>` and reused (Map of `maplibregl.Marker`), add/remove diffed → **no flicker**.
- [x] **Real-time bubbles:** HTML marker with a callout above the pin: `24.6 °C · 58.2 %`, updated in place; subtle value-change flash, stale (>15 s no data) greyed state.
- [x] **Drill-down drawer:** click marker → side drawer; fetch `GET …/telemetry?window=1h` once, then **append live points from the store** and trim anything older than 1 h; chart line (uPlot) w/ tooltip, current value header, device id + coordinates; close restores map state. Gap handling if the stream reconnects (refetch tail).
- [x] **UX/Accessibility/Responsive:** keyboard-focusable markers (`role=button`, aria-label with values), Esc closes drawer, drawer becomes bottom sheet < 768 px, color-contrast checked, `prefers-reduced-motion` respected, loading/empty/error states.
- [x] Vite env `VITE_API_BASE`; production build served by nginx (reverse-proxies `/api` incl. SSE: `proxy_buffering off`).
- [x] Verify with Playwright MCP: golden path, 375/768/1440 px breakpoints, a11y snapshot.

**Exit:** bubbles update within the 5 s cadence without page refresh; chart live-updates; no marker flicker (checked via DOM-node identity / performance panel).

---

## Phase 6 — Containerization & Operability
- [x] Multi-stage Dockerfiles (Go → distroless/alpine non-root; frontend → nginx).
- [x] `docker-compose.yml`: `mosquitto`, `timescaledb`, `backend`, `frontend` with **healthchecks + `depends_on: condition: service_healthy`**, restart policies, named volumes, one network.
- [x] `docker-compose.simulator.yml` (Part 1 standalone; `network_mode`/external network or points at any broker via env — local Mosquitto *or* a public one).
- [x] `.env.example` documents: `MQTT_HOST/PORT/USERNAME/PASSWORD/TLS`, `TOPIC_NAMESPACE`, `DB_*`, `HTTP_PORT`, `SIM_DEVICE_COUNT`, `SIM_INTERVAL`, `SIM_BBOX_*`, `SIM_SEED`, `LOG_LEVEL`, `RETENTION_DAYS`, `VITE_API_BASE`.
- [x] `Makefile`/scripts: `make up`, `make sim`, `make down`, `make test`.
- [x] Zero-friction start: `cp .env.example .env && docker compose up --build` → open `http://localhost:8080`.

---

## Phase 7 — Verification, Resilience Drills & Documentation
- [x] **E2E latency measurement:** (≤0.3 s, see README) simulator publish ts → bubble update (log + README number).
- [x] **Chaos drills** (done 2026-12-06: broker, DB, backend SIGKILL; browser offline/online not drilled: Playwright offline mode does not drop an open SSE stream; reconnect relies on native EventSource + snapshot-on-connect): stop broker (backend reconnects), stop DB (readyz fails, writer retries with backoff), kill backend mid-write (no loss of flushed data), browser offline/online (SSE reconnect + refetch).
- [x] Switch to a **public broker** via `.env` only to prove portability (namespaced topic).
- [~] `go vet` + `go test -race` + tsc + oxlint pass; still open: `staticcheck` (not installed), frontend unit tests (store, supercluster adapter).
- [x] **README:** architecture diagram, data flow, decision table (above), run steps, API reference, `EXPLAIN` output, known limitations.
- [x] **AI-augmented engineering log** (`docs/AI_NOTES.md`): what was generated, what was verified, bugs the AI missed (e.g. duplicate MQTT client IDs, clean-session resubscribe, SSE buffering behind nginx, out-of-order `last_seen`, marker re-creation flicker) — directly maps to the evaluation criterion.
- [x] Demo script (5 min): start → map → bubbles → drill-down → kill broker/restart → scale `SIM_DEVICE_COUNT`.

---

## Assignment Coverage Matrix

| PDF requirement | Phase |
|---|---|
| §2 broker via env vars; public broker option; local broker optional | 0, 1, 6 |
| §2 topic isolation with unique namespace | 1, 2, 4 |
| §3 multi-instance, ≤5 devices, unique IDs, env-configurable | 2 |
| §3 5-second publish interval | 2 |
| §3 random fixed GPS within bbox (configurable) | 2 |
| §3 smooth temperature/humidity | 2 |
| §3 exact JSON payload schema | 1, 2, 4 (validation) |
| §4.1 MQTT ingest, validation, graceful reconnect | 4 |
| §4.1 DB persistence indexed for time-range/historical/charting | 3 |
| §4.1 real-time push to browsers | 4 (SSE), 5 |
| §4.1 REST for device metadata + rolling 1 h history | 4 |
| §4.2 live map of all devices (MapLibre) | 5 |
| §4.2 real-time telemetry bubbles above markers | 5 |
| §4.2 click → live 1-hour temperature line chart | 5 |
| §5 Dockerfiles ×3, compose, `.env.example`, Git repo | 1, 6 |
| §6 latency, idiomatic Go, graceful shutdown, MQTT resilience, indexing | 3, 4, 7 |
| §6 no marker flicker, responsive charting, clean components | 5 |
| §6 health readiness, reproducible builds | 6 |
| §6 AI-augmented engineering (explain/justify/edge cases) | 7 |
| *Extra (yours):* Supercluster clustering, separate adjustable simulator | 2, 5 |

## Open notes
- With ≤5 devices clustering triggers only when zoomed out / devices are close. Use `SIM_MIN_SEPARATION_KM` low or a tight bbox in the demo to show it; clustering code stays generic for larger fleets.
- Clustering mirrors the Nova GPS hook (`~/Byte-Builders/nova-gps-tracker/resources/js/hooks/use-marker-clustering.ts`); only the aggregates (temp/humidity instead of vehicle status) and the data source change.
- OSM public tile server is fine for a local demo; for anything beyond, switch the style URL via env.
