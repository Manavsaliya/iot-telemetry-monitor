package config

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

// Optional per-device custom location / base temperature (SIM_DEVICES_JSON).
type DeviceOverride struct {
	ID       string   `json:"id"`
	Lat      *float64 `json:"lat"`
	Lon      *float64 `json:"lon"`
	BaseTemp *float64 `json:"base_temp"`
}

// All simulator settings, filled from environment variables.
type Config struct {
	MQTTHost     string
	MQTTPort     int
	MQTTUsername string
	MQTTPassword string
	MQTTTLS      bool
	Namespace    string

	// Simulation: device count, publish interval, area (bbox), minimum spacing.
	DeviceCount   int
	MaxDevices    int
	DevicePrefix  string
	Interval      time.Duration
	Seed          int64
	SeedSet       bool
	MinLat        float64
	MaxLat        float64
	MinLon        float64
	MaxLon        float64
	MinSeparation float64
	Overrides     []DeviceOverride
	LogLevel      slog.Level

	// Clamped is set when DeviceCount was reduced to MaxDevices.
	Clamped bool
}

// Reads env vars with defaults; collects all errors and reports them together.
func Load() (Config, error) {
	var errs []string
	// Helpers: read an env var as text / number.
	str := func(k, d string) string {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
		return d
	}
	num := func(k string, d float64) float64 {
		v := str(k, "")
		if v == "" {
			return d
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", k, err))
			return d
		}
		return f
	}

	// Defaults: 5 devices spread over a bounding box covering India.
	c := Config{
		MQTTHost:      str("MQTT_HOST", "localhost"),
		MQTTPort:      int(num("MQTT_PORT", 1883)),
		MQTTUsername:  str("MQTT_USERNAME", ""),
		MQTTPassword:  os.Getenv("MQTT_PASSWORD"),
		MQTTTLS:       str("MQTT_TLS", "false") == "true",
		Namespace:     str("TOPIC_NAMESPACE", ""),
		DeviceCount:   int(num("SIM_DEVICE_COUNT", 5)),
		MaxDevices:    int(num("SIM_MAX_DEVICES", 5)),
		DevicePrefix:  str("SIM_DEVICE_PREFIX", "sensor"),
		MinLat:        num("SIM_BBOX_MIN_LAT", 8),
		MaxLat:        num("SIM_BBOX_MAX_LAT", 35),
		MinLon:        num("SIM_BBOX_MIN_LON", 68),
		MaxLon:        num("SIM_BBOX_MAX_LON", 97),
		MinSeparation: num("SIM_MIN_SEPARATION_KM", 0),
	}

	// How often each device publishes (default 5s).
	iv, err := time.ParseDuration(str("SIM_INTERVAL", "5s"))
	if err != nil || iv <= 0 {
		errs = append(errs, "SIM_INTERVAL must be a positive duration")
	}
	c.Interval = iv

	// Optional fixed seed for repeatable data.
	if s := str("SIM_SEED", ""); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			errs = append(errs, "SIM_SEED: "+err.Error())
		}
		c.Seed, c.SeedSet = n, err == nil
	}

	if err := c.LogLevel.UnmarshalText([]byte(str("SIM_LOG_LEVEL", "info"))); err != nil {
		errs = append(errs, "SIM_LOG_LEVEL: "+err.Error())
	}

	// Optional per-device overrides given as JSON.
	if j := str("SIM_DEVICES_JSON", ""); j != "" {
		if err := json.Unmarshal([]byte(j), &c.Overrides); err != nil {
			errs = append(errs, "SIM_DEVICES_JSON: "+err.Error())
		}
	}

	// Validation: bad values stop startup.
	if c.Namespace == "" {
		errs = append(errs, "TOPIC_NAMESPACE is required")
	}
	if strings.ContainsAny(c.Namespace, "/+#") {
		errs = append(errs, "TOPIC_NAMESPACE must not contain / + #")
	}
	if c.DeviceCount < 1 {
		errs = append(errs, "SIM_DEVICE_COUNT must be >= 1")
	}
	if c.MaxDevices < 1 {
		errs = append(errs, "SIM_MAX_DEVICES must be >= 1")
	}
	if c.MinLat >= c.MaxLat || c.MinLon >= c.MaxLon ||
		c.MinLat < -90 || c.MaxLat > 90 || c.MinLon < -180 || c.MaxLon > 180 {
		errs = append(errs, "invalid SIM_BBOX_* bounds")
	}

	// Safety cap on the number of devices.
	if c.DeviceCount > c.MaxDevices {
		c.DeviceCount, c.Clamped = c.MaxDevices, true
	}

	if len(errs) > 0 {
		return c, fmt.Errorf("invalid config: %s", strings.Join(errs, "; "))
	}
	return c, nil
}
