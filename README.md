# IoT Telemetry Monitor

Fake sensors send temperature and humidity over MQTT. A Go backend stores the data in a database and pushes it live to a React map.

```
Simulator (5 devices) ──MQTT──► Mosquitto ──► Backend ──► TimescaleDB
                                                 │
                                                 └──► React map (live bubbles + 1-hour chart)
```

## Architecture

```
Simulator ─MQTT QoS1─► Mosquitto ─► Backend (Go)
                                      │ validate ─► buffered channel ─┬─► batch writer ─► TimescaleDB
                                      │                               └─► SSE hub ─► per-client buffer ─► browser
                                      └─ REST: devices, 1-hour history
Browser: zustand store ─► MapLibre + Supercluster markers ─► drawer chart (uPlot)
```

Data flow: a device publishes every 5 s. The backend validates the message, writes it in batches and pushes it to every open browser over Server-Sent Events. On connect the browser gets a snapshot of all devices, then live readings.

| Choice | Why |
|--------|-----|
| Mosquitto 2.x | Open source, tiny, one config file. EMQX moved to a source-available licence. |
| SSE, not WebSocket | Data only flows server to browser. Reconnect is built in. |
| TimescaleDB | Time-chunked table, compression, per-minute aggregates, plain SQL. |
| zustand + keyed markers | Only the changed marker re-renders; markers are reused so nothing flickers. |
| MapLibre + OpenStreetMap | No API key needed. |

## What you need

- Docker (with Compose v2)
- Go 1.27 (only for running tests)
- Optional: `mosquitto-clients`, to watch messages in your terminal

## Setup

```bash
cp .env.example .env
```

Open `.env` and change `TOPIC_NAMESPACE` to something unique (like `yourname-1234`). Leave the rest as is.

## Run

**1. Start the full stack**

```bash
make up                    # or: docker compose up --build -d
docker compose ps          # wait until everything says "healthy"
```

Open http://localhost:5174 (`WEB_PORT` in `.env`).

**2. Start the simulator**

```bash
make sim                   # or: docker compose -f docker-compose.simulator.yml up --build -d
```

You now have 5 devices publishing every 5 seconds.

**3. Watch the messages** (in another terminal)

```bash
mosquitto_sub -h localhost -t 'iot-assessment/<your-namespace>/devices/+/telemetry' -v
```

**4. Stop everything**

```bash
docker compose -f docker-compose.simulator.yml down
docker compose down        # add -v to also delete the data
```

## Test

Simulator tests:

```bash
cd simulator && go test -race ./...
```

Backend database tests need a database, so start a temporary one:

```bash
docker run -d --name iot-test-db -e POSTGRES_PASSWORD=t -p 55432:5432 timescale/timescaledb:latest-pg18
cd backend
TEST_DATABASE_URL=postgres://postgres:t@localhost:55432/postgres go test -race ./...
docker rm -f iot-test-db
```

Without `TEST_DATABASE_URL`, those database tests are skipped. If your Go is older than 1.27.4, prefix the commands with `GOTOOLCHAIN=go1.27.4`.

Frontend checks: `cd frontend && npm run lint && npx tsc -b`. Or run `make test` for everything.

## API

| Endpoint | Returns |
|----------|---------|
| `GET /api/devices` | All devices with their latest reading |
| `GET /api/devices/{id}` | One device |
| `GET /api/devices/{id}/telemetry?window=1h` | Readings in ascending time order. Also `from`/`to` (RFC 3339) and `bucket=1m`. Maximum range 7 days |
| `GET /api/stream` | SSE: `snapshot` on connect, then `telemetry` and `device` events; heartbeat every 15 s |
| `GET /healthz`, `GET /readyz` | Liveness; readiness (database and broker connected) |

## Measured results

- **Latency:** see the table below.
- **Broker stop/start, database stop/start, backend killed with SIGKILL:** all recovered on their own. After the kill, new rows resumed within seconds and there were no duplicate rows. Readings sent while the backend was down are lost (devices are not buffered at the backend).
- **Public broker:** setting `MQTT_HOST=broker.hivemq.com` in `.env` (nothing else) made backend and simulator work through it.
- **Browser checks** (headless Chromium): live bubbles update in place, drawer opens and closes with Esc, drawer is a bottom sheet at 375 px, axe accessibility scan reports no violations.

## Latency test

