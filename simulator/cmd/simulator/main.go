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

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("config", "err", err)
		os.Exit(1)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))
	if cfg.Clamped {
		log.Warn("SIM_DEVICE_COUNT clamped", "max", cfg.MaxDevices)
	}

	seed := time.Now().UnixNano()
	if cfg.SeedSet {
		seed = cfg.Seed
	}
	fleet, err := device.NewFleet(cfg, rand.New(rand.NewSource(seed)))
	if err != nil {
		log.Error("fleet", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	log.Info("starting simulator", "devices", len(fleet), "interval", cfg.Interval,
		"broker", cfg.MQTTHost, "namespace", cfg.Namespace, "seed", seed)

	var wg sync.WaitGroup
	for _, d := range fleet {
		log.Info("device", "id", d.ID, "lat", d.Lat, "lon", d.Lon)
		wg.Add(1)
		go func() {
			defer wg.Done()
			run(ctx, cfg, d, log)
		}()
	}
	wg.Wait()
	log.Info("simulator stopped")
}

func run(ctx context.Context, cfg config.Config, d *device.Device, log *slog.Logger) {
	pub := publisher.New(cfg, d.ID, log)
	pub.Connect()
	defer pub.Close()

	emit := func(t time.Time) {
		b, err := json.Marshal(d.Next(t))
		if err != nil {
			log.Error("marshal", "device", d.ID, "err", err)
			return
		}
		pub.Publish(b)
	}

	emit(time.Now())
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
