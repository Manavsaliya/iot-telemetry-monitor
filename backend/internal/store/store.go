package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Reading is one validated telemetry sample.
type Reading struct {
	Time        time.Time
	DeviceID    string
	Temperature float32
	Humidity    float32
	Latitude    float64
	Longitude   float64
}

// Latest known state of one device.
type Device struct {
	DeviceID    string    `json:"device_id"`
	Latitude    float64   `json:"latitude"`
	Longitude   float64   `json:"longitude"`
	FirstSeen   time.Time `json:"first_seen"`
	LastSeen    time.Time `json:"last_seen"`
	Temperature *float32  `json:"temperature_c"`
	Humidity    *float32  `json:"humidity_pct"`
}

// One chart point (time + values).
type Point struct {
	Time        time.Time `json:"time"`
	Temperature float32   `json:"temperature_c"`
	Humidity    float32   `json:"humidity_pct"`
}

// Wrapper around the Postgres connection pool.
type Store struct{ pool *pgxpool.Pool }

// Create a connection pool and check the DB answers.
func Open(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("pgxpool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}
	return &Store{pool: pool}, nil
}

func (s *Store) Pool() *pgxpool.Pool            { return s.pool }
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }
func (s *Store) Close()                         { s.pool.Close() }

// WriteBatch persists rs atomically. Replays are no-ops (QoS 1 redelivery),
// and the devices snapshot only advances for readings at or after last_seen.
func (s *Store) WriteBatch(ctx context.Context, rs []Reading) error {
	if len(rs) == 0 {
		return nil
	}
	// Build column arrays so each query inserts the whole batch at once.
	latest := latestPerDevice(rs)

	var (
		dID, tID     []string
		dLat, dLon   []float64
		dSeen, tTime []time.Time
		dTemp, dHum  []float32
		tTemp, tHum  []float32
		tLat, tLon   []float64
	)
	for _, r := range latest {
		dID = append(dID, r.DeviceID)
		dLat = append(dLat, r.Latitude)
		dLon = append(dLon, r.Longitude)
		dSeen = append(dSeen, r.Time)
		dTemp = append(dTemp, r.Temperature)
		dHum = append(dHum, r.Humidity)
	}
	// first_seen must reflect the oldest reading even if it arrives late.
	oldest := oldestPerDevice(rs)
	dFirst := make([]time.Time, len(dID))
	for i, id := range dID {
		dFirst[i] = oldest[id]
	}
	for _, r := range rs {
		tID = append(tID, r.DeviceID)
		tTime = append(tTime, r.Time)
		tTemp = append(tTemp, r.Temperature)
		tHum = append(tHum, r.Humidity)
		tLat = append(tLat, r.Latitude)
		tLon = append(tLon, r.Longitude)
	}

	// One transaction: both writes succeed together or neither does.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))

	// Update each device's latest state.
	if _, err := tx.Exec(ctx, upsertDevices, dID, dLat, dLon, dFirst, dSeen, dTemp, dHum); err != nil {
		return fmt.Errorf("upsert devices: %w", err)
	}
	// Store the history rows.
	if _, err := tx.Exec(ctx, insertTelemetry, tTime, tID, tTemp, tHum, tLat, tLon); err != nil {
		return fmt.Errorf("insert telemetry: %w", err)
	}
	return tx.Commit(ctx)
}

// SQL: insert the device or update it; only newer readings overwrite its latest values.
const upsertDevices = `
INSERT INTO devices (device_id, latitude, longitude, first_seen, last_seen, last_temp_c, last_humidity_pct)
SELECT * FROM unnest($1::text[], $2::float8[], $3::float8[], $4::timestamptz[], $5::timestamptz[], $6::real[], $7::real[])
ON CONFLICT (device_id) DO UPDATE SET
  first_seen        = LEAST(devices.first_seen, EXCLUDED.first_seen),
  latitude          = CASE WHEN EXCLUDED.last_seen >= devices.last_seen THEN EXCLUDED.latitude ELSE devices.latitude END,
  longitude         = CASE WHEN EXCLUDED.last_seen >= devices.last_seen THEN EXCLUDED.longitude ELSE devices.longitude END,
  last_temp_c       = CASE WHEN EXCLUDED.last_seen >= devices.last_seen THEN EXCLUDED.last_temp_c ELSE devices.last_temp_c END,
  last_humidity_pct = CASE WHEN EXCLUDED.last_seen >= devices.last_seen THEN EXCLUDED.last_humidity_pct ELSE devices.last_humidity_pct END,
  last_seen         = GREATEST(devices.last_seen, EXCLUDED.last_seen)`