`scripts/latency.sh <broker-host> <namespace>` publishes 12 readings, 2 s apart, through the given broker. Each reading carries its send time, and the script prints the delay until it arrives on `/api/stream`. The backend must use the same broker (`MQTT_HOST` in `.env`).

```bash
scripts/latency.sh mosquitto "$(grep ^TOPIC_NAMESPACE .env | cut -d= -f2)"
```

Results (2026-12-06, one machine, 12 messages per run):

| Broker | Median | Fastest | Slowest |
|--------|--------|---------|---------|
| Local Mosquitto (Docker) | 2 ms | 2 ms | 124 ms |
| Public `broker.hivemq.com` (2 runs) | 160 and 178 ms | 148 and 153 ms | 6.3 and 6.6 s |

The local broker is about 80 times faster. The public broker adds the internet round trip (about 150 ms here) and showed one slow message of 6 s or more in each run. The cause was not investigated. The test adds a few readings with temperature 33.3 to `sensor-001`.

## MQTT login

The local Mosquitto requires a login (`allow_anonymous false`). On start, the broker builds its password file from `MQTT_USERNAME` and `MQTT_PASSWORD` in `.env`, so no password is stored in the repo. The backend, simulator and broker healthcheck all use the same two values. Defaults in `.env.example` are `iot` / `change-me`: change the password in `.env` before running anywhere shared.

After changing the credentials, recreate everything that reads `.env`: `docker compose up -d --force-recreate && make sim`.

For a public broker (`broker.hivemq.com` and the like, anonymous) clear both values. For a managed broker with TLS:

```
MQTT_HOST=your-broker-host
MQTT_PORT=8883
MQTT_USERNAME=youruser
MQTT_PASSWORD=yourpass
MQTT_TLS=true
```

Check a login from the terminal: `mosquitto_sub -h localhost -u iot -P change-me -t '#' -v`. Add `TLS` before exposing the broker beyond your machine.

## Settings you may want to change

All settings are in `.env`.

| Variable | Default | Meaning |
|----------|---------|---------|
| `TOPIC_NAMESPACE` | `manav-7f3a91` | Your private topic prefix (change it) |
| `MQTT_HOST`, `MQTT_PORT` | `mosquitto`, `1883` | Broker address. A public broker such as `broker.hivemq.com` also works |
| `SIM_DEVICE_COUNT` | `5` | Number of devices (maximum 5) |
| `SIM_INTERVAL` | `5s` | How often each device publishes |
| `SIM_SEED` | empty | Set a number for repeatable data |
| `SIM_BBOX_*` | India | Area where devices are placed |
| `RETENTION_DAYS` | `30` | How long raw data is kept |

Run `cat .env.example` for the full list.

## Message format

Topic: `iot-assessment/<namespace>/devices/<device_id>/telemetry` (QoS 1, not retained)

```json
{
  "device_id": "sensor-001",
  "timestamp": "2026-12-05T10:15:30Z",
  "temperature_c": 24.6,
  "humidity_pct": 58.2,
  "location": { "latitude": 19.076, "longitude": 72.8777 }
}
```

## How the database works

Migrations in `backend/migrations` create:

- `devices`: one row per device with its latest reading.
- `telemetry`: every reading, stored as a TimescaleDB time-series table. Duplicate messages are ignored.
- `telemetry_1m`: per-minute averages, for longer time ranges.

Old data is compressed after 1 day and deleted after `RETENTION_DAYS`.

The 1-hour history query uses an index and reads a single chunk (0.14 ms on 2 days of data from 5 devices):

```
 Custom Scan (ChunkAppend) on telemetry (actual rows=720.00 loops=1)
   ->  Index Scan using "7_telemetry_device_id_time_key" on _hyper_1_7_chunk
         Index Cond: ((device_id = 'sensor-001') AND ("time" >= (now() - '01:00:00'::interval)))
 Execution Time: 0.140 ms
```

## Project layout

```
simulator/   fake devices (Go)
backend/     MQTT ingest, database, SSE and REST API (Go)
frontend/    React app (map, bubbles, drawer chart)
mosquitto/   broker config
docs/        frozen message contract
PLAN.md      design decisions and phase checklist
```

## Known limitations

- The local broker uses a password but no TLS. Do not expose port 1883 to the internet.
- Readings published while the backend is down are not replayed.
- `staticcheck` and frontend unit tests are not set up yet.
- The public OpenStreetMap tile server is for demos only.

How AI was used and checked: [`docs/AI_NOTES.md`](docs/AI_NOTES.md).
