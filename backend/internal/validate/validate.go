package validate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/manav/iot-telemetry-monitor/backend/internal/store"
)

// Reject oversized messages (4 KB).
const MaxPayloadBytes = 4096

// Raw message shape. Pointers let us detect missing fields (nil = missing).
type payload struct {
	DeviceID    *string  `json:"device_id"`
	Timestamp   *string  `json:"timestamp"`
	Temperature *float64 `json:"temperature_c"`
	Humidity    *float64 `json:"humidity_pct"`
	Location    *struct {
		Latitude  *float64 `json:"latitude"`
		Longitude *float64 `json:"longitude"`
	} `json:"location"`
}

// DeviceFromTopic extracts the device segment of .../devices/{id}/telemetry.
func DeviceFromTopic(topic string) (string, bool) {
	p := strings.Split(topic, "/")
	if len(p) < 3 || p[len(p)-1] != "telemetry" || p[len(p)-3] != "devices" || p[len(p)-2] == "" {
		return "", false
	}
	return p[len(p)-2], true
}

// Parse validates a raw MQTT payload against docs/CONTRACTS.md. maxSkew
// bounds how far the timestamp may be from now (0 disables the check).
func Parse(topic string, raw []byte, now time.Time, maxSkew time.Duration) (store.Reading, error) {
	var zero store.Reading
	// 1. Size check.
	if len(raw) == 0 || len(raw) > MaxPayloadBytes {
		return zero, fmt.Errorf("payload size %d out of bounds", len(raw))
	}
	// 2. Topic must look like .../devices/<id>/telemetry.
	topicID, ok := DeviceFromTopic(topic)
	if !ok {
		return zero, errors.New("unexpected topic shape")
	}
	// 3. Decode the JSON.
	var p payload
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&p); err != nil {
		return zero, fmt.Errorf("bad json: %w", err)
	}
	// 4. Every field is required.
	if p.DeviceID == nil || p.Timestamp == nil || p.Temperature == nil || p.Humidity == nil ||
		p.Location == nil || p.Location.Latitude == nil || p.Location.Longitude == nil {
		return zero, errors.New("missing required field")
	}
	// 5. device_id in the body must match the topic (prevents spoofing).
	if *p.DeviceID != topicID {
		return zero, fmt.Errorf("device_id %q does not match topic %q", *p.DeviceID, topicID)
	}
	// 6. Timestamp must be valid RFC3339.
	ts, err := time.Parse(time.RFC3339, *p.Timestamp)
	if err != nil {
		return zero, fmt.Errorf("bad timestamp: %w", err)
	}
	// 7. Timestamp must be close to now (rejects stale or future data).
	if maxSkew > 0 {
		if d := ts.Sub(now); d > maxSkew || d < -maxSkew {
			return zero, fmt.Errorf("timestamp skew %s exceeds %s", d, maxSkew)
		}
	}
	// 8. Reject NaN / infinity.
	t, h, lat, lon := *p.Temperature, *p.Humidity, *p.Location.Latitude, *p.Location.Longitude
	for _, v := range []float64{t, h, lat, lon} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return zero, errors.New("non-finite number")
		}
	}
	// 9. Value ranges (lat, lon, temperature, humidity).
	switch {
	case lat < -90 || lat > 90:
		return zero, fmt.Errorf("latitude %v out of range", lat)
	case lon < -180 || lon > 180:
		return zero, fmt.Errorf("longitude %v out of range", lon)
	case t < -50 || t > 100:
		return zero, fmt.Errorf("temperature_c %v out of range", t)
	case h < 0 || h > 100:
		return zero, fmt.Errorf("humidity_pct %v out of range", h)
	}
	// All good: return a clean reading (time converted to UTC).
	return store.Reading{
		Time: ts.UTC(), DeviceID: topicID,
		Temperature: float32(t), Humidity: float32(h), Latitude: lat, Longitude: lon,
	}, nil
}
