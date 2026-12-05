# IoT Telemetry Monitor

Fake sensors send temperature and humidity over MQTT. A Go backend stores the data in a database and pushes it live to a React map.

```
Simulator (5 devices) ──MQTT──► Mosquitto ──► Backend ──► TimescaleDB
                                                 │
                                                 └──► React map (live bubbles + 1-hour chart)
```

**Progress:** broker, database and simulator work today. The backend and frontend are not built yet (see [`PLAN.md`](PLAN.md)), so this guide only covers what you can run now.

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

**1. Start the broker and database**

```bash
docker compose up -d mosquitto timescaledb
docker compose ps          # wait until both say "healthy"
```

**2. Start the simulator**

```bash
docker compose -f docker-compose.simulator.yml up --build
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
backend/     migrations and database code (Go)
frontend/    React app (not built yet)
mosquitto/   broker config
docs/        frozen message contract
PLAN.md      design decisions and phase checklist
```

## Known limitations

- The broker allows anonymous access. Use it for local development only.
- Still to come: backend API, frontend, full-stack compose, latency numbers and AI-usage notes.
