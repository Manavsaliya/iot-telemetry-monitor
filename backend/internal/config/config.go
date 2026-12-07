package config

import (
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// All app settings, filled from environment variables.
type Config struct {
	// MQTT broker connection.
	MQTTHost, MQTTUsername, MQTTPassword string
	MQTTPort                             int
	MQTTTLS                              bool
	// Topic prefix that separates this deployment's data.
	Namespace string

	// Database connection and how many days of data to keep.
	DBDSN         string
	RetentionDays int

	// Web server port, allowed browser origins, log level.
	HTTPPort    string
	CORSOrigins string
	LogLevel    slog.Level

	// DB writer tuning and max allowed timestamp drift.
	BatchSize     int
	FlushInterval time.Duration
	MaxSkew       time.Duration
}

// Load reads env vars and reports every problem at once so boot fails fast.
func Load() (Config, error) {
	// Collect all config errors and report them together.
	var errs []string
	// Helpers: read an env var as text / number / duration, with a default.
	str := func(k, d string) string {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
		return d
	}
	integer := func(k string, d int) int {
		v := str(k, "")
		if v == "" {
			return d
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: not an integer: %q", k, v))
			return d
		}
		return n
	}
	dur := func(k string, d time.Duration) time.Duration {
		v := str(k, "")
		if v == "" {
			return d
		}
		x, err := time.ParseDuration(v)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: not a duration: %q", k, v))
			return d
		}
		return x
	}

	// Load every setting with sensible defaults.
	c := Config{
		MQTTHost:      str("MQTT_HOST", "localhost"),
		MQTTPort:      integer("MQTT_PORT", 1883),
		MQTTUsername:  os.Getenv("MQTT_USERNAME"),
		MQTTPassword:  os.Getenv("MQTT_PASSWORD"),
		MQTTTLS:       str("MQTT_TLS", "false") == "true",
		Namespace:     str("TOPIC_NAMESPACE", ""),
		RetentionDays: integer("RETENTION_DAYS", 30),
		HTTPPort:      str("HTTP_PORT", "8080"),
		CORSOrigins:   str("CORS_ORIGINS", "*"),
		BatchSize:     integer("WRITER_BATCH_SIZE", 100),
		FlushInterval: dur("WRITER_FLUSH_INTERVAL", 500*time.Millisecond),
		MaxSkew:       dur("MAX_TIMESTAMP_SKEW", 24*time.Hour),
	}
	// Validate values; a bad config stops startup immediately.
	if c.Namespace == "" || strings.ContainsAny(c.Namespace, "/+#") {
		errs = append(errs, "TOPIC_NAMESPACE: required and must not contain / + #")
	}
	if c.MQTTPort < 1 || c.MQTTPort > 65535 {
		errs = append(errs, "MQTT_PORT out of range")
	}
	if c.BatchSize < 1 {
		errs = append(errs, "WRITER_BATCH_SIZE must be >= 1")
	}
	if err := c.LogLevel.UnmarshalText([]byte(str("LOG_LEVEL", "info"))); err != nil {
		errs = append(errs, "LOG_LEVEL: "+err.Error())
	}

	// Use a full DB URL if given, otherwise build one from DB_* variables.
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		c.DBDSN = dsn
	} else {
		u := url.URL{
			Scheme:   "postgres",
			User:     url.UserPassword(str("DB_USER", "iot"), os.Getenv("DB_PASSWORD")),
			Host:     fmt.Sprintf("%s:%s", str("DB_HOST", "localhost"), str("DB_PORT", "5432")),
			Path:     str("DB_NAME", "iot"),
			RawQuery: "sslmode=" + str("DB_SSLMODE", "disable"),
		}
		c.DBDSN = u.String()
	}
	if len(errs) > 0 {
		return c, fmt.Errorf("invalid config: %s", strings.Join(errs, "; "))
	}
	return c, nil
}

// MQTT topic to subscribe to; + matches any device id.
func (c Config) TopicFilter() string {
	return "iot-assessment/" + c.Namespace + "/devices/+/telemetry"
}
