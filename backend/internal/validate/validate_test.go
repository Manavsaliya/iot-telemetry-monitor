package validate

import (
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

const topic = "iot-assessment/ns/devices/sensor-001/telemetry"

func body(over map[string]string) []byte {
	f := map[string]string{
		"id": `"sensor-001"`, "ts": `"2026-12-05T10:00:00Z"`, "t": "24.6", "h": "58.2", "lat": "19.07", "lon": "72.87",
	}
	for k, v := range over {
		f[k] = v
	}
	return []byte(`{"device_id":` + f["id"] + `,"timestamp":` + f["ts"] + `,"temperature_c":` + f["t"] +
		`,"humidity_pct":` + f["h"] + `,"location":{"latitude":` + f["lat"] + `,"longitude":` + f["lon"] + `}}`)
}

func TestParse(t *testing.T) {
	tests := []struct {
		name    string
		topic   string
		raw     []byte
		wantErr string
	}{
		{"valid", topic, body(nil), ""},
		{"boundary values", topic, body(map[string]string{"t": "-50", "h": "100", "lat": "-90", "lon": "180"}), ""},
		{"id mismatch", topic, body(map[string]string{"id": `"other"`}), "does not match"},
		{"bad topic", "a/b", body(nil), "topic"},
		{"empty id segment", "iot-assessment/ns/devices//telemetry", body(nil), "topic"},
		{"not json", topic, []byte("nope"), "bad json"},
		{"empty", topic, nil, "size"},
		{"oversize", topic, []byte(strings.Repeat("x", MaxPayloadBytes+1)), "size"},
		{"missing humidity", topic, []byte(`{"device_id":"sensor-001","timestamp":"2026-12-05T10:00:00Z","temperature_c":1,"location":{"latitude":1,"longitude":1}}`), "missing"},
		{"missing location", topic, []byte(`{"device_id":"sensor-001","timestamp":"2026-12-05T10:00:00Z","temperature_c":1,"humidity_pct":1}`), "missing"},
		{"bad timestamp", topic, body(map[string]string{"ts": `"yesterday"`}), "timestamp"},
		{"future skew", topic, body(map[string]string{"ts": `"2027-01-01T00:00:00Z"`}), "skew"},
		{"stale skew", topic, body(map[string]string{"ts": `"2026-01-01T00:00:00Z"`}), "skew"},
		{"lat high", topic, body(map[string]string{"lat": "90.1"}), "latitude"},
		{"lon low", topic, body(map[string]string{"lon": "-180.1"}), "longitude"},
		{"temp high", topic, body(map[string]string{"t": "100.1"}), "temperature"},
		{"temp low", topic, body(map[string]string{"t": "-50.1"}), "temperature"},
		{"humidity high", topic, body(map[string]string{"h": "100.5"}), "humidity"},
		{"humidity neg", topic, body(map[string]string{"h": "-1"}), "humidity"},
		{"string number", topic, body(map[string]string{"t": `"hot"`}), "bad json"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r, err := Parse(tc.topic, tc.raw, now, 24*time.Hour)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if r.DeviceID != "sensor-001" || !r.Time.Equal(time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)) {
					t.Fatalf("bad reading: %+v", r)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestSkewDisabled(t *testing.T) {
	if _, err := Parse(topic, body(map[string]string{"ts": `"2020-01-01T00:00:00Z"`}), now, 0); err != nil {
		t.Fatal(err)
	}
}
