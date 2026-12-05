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

const (
	defaultWindow = time.Hour
	maxWindow     = 7 * 24 * time.Hour
	maxPoints     = 50000
	heartbeat     = 15 * time.Second
)

type Deps struct {
	Store         *store.Store
	Hub           *hub.Hub
	MQTTConnected func() bool
	CORSOrigins   string
	// Done closes when shutdown starts so SSE handlers return promptly.
	Done <-chan struct{}
}

type server struct{ Deps }

func Handler(d Deps) http.Handler {
	s := &server{d}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /readyz", s.readyz)
	mux.HandleFunc("GET /api/devices", s.devices)
	mux.HandleFunc("GET /api/devices/{id}", s.device)
	mux.HandleFunc("GET /api/devices/{id}/telemetry", s.telemetry)
	mux.HandleFunc("GET /api/stream", s.stream)
	return s.middleware(mux)
}

func (s *server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" || len(id) > 64 {
			b := make([]byte, 6)
			rand.Read(b)
			id = hex.EncodeToString(b)
		}
		w.Header().Set("X-Request-ID", id)
		w.Header().Set("Access-Control-Allow-Origin", s.CORSOrigins)
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Last-Event-ID, Content-Type")
		w.Header().Set("Access-Control-Expose-Headers", "X-Request-ID")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		sw := &statusWriter{ResponseWriter: w, status: 200}
		start := time.Now()
		next.ServeHTTP(sw, r)
		if r.URL.Path != "/healthz" {
			slog.Info("http", "id", id, "method", r.Method, "path", r.URL.Path, "status", sw.status, "dur", time.Since(start).Round(time.Millisecond))
		}
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(c int)           { w.status = c; w.ResponseWriter.WriteHeader(c) }
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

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

func (s *server) devices(w http.ResponseWriter, r *http.Request) {
	ds, err := s.Store.Devices(r.Context())
	if err != nil {
		slog.Error("list devices", "err", err)
		writeErr(w, 500, "internal error")
		return
	}
	writeJSON(w, 200, ds)
}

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

func (s *server) telemetry(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	q := r.URL.Query()
	now := time.Now().UTC()
	from, to, err := parseRange(q.Get("window"), q.Get("from"), q.Get("to"), now)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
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
	if len(pts) > maxPoints {
		pts = pts[len(pts)-maxPoints:]
	}
	writeJSON(w, 200, map[string]any{"device_id": id, "from": from, "to": to, "points": pts})
}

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

func (s *server) stream(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	c := s.Hub.Register()
	if c == nil {
		writeErr(w, 503, "shutting down")
		return
	}
	defer s.Hub.Unregister(c)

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

	tick := time.NewTicker(heartbeat)
	defer tick.Stop()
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

func writeEvent(w http.ResponseWriter, e hub.Event) {
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Name, strings.ReplaceAll(string(e.Data), "\n", ""))
}
