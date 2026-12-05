CREATE EXTENSION IF NOT EXISTS timescaledb;

CREATE TABLE devices (
  device_id          TEXT PRIMARY KEY,
  latitude           DOUBLE PRECISION NOT NULL,
  longitude          DOUBLE PRECISION NOT NULL,
  first_seen         TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_seen          TIMESTAMPTZ NOT NULL,
  last_temp_c        REAL,
  last_humidity_pct  REAL
);

CREATE TABLE telemetry (
  time           TIMESTAMPTZ NOT NULL,
  device_id      TEXT NOT NULL REFERENCES devices(device_id),
  temperature_c  REAL NOT NULL,
  humidity_pct   REAL NOT NULL,
  latitude       DOUBLE PRECISION NOT NULL,
  longitude      DOUBLE PRECISION NOT NULL,
  UNIQUE (device_id, time)
);

SELECT create_hypertable('telemetry', 'time', chunk_time_interval => INTERVAL '1 day');

CREATE INDEX telemetry_device_time_idx ON telemetry (device_id, time DESC);
