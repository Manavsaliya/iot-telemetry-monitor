package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"math/rand"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/manav/iot-telemetry-monitor/simulator/internal/config"
	"github.com/manav/iot-telemetry-monitor/simulator/internal/device"
	"github.com/manav/iot-telemetry-monitor/simulator/internal/publisher"
)

// Entry point: starts one goroutine (virtual device) per simulated sensor.
func main() {
	// Read settings from environment variables.
	cfg, err := config.Load()
	if err != nil {
		slog.Error("config", "err", err)
		os.Exit(1)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))
	if cfg.Clamped {
		log.Warn("SIM_DEVICE_COUNT clamped", "max", cfg.MaxDevices)
	}

	// Random seed; set SIM_SEED for repeatable data.
	seed := time.Now().UnixNano()
	if cfg.SeedSet {
		seed = cfg.Seed
	}
	// Create the virtual devices with fixed locations.
	fleet, err := device.NewFleet(cfg, rand.New(rand.NewSource(seed)))
	if err != nil {
		log.Error("fleet", "err", err)
		os.Exit(1)
	}

	// Cancelled on Ctrl+C so all devices stop cleanly.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	log.Info("starting simulator", "devices", len(fleet), "interval", cfg.Interval,
		"broker", cfg.MQTTHost, "namespace", cfg.Namespace, "seed", seed)

	// WaitGroup: wait for all devices to finish before exiting.
	var wg sync.WaitGroup
	for _, d := range fleet {
		log.Info("device", "id", d.ID, "lat", d.Lat, "lon", d.Lon)
		wg.Add(1)
		// Each device runs independently in its own goroutine.
		go func() {
			defer wg.Done()
			run(ctx, cfg, d, log)
		}()
	}
	wg.Wait()
	log.Info("simulator stopped")
}

// Life of one device: connect, publish immediately, then publish every interval.
func run(ctx context.Context, cfg config.Config, d *device.Device, log *slog.Logger) {
	// One MQTT connection per device.
	pub := publisher.New(cfg, d.ID, log)
	pub.Connect()
	defer pub.Close()

	// Create the next reading as JSON and publish it.
	emit := func(t time.Time) {
		b, err := json.Marshal(d.Next(t))
		if err != nil {
			log.Error("marshal", "device", d.ID, "err", err)
			return
		}
		pub.Publish(b)
	}

	// Send the first reading right away.
	emit(time.Now())
	// Then one reading per tick.
	tick := time.NewTicker(cfg.Interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case t := <-tick.C:
			emit(t)
		}
	}
}
