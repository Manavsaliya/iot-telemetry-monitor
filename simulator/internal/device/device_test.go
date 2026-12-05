package device

import (
	"encoding/json"
	"math/rand"
	"testing"
	"time"

	"github.com/manav/iot-telemetry-monitor/simulator/internal/config"
)

func testCfg(n int) config.Config {
	return config.Config{
		DeviceCount: n, DevicePrefix: "sensor",
		MinLat: 8, MaxLat: 35, MinLon: 68, MaxLon: 97,
	}
}

func TestFleetWithinBBoxAndUniqueIDs(t *testing.T) {
	cfg := testCfg(5)
	fleet, err := NewFleet(cfg, rand.New(rand.NewSource(7)))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, d := range fleet {
		if seen[d.ID] {
			t.Fatalf("duplicate id %s", d.ID)
		}
		seen[d.ID] = true
		if d.Lat < cfg.MinLat || d.Lat > cfg.MaxLat || d.Lon < cfg.MinLon || d.Lon > cfg.MaxLon {
			t.Fatalf("%s outside bbox: %v,%v", d.ID, d.Lat, d.Lon)
		}
	}
	if len(fleet) != 5 || fleet[0].ID != "sensor-001" {
		t.Fatalf("unexpected fleet: %d %s", len(fleet), fleet[0].ID)
	}
}

func TestSeedReproducible(t *testing.T) {
	a, _ := NewFleet(testCfg(3), rand.New(rand.NewSource(42)))
	b, _ := NewFleet(testCfg(3), rand.New(rand.NewSource(42)))
	for i := range a {
		if a[i].Lat != b[i].Lat || a[i].Lon != b[i].Lon {
			t.Fatal("same seed produced different locations")
		}
	}
}

func TestMinSeparation(t *testing.T) {
	cfg := testCfg(5)
	cfg.MinSeparation = 200
	fleet, err := NewFleet(cfg, rand.New(rand.NewSource(3)))
	if err != nil {
		t.Fatal(err)
	}
	for i := range fleet {
		for j := i + 1; j < len(fleet); j++ {
			if haversineKm(fleet[i].Lat, fleet[i].Lon, fleet[j].Lat, fleet[j].Lon) < 200 {
				t.Fatalf("%s and %s too close", fleet[i].ID, fleet[j].ID)
			}
		}
	}
}

func TestPayloadSchema(t *testing.T) {
	fleet, _ := NewFleet(testCfg(1), rand.New(rand.NewSource(1)))
	b, _ := json.Marshal(fleet[0].Next(time.Date(2026, 12, 5, 10, 15, 30, 0, time.UTC)))
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"device_id", "timestamp", "temperature_c", "humidity_pct", "location"} {
		if _, ok := m[k]; !ok {
			t.Fatalf("missing %s", k)
		}
	}
	if m["timestamp"] != "2026-12-05T10:15:30Z" {
		t.Fatalf("bad timestamp %v", m["timestamp"])
	}
	loc := m["location"].(map[string]any)
	if _, ok := loc["latitude"]; !ok {
		t.Fatal("missing latitude")
	}
	if _, ok := loc["longitude"]; !ok {
		t.Fatal("missing longitude")
	}
}
