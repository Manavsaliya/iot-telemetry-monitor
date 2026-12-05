package store

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestLatestPerDevice(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rs := []Reading{
		{DeviceID: "a", Time: t0.Add(5 * time.Second), Temperature: 2},
		{DeviceID: "a", Time: t0, Temperature: 1},
		{DeviceID: "b", Time: t0, Temperature: 3},
	}
	got := latestPerDevice(rs)
	if len(got) != 2 || got[0].Temperature != 2 || got[1].DeviceID != "b" {
		t.Fatalf("unexpected: %+v", got)
	}
}

func testStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	s, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if _, err := s.pool.Exec(ctx, "TRUNCATE telemetry, devices CASCADE"); err != nil {
		// first run: schema not there yet
		t.Log("truncate skipped:", err)
	}
	if err := Migrate(ctx, s.pool, 30); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, "TRUNCATE telemetry, devices CASCADE"); err != nil {
		t.Fatal(err)
	}
	return s
}

func rd(id string, t time.Time, temp float32) Reading {
	return Reading{Time: t, DeviceID: id, Temperature: temp, Humidity: 50, Latitude: 19, Longitude: 72}
}

func TestMigrateIdempotent(t *testing.T) {
	s := testStore(t)
	if err := Migrate(context.Background(), s.pool, 7); err != nil {
		t.Fatal(err)
	}
}

func TestWriteBatchIdempotentAndOutOfOrder(t *testing.T) {
	s := testStore(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	batch := []Reading{rd("d1", now, 20), rd("d1", now.Add(-10*time.Second), 10)}
	for i := 0; i < 2; i++ { // second pass = QoS1 redelivery
		if err := s.WriteBatch(ctx, batch); err != nil {
			t.Fatal(err)
		}
	}
	// A late reading older than last_seen must not move the snapshot back.
	if err := s.WriteBatch(ctx, []Reading{rd("d1", now.Add(-60*time.Second), 5)}); err != nil {
		t.Fatal(err)
	}

	pts, err := s.Telemetry(ctx, "d1", now.Add(-time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(pts) != 3 || pts[0].Temperature != 5 || pts[2].Temperature != 20 {
		t.Fatalf("points: %+v", pts)
	}
	d, err := s.Device(ctx, "d1")
	if err != nil || d == nil {
		t.Fatal(d, err)
	}
	if *d.Temperature != 20 || !d.LastSeen.Equal(now) || !d.FirstSeen.Equal(now.Add(-60*time.Second)) {
		t.Fatalf("device: %+v", d)
	}
	if missing, _ := s.Device(ctx, "nope"); missing != nil {
		t.Fatal("expected nil")
	}
}

func TestRunWriterFlushesOnClose(t *testing.T) {
	s := testStore(t)
	in := make(chan Reading, 10)
	done := make(chan struct{})
	go func() { s.RunWriter(context.Background(), in, WriterConfig{BatchSize: 100, FlushInterval: time.Hour}); close(done) }()
	now := time.Now().UTC()
	in <- rd("d2", now, 21)
	in <- rd("d3", now, 22)
	close(in)
	<-done
	ds, err := s.Devices(context.Background())
	if err != nil || len(ds) != 2 {
		t.Fatal(ds, err)
	}
}
