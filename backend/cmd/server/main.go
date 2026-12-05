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

type telemetryEvent struct {
	DeviceID    string    `json:"device_id"`
	Time        time.Time `json:"time"`
	Temperature float32   `json:"temperature_c"`
	Humidity    float32   `json:"humidity_pct"`
	Latitude    float64   `json:"latitude"`
	Longitude   float64   `json:"longitude"`
}

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel})))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := openWithRetry(ctx, cfg.DBDSN)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := store.Migrate(ctx, st.Pool(), cfg.RetentionDays); err != nil {
		return err
	}

	known := map[string]bool{}
	if ds, err := st.Devices(ctx); err == nil {
		for _, d := range ds {
			known[d.DeviceID] = true
		}
	}
	var knownMu sync.Mutex

	h := hub.New(256)
	ingestCh := make(chan store.Reading, 4096)
	var dropped uint64

	sink := func(r store.Reading) {
		knownMu.Lock()
		isNew := !known[r.DeviceID]
		known[r.DeviceID] = true
		knownMu.Unlock()
		if isNew {
			b, _ := json.Marshal(store.Device{
				DeviceID: r.DeviceID, Latitude: r.Latitude, Longitude: r.Longitude,
				FirstSeen: r.Time, LastSeen: r.Time, Temperature: &r.Temperature, Humidity: &r.Humidity,
			})
			h.Broadcast(hub.Event{Name: "device", Data: b})
		}
		b, _ := json.Marshal(telemetryEvent{r.DeviceID, r.Time, r.Temperature, r.Humidity, r.Latitude, r.Longitude})
		h.Broadcast(hub.Event{Name: "telemetry", Data: b})
		select {
		case ingestCh <- r:
		default:
			dropped++
			slog.Error("writer backlog full, reading dropped", "device", r.DeviceID, "dropped_total", dropped)
		}
	}
	ing := mqttingest.New(cfg, sink)

	done := make(chan struct{})
	srv := &http.Server{
		Addr: ":" + cfg.HTTPPort,
		Handler: api.Handler(api.Deps{
			Store: st, Hub: h, MQTTConnected: ing.Connected, CORSOrigins: cfg.CORSOrigins, Done: done,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	g, gctx := errgroup.WithContext(ctx)
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		// Uses the root context only for cancellation of retries; the
		// final flush happens when ingestCh is closed during shutdown.
		st.RunWriter(ctx, ingestCh, store.WriterConfig{BatchSize: cfg.BatchSize, FlushInterval: cfg.FlushInterval})
	}()
	g.Go(func() error {
		slog.Info("http listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})
	ing.Start()

	<-gctx.Done()
	slog.Info("shutting down")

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