// SQL: bulk insert; duplicates are ignored (safe if MQTT resends).
const insertTelemetry = `
INSERT INTO telemetry (time, device_id, temperature_c, humidity_pct, latitude, longitude)
SELECT * FROM unnest($1::timestamptz[], $2::text[], $3::real[], $4::real[], $5::float8[], $6::float8[])
ON CONFLICT (device_id, time) DO NOTHING`

// Picks the newest reading per device in the batch.
func latestPerDevice(rs []Reading) []Reading {
	m := map[string]Reading{}
	order := []string{}
	for _, r := range rs {
		cur, ok := m[r.DeviceID]
		if !ok {
			order = append(order, r.DeviceID)
		}
		if !ok || !r.Time.Before(cur.Time) {
			m[r.DeviceID] = r
		}
	}
	out := make([]Reading, 0, len(order))
	for _, id := range order {
		out = append(out, m[id])
	}
	return out
}

// Picks the oldest timestamp per device in the batch.
func oldestPerDevice(rs []Reading) map[string]time.Time {
	m := map[string]time.Time{}
	for _, r := range rs {
		if t, ok := m[r.DeviceID]; !ok || r.Time.Before(t) {
			m[r.DeviceID] = r.Time
		}
	}
	return m
}

const deviceCols = `device_id, latitude, longitude, first_seen, last_seen, last_temp_c, last_humidity_pct`

// All devices, sorted by id.
func (s *Store) Devices(ctx context.Context) ([]Device, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+deviceCols+` FROM devices ORDER BY device_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Device{}
	for rows.Next() {
		var d Device
		if err := rows.Scan(&d.DeviceID, &d.Latitude, &d.Longitude, &d.FirstSeen, &d.LastSeen, &d.Temperature, &d.Humidity); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Device returns (nil, nil) when the id is unknown.
func (s *Store) Device(ctx context.Context, id string) (*Device, error) {
	ds, err := s.pool.Query(ctx, `SELECT `+deviceCols+` FROM devices WHERE device_id = $1`, id)
	if err != nil {
		return nil, err
	}
	defer ds.Close()
	if !ds.Next() {
		return nil, ds.Err()
	}
	var d Device
	if err := ds.Scan(&d.DeviceID, &d.Latitude, &d.Longitude, &d.FirstSeen, &d.LastSeen, &d.Temperature, &d.Humidity); err != nil {
		return nil, err
	}
	return &d, nil
}

// Telemetry returns points in [from, to] ascending by time.
func (s *Store) Telemetry(ctx context.Context, id string, from, to time.Time) ([]Point, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT time, temperature_c, humidity_pct FROM telemetry
		WHERE device_id = $1 AND time >= $2 AND time <= $3 ORDER BY time`, id, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Point{}
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p.Time, &p.Temperature, &p.Humidity); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// TelemetryBucketed averages points into fixed buckets; bucket must be > 0.
func (s *Store) TelemetryBucketed(ctx context.Context, id string, from, to time.Time, bucket time.Duration) ([]Point, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT time_bucket($4::interval, time) AS b, avg(temperature_c)::real, avg(humidity_pct)::real
		FROM telemetry WHERE device_id = $1 AND time >= $2 AND time <= $3
		GROUP BY b ORDER BY b`, id, from, to, bucket)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Point{}
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p.Time, &p.Temperature, &p.Humidity); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
