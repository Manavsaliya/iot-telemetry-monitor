# Frozen contracts

## Topic
`iot-assessment/${TOPIC_NAMESPACE}/devices/${DEVICE_ID}/telemetry`

Backend subscribes to `iot-assessment/${TOPIC_NAMESPACE}/devices/+/telemetry`.
QoS 1, not retained.

## Payload (JSON)
```json
{
  "device_id": "sensor-001",
  "timestamp": "2026-12-05T10:15:30Z",
  "temperature_c": 24.6,
  "humidity_pct": 58.2,
  "location": { "latitude": 19.076, "longitude": 72.8777 }
}
```
- `timestamp`: RFC3339 UTC.
- `device_id` must equal the topic's device segment.
- Ranges: lat ±90, lon ±180, temperature −50..100 °C, humidity 0..100 %.
