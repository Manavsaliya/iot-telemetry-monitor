package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/manav/iot-telemetry-monitor/backend/internal/hub"
	"github.com/manav/iot-telemetry-monitor/backend/internal/store"
)

// Limits: default 1h window, max 7 days, max 50k points, 15s heartbeat.
const (
	defaultWindow = time.Hour
	maxWindow     = 7 * 24 * time.Hour
	maxPoints     = 50000
	heartbeat     = 15 * time.Second
)

// Everything the API needs, passed in from main.
type Deps struct {
	Store         *store.Store
	Hub           *hub.Hub
	MQTTConnected func() bool
	CORSOrigins   string
	// Done closes when shutdown starts so SSE handlers return promptly.
	Done <-chan struct{}
}

type server struct{ Deps }

// Registers all routes (method + path).
func Handler(d Deps) http.Handler {
	s := &server{d}
	mux := http.NewServeMux()
	// Liveness: the process is up.
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	// Readiness: DB and MQTT are both connected.
	mux.HandleFunc("GET /readyz", s.readyz)
	// Device list, one device, its history, and the live stream.
	mux.HandleFunc("GET /api/devices", s.devices)
	mux.HandleFunc("GET /api/devices/{id}", s.device)
	mux.HandleFunc("GET /api/devices/{id}/telemetry", s.telemetry)
	mux.HandleFunc("GET /api/stream", s.stream)
	return s.middleware(mux)
}

// Runs on every request: request id, CORS headers, access log.
func (s *server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Reuse the caller's request id or generate a short random one.
		id := r.Header.Get("X-Request-ID")
		if id == "" || len(id) > 64 {
			b := make([]byte, 6)
			rand.Read(b)
			id = hex.EncodeToString(b)
		}
		w.Header().Set("X-Request-ID", id)
		// CORS: lets the browser frontend call this API.
		w.Header().Set("Access-Control-Allow-Origin", s.CORSOrigins)
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Last-Event-ID, Content-Type")
		w.Header().Set("Access-Control-Expose-Headers", "X-Request-ID")
		// Browser preflight request: answer immediately.
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// Wrap the writer to capture the status code for logging.
		sw := &statusWriter{ResponseWriter: w, status: 200}
		start := time.Now()
		next.ServeHTTP(sw, r)
		if r.URL.Path != "/healthz" {
			slog.Info("http", "id", id, "method", r.Method, "path", r.URL.Path, "status", sw.status, "dur", time.Since(start).Round(time.Millisecond))
		}
	})
}

// Remembers the HTTP status code that was sent.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(c int)           { w.status = c; w.ResponseWriter.WriteHeader(c) }
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Helper: send a JSON response.
func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// Helper: send {"error": "..."}.
func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// Returns 200 only if DB and MQTT are healthy, otherwise 503.
func (s *server) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	dbErr := s.Store.Ping(ctx)
	mqttOK := s.MQTTConnected()
	code := http.StatusOK
	if dbErr != nil || !mqttOK {
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, map[string]any{"db": dbErr == nil, "mqtt": mqttOK})
}

// GET /api/devices: list all devices.
func (s *server) devices(w http.ResponseWriter, r *http.Request) {
	ds, err := s.Store.Devices(r.Context())
	if err != nil {
		slog.Error("list devices", "err", err)
		writeErr(w, 500, "internal error")
		return
	}
	writeJSON(w, 200, ds)
}

// GET /api/devices/{id}: one device, 404 if unknown.
func (s *server) device(w http.ResponseWriter, r *http.Request) {
	d, err := s.Store.Device(r.Context(), r.PathValue("id"))
	if err != nil {
		slog.Error("get device", "err", err)
		writeErr(w, 500, "internal error")
		return
	}
	if d == nil {
		writeErr(w, 404, "device not found")
		return
	}
	writeJSON(w, 200, d)
}

