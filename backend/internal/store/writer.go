package store

import (
	"context"
	"log/slog"
	"time"
)

// Batch size and max wait before saving.
type WriterConfig struct {
	BatchSize     int
	FlushInterval time.Duration
}

// Fill in defaults for unset values.
func (c WriterConfig) withDefaults() WriterConfig {
	if c.BatchSize <= 0 {
		c.BatchSize = 100
	}
	if c.FlushInterval <= 0 {
		c.FlushInterval = 500 * time.Millisecond
	}
	return c
}

// RunWriter batches readings from in and flushes on size or interval. It
// returns once in is closed and the remainder is flushed. Failed flushes
// retry with backoff; ctx cancellation abandons retries but still makes one
// final attempt so a clean shutdown does not drop buffered rows.
func (s *Store) RunWriter(ctx context.Context, in <-chan Reading, cfg WriterConfig) {
	cfg = cfg.withDefaults()
	// buf collects readings until it is time to save.
	buf := make([]Reading, 0, cfg.BatchSize)
	// Timer so slow traffic is still saved regularly.
	tick := time.NewTicker(cfg.FlushInterval)
	defer tick.Stop()

	// Save whatever is buffered, then empty the buffer.
	flush := func() {
		if len(buf) == 0 {
			return
		}
		s.flushWithRetry(ctx, buf)
		buf = buf[:0]
	}
	// Wait for either a new reading or the timer.
	for {
		select {
		case r, ok := <-in:
			// Channel closed = shutdown: save the rest and exit.
			if !ok {
				flush()
				return
			}
			buf = append(buf, r)
			// Batch is full: save now.
			if len(buf) >= cfg.BatchSize {
				flush()
			}
		// Timer fired: save what we have.
		case <-tick.C:
			flush()
		}
	}
}

// Keeps retrying a failed save, waiting longer each time (max 10s).
func (s *Store) flushWithRetry(ctx context.Context, batch []Reading) {
	backoff := 200 * time.Millisecond
	for {
		// Each attempt gets a 10 second limit.
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		err := s.WriteBatch(wctx, batch)
		cancel()
		if err == nil {
			return
		}
		slog.Error("telemetry flush failed", "rows", len(batch), "err", err, "retry_in", backoff)
		// App is shutting down: stop retrying.
		if ctx.Err() != nil {
			slog.Error("shutting down with unflushed telemetry", "rows", len(batch))
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 10*time.Second)
	}
}
