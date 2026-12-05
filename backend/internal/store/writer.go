package store

import (
	"context"
	"log/slog"
	"time"
)

type WriterConfig struct {
	BatchSize     int
	FlushInterval time.Duration
}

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
	buf := make([]Reading, 0, cfg.BatchSize)
	tick := time.NewTicker(cfg.FlushInterval)
	defer tick.Stop()

	flush := func() {
		if len(buf) == 0 {
			return
		}
		s.flushWithRetry(ctx, buf)
		buf = buf[:0]
	}
	for {
		select {
		case r, ok := <-in:
			if !ok {
				flush()
				return
			}
			buf = append(buf, r)
			if len(buf) >= cfg.BatchSize {
				flush()
			}
		case <-tick.C:
			flush()
		}
	}
}

func (s *Store) flushWithRetry(ctx context.Context, batch []Reading) {
	backoff := 200 * time.Millisecond
	for {
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		err := s.WriteBatch(wctx, batch)
		cancel()
		if err == nil {
			return
		}
		slog.Error("telemetry flush failed", "rows", len(batch), "err", err, "retry_in", backoff)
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