// GET /api/devices/{id}/telemetry: history for charts.
func (s *server) telemetry(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	q := r.URL.Query()
	now := time.Now().UTC()
	// Time range from ?window=, or ?from= and ?to=.
	from, to, err := parseRange(q.Get("window"), q.Get("from"), q.Get("to"), now)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	// Optional averaging bucket (e.g. 5m) to reduce the number of points.
	var bucket time.Duration
	if b := q.Get("bucket"); b != "" {
		bucket, err = time.ParseDuration(b)
		if err != nil || bucket < time.Second || bucket > 24*time.Hour {
			writeErr(w, 400, "bucket must be a duration between 1s and 24h")
			return
		}
	} else if to.Sub(from) > 6*time.Hour {
		// Raw points over long ranges would exceed maxPoints.
		bucket = to.Sub(from) / 1000
	}

	// Return 404 if the device doesn't exist.
	d, err := s.Store.Device(r.Context(), id)
	if err != nil {
		slog.Error("get device", "err", err)
		writeErr(w, 500, "internal error")
		return
	}
	if d == nil {
		writeErr(w, 404, "device not found")
		return
	}
	// Averaged points if bucketed, raw points otherwise.
	var pts []store.Point
	if bucket > 0 {
		pts, err = s.Store.TelemetryBucketed(r.Context(), id, from, to, bucket)
	} else {
		pts, err = s.Store.Telemetry(r.Context(), id, from, to)
	}
	if err != nil {
		slog.Error("telemetry query", "err", err)
		writeErr(w, 500, "internal error")
		return
	}
	// Safety cap on response size.
	if len(pts) > maxPoints {
		pts = pts[len(pts)-maxPoints:]
	}
	writeJSON(w, 200, map[string]any{"device_id": id, "from": from, "to": to, "points": pts})
}

// Works out the from/to times and enforces the 7-day maximum.
func parseRange(window, fromS, toS string, now time.Time) (from, to time.Time, err error) {
	to = now
	if toS != "" {
		if to, err = time.Parse(time.RFC3339, toS); err != nil {
			return from, to, fmt.Errorf("to: %v", err)
		}
	}
	if fromS != "" {
		if from, err = time.Parse(time.RFC3339, fromS); err != nil {
			return from, to, fmt.Errorf("from: %v", err)
		}
	} else {
		w := defaultWindow
		if window != "" {
			if w, err = time.ParseDuration(window); err != nil || w <= 0 {
				return from, to, fmt.Errorf("window must be a positive duration like 1h or 30m")
			}
		}
		from = to.Add(-w)
	}
	if !from.Before(to) {
		return from, to, fmt.Errorf("from must be before to")
	}
	if to.Sub(from) > maxWindow {
		return from, to, fmt.Errorf("range exceeds maximum of %s", maxWindow)
	}
	return from.UTC(), to.UTC(), nil
}

// GET /api/stream: live updates using Server-Sent Events (SSE).
func (s *server) stream(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	// Subscribe this browser to the hub.
	c := s.Hub.Register()
	if c == nil {
		writeErr(w, 503, "shutting down")
		return
	}
	defer s.Hub.Unregister(c)

	// SSE headers: keep the connection open, no caching or buffering.
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)

	// Snapshot first: a (re)connecting client, with or without Last-Event-ID,
	// gets the current device state and then only live events.
	if ds, err := s.Store.Devices(r.Context()); err == nil {
		b, _ := json.Marshal(ds)
		writeEvent(w, hub.Event{Name: "snapshot", Data: b})
	}
	if rc.Flush() != nil {
		return
	}

	// Heartbeat keeps the connection alive through proxies.
	tick := time.NewTicker(heartbeat)
	defer tick.Stop()
	// Forward live events until the browser leaves or the server stops.
	for {
		select {
		case e, ok := <-c.C:
			if !ok {
				return
			}
			writeEvent(w, e)
		case <-tick.C:
			fmt.Fprint(w, ": hb\n\n")
		case <-r.Context().Done():
			return
		case <-s.Done:
			return
		}
		if rc.Flush() != nil {
			return
		}
	}
}

// Formats one SSE message.
func writeEvent(w http.ResponseWriter, e hub.Event) {
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Name, strings.ReplaceAll(string(e.Data), "\n", ""))
}
