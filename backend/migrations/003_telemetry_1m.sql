-- +notx
CREATE MATERIALIZED VIEW telemetry_1m
WITH (timescaledb.continuous) AS
SELECT
  time_bucket(INTERVAL '1 minute', time) AS bucket,
  device_id,
  avg(temperature_c)  AS avg_temp_c,
  min(temperature_c)  AS min_temp_c,
  max(temperature_c)  AS max_temp_c,
  avg(humidity_pct)   AS avg_humidity_pct,
  min(humidity_pct)   AS min_humidity_pct,
  max(humidity_pct)   AS max_humidity_pct,
  count(*)            AS samples
FROM telemetry
GROUP BY bucket, device_id
WITH NO DATA;

SELECT add_continuous_aggregate_policy('telemetry_1m',
  start_offset      => INTERVAL '2 hours',
  end_offset        => INTERVAL '1 minute',
  schedule_interval => INTERVAL '1 minute');
