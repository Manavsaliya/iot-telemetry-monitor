package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/manav/iot-telemetry-monitor/backend/internal/api"
	"github.com/manav/iot-telemetry-monitor/backend/internal/config"
	"github.com/manav/iot-telemetry-monitor/backend/internal/hub"
	"github.com/manav/iot-telemetry-monitor/backend/internal/mqttingest"
	"github.com/manav/iot-telemetry-monitor/backend/internal/store"
)

// JSON sent to the browser for each live reading.
type telemetryEvent struct {
	DeviceID    string    `json:"device_id"`
	Time        time.Time `json:"time"`
	Temperature float32   `json:"temperature_c"`
	Humidity    float32   `json:"humidity_pct"`
	Latitude    float64   `json:"latitude"`
	Longitude   float64   `json:"longitude"`
}

// Entry point: run the app, exit with an error code if startup fails.
func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

// Wires all parts together and runs until Ctrl+C / SIGTERM.
func run() error {
	// 1. Read settings from environment variables.
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	// Structured JSON logs at the configured level.
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel})))

	// ctx is cancelled when the app is told to stop (Ctrl+C / docker stop).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 2. Connect to the database (waits if it is still starting).
	st, err := openWithRetry(ctx, cfg.DBDSN)
	if err != nil {
		return err
	}
	defer st.Close()
	// Create/upgrade tables and apply the data-retention policy.
	if err := store.Migrate(ctx, st.Pool(), cfg.RetentionDays); err != nil {
		return err
	}

	// Remember known devices so we only announce NEW ones live.
	known := map[string]bool{}
	if ds, err := st.Devices(ctx); err == nil {
		for _, d := range ds {
			known[d.DeviceID] = true
		}
	}
	// Mutex protects the map above from concurrent access.
	var knownMu sync.Mutex

	// Hub broadcasts live events to every connected browser.
	h := hub.New(256)
	// Queue between MQTT receiving and DB writing (up to 4096 readings).
	ingestCh := make(chan store.Reading, 4096)
	// Counts readings lost if the queue is ever full.
	var dropped uint64

	// Runs for every valid MQTT reading: announce it live, then queue it for the DB.
	sink := func(r store.Reading) {
		knownMu.Lock()
		// Check whether this device was seen before, and mark it as known.
		isNew := !known[r.DeviceID]
		known[r.DeviceID] = true
		knownMu.Unlock()
		// First time we see this device: tell browsers a new device appeared.
		if isNew {
			b, _ := json.Marshal(store.Device{
				DeviceID: r.DeviceID, Latitude: r.Latitude, Longitude: r.Longitude,
				FirstSeen: r.Time, LastSeen: r.Time, Temperature: &r.Temperature, Humidity: &r.Humidity,
			})
			h.Broadcast(hub.Event{Name: "device", Data: b})
		}
		// Push the reading to all live viewers.
		b, _ := json.Marshal(telemetryEvent{r.DeviceID, r.Time, r.Temperature, r.Humidity, r.Latitude, r.Longitude})
		h.Broadcast(hub.Event{Name: "telemetry", Data: b})
		// Non-blocking queue write: if full, drop the reading instead of freezing ingestion.
		select {
		case ingestCh <- r:
		default:
			dropped++
			slog.Error("writer backlog full, reading dropped", "device", r.DeviceID, "dropped_total", dropped)
		}
	}
	// 3. MQTT subscriber; calls sink for each valid message.
	ing := mqttingest.New(cfg, sink)

	// Closed on shutdown so live-stream connections end quickly.
	done := make(chan struct{})
	// 4. HTTP server exposing the REST API and live stream.
	srv := &http.Server{
		Addr: ":" + cfg.HTTPPort,
		Handler: api.Handler(api.Deps{
			Store: st, Hub: h, MQTTConnected: ing.Connected, CORSOrigins: cfg.CORSOrigins, Done: done,
		}),
		// Timeouts protect against slow or stuck clients.
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// errgroup runs the HTTP server and captures its error.
	g, gctx := errgroup.WithContext(ctx)
	// Signals when the DB writer has finished its final save.
	writerDone := make(chan struct{})
	// Background DB writer: saves readings in batches.
	go func() {
		defer close(writerDone)
		// Uses the root context only for cancellation of retries; the
		// final flush happens when ingestCh is closed during shutdown.
		st.RunWriter(ctx, ingestCh, store.WriterConfig{BatchSize: cfg.BatchSize, FlushInterval: cfg.FlushInterval})
	}()
	// Run the HTTP server in the background.
	g.Go(func() error {
		slog.Info("http listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})
	// Start the MQTT connection (retries automatically).
	ing.Start()

	// Block here until shutdown is requested.
	<-gctx.Done()
	slog.Info("shutting down")

	// Graceful shutdown, in order: end live streams, stop HTTP, stop MQTT,
	// then let the writer save what is left so no data is lost.
	close(done)
	h.Close()
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil {
		slog.Warn("http shutdown", "err", err)
	}
	ing.Stop()
	close(ingestCh)
	<-writerDone
	slog.Info("stopped", "received", ing.Stats.Received.Load(), "invalid", ing.Stats.Invalid.Load())
	if err := g.Wait(); err != nil {
		return err
	}
	return nil
}

// openWithRetry tolerates the DB coming up after the backend (compose start order).
func openWithRetry(ctx context.Context, dsn string) (*store.Store, error) {
	var lastErr error
	// Try up to 30 times, 2 seconds apart.
	for i := 0; i < 30; i++ {
		st, err := store.Open(ctx, dsn)
		if err == nil {
			return st, nil
		}
		lastErr = err
		slog.Warn("database not ready", "err", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return nil, lastErr
}
