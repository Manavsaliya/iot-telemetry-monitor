\echo '== Row counts =='
SELECT 'devices' AS "table", count(*) AS rows FROM devices
UNION ALL
SELECT 'telemetry', count(*) FROM telemetry;

\echo '== Table sizes =='
SELECT 'devices' AS "table", pg_size_pretty(pg_total_relation_size('devices')) AS total_size
UNION ALL
SELECT 'telemetry (hypertable)', pg_size_pretty(hypertable_size('telemetry'));

\echo '== Database size =='
SELECT current_database() AS db, pg_size_pretty(pg_database_size(current_database())) AS total_size;
