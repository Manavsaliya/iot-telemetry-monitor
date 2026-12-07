package store

import (
	"context"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/manav/iot-telemetry-monitor/backend/migrations"
)

// Arbitrary constant; serialises concurrent backends migrating at boot.
const migrateLockID = 7203419

// Migrate applies pending embedded migrations in filename order, then
// reconciles the retention policy with retentionDays (0 disables it).
func Migrate(ctx context.Context, pool *pgxpool.Pool, retentionDays int) error {
	// Use one dedicated connection so the lock stays with it.
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire: %w", err)
	}
	defer conn.Release()

	// Lock so two instances never migrate at the same time.
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrateLockID); err != nil {
		return fmt.Errorf("lock: %w", err)
	}
	defer conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", migrateLockID)

	// Table that remembers which migrations already ran.
	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		name TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		return err
	}

	// Load the names of migrations already applied.
	applied := map[string]bool{}
	rows, err := conn.Query(ctx, "SELECT name FROM schema_migrations")
	if err != nil {
		return err
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return err
		}
		applied[n] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}

	// List the embedded .sql files in order.
	files, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		return err
	}
	sort.Strings(files)

	// Run only the ones not yet applied.
	for _, name := range files {
		if applied[name] {
			continue
		}
		body, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			return err
		}
		if err := apply(ctx, conn, name, string(body)); err != nil {
			return fmt.Errorf("migration %s: %w", name, err)
		}
	}
	// Finally set how long data is kept.
	return applyRetention(ctx, conn, retentionDays)
}

// apply runs one file in a transaction; a "-- +notx" header opts out for
// statements Timescale forbids inside one (continuous aggregates).
func apply(ctx context.Context, conn *pgxpool.Conn, name, sql string) error {
	record := "INSERT INTO schema_migrations (name) VALUES ($1)"
	if strings.HasPrefix(strings.TrimSpace(sql), "-- +notx") {
		if _, err := conn.Exec(ctx, sql); err != nil {
			return err
		}
		_, err := conn.Exec(ctx, record, name)
		return err
	}
	// Normal case: run the file and record it in one transaction.
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err := tx.Exec(ctx, sql); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, record, name); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Timescale auto-deletes data older than N days (0 = keep forever).
func applyRetention(ctx context.Context, conn *pgxpool.Conn, days int) error {
	if _, err := conn.Exec(ctx, "SELECT remove_retention_policy('telemetry', if_exists => true)"); err != nil {
		return err
	}
	if days <= 0 {
		return nil
	}
	_, err := conn.Exec(ctx, "SELECT add_retention_policy('telemetry', make_interval(days => $1))", days)
	return err
}
