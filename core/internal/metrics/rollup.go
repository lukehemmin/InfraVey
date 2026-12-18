// Package metrics aggregates raw agent samples into 1-minute and 1-hour
// buckets and serves time series at a resolution suited to the window.
package metrics

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	rollupLock = 804105950
	// lateMargin re-reads samples just before the watermark: a sample's
	// recorded_at is set when its transaction starts, so it may commit after
	// a rollup has already moved past it.
	lateMargin = 2 * time.Minute
	chunk      = 6 * time.Hour
	maxChunks  = 8
)

// Rollup folds new raw samples into 1-minute buckets and recomputes the
// 1-hour buckets those minutes belong to. It is idempotent: buckets are
// recomputed from their sources, never incremented. Only one Core instance
// works at a time; others return immediately.
func Rollup(ctx context.Context, db *pgxpool.Pool) error {
	for range maxChunks {
		more, err := rollupChunk(ctx, db)
		if err != nil || !more {
			return err
		}
	}
	return nil
}

func rollupChunk(ctx context.Context, db *pgxpool.Pool) (more bool, err error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var locked bool
	if err = tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, rollupLock).Scan(&locked); err != nil || !locked {
		return false, err
	}
	var now time.Time
	var done *time.Time
	if err = tx.QueryRow(ctx, `SELECT now(), (SELECT done_until FROM metric_rollup_state)`).Scan(&now, &done); err != nil {
		return false, err
	}
	from := time.Time{}
	if done != nil {
		from = done.Add(-lateMargin)
	}
	// Skip empty stretches (Core was down) instead of walking them chunk by chunk.
	var next *time.Time
	if err = tx.QueryRow(ctx, `SELECT min(recorded_at) FROM metrics_raw WHERE recorded_at >= $1`, from).Scan(&next); err != nil {
		return false, err
	}
	if next == nil {
		return false, saveWatermark(ctx, tx, now)
	}
	if next.After(from) {
		from = *next
	}
	from = from.UTC().Truncate(time.Minute)
	to := from.Add(chunk)
	if !to.Before(now) {
		to = now
	}
	if _, err = tx.Exec(ctx, minuteRollup, from, to); err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, hourRollup, from.Truncate(time.Hour), to); err != nil {
		return false, err
	}
	if err = saveWatermark(ctx, tx, to); err != nil {
		return false, err
	}
	return to.Before(now), nil
}

func saveWatermark(ctx context.Context, tx pgx.Tx, at time.Time) error {
	if _, err := tx.Exec(ctx, `INSERT INTO metric_rollup_state(singleton, done_until) VALUES (true, $1)
	 ON CONFLICT (singleton) DO UPDATE SET done_until = GREATEST(metric_rollup_state.done_until, EXCLUDED.done_until)`, at); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

const bucketColumns = `organization_id, node_id, step_seconds, bucket_start, sample_count,
  cpu_count, cpu_avg, cpu_max, memory_count, memory_used_avg, memory_total_max,
  disk_count, disk_used_avg, disk_total_max, network_rx_bytes, network_tx_bytes, network_seconds`

const upsertBucket = ` ON CONFLICT (node_id, step_seconds, bucket_start) DO UPDATE SET
  sample_count = EXCLUDED.sample_count, cpu_count = EXCLUDED.cpu_count, cpu_avg = EXCLUDED.cpu_avg,
  cpu_max = EXCLUDED.cpu_max, memory_count = EXCLUDED.memory_count, memory_used_avg = EXCLUDED.memory_used_avg,
  memory_total_max = EXCLUDED.memory_total_max, disk_count = EXCLUDED.disk_count,
  disk_used_avg = EXCLUDED.disk_used_avg, disk_total_max = EXCLUDED.disk_total_max,
  network_rx_bytes = EXCLUDED.network_rx_bytes, network_tx_bytes = EXCLUDED.network_tx_bytes,
  network_seconds = EXCLUDED.network_seconds`

// A delta is attributed to the bucket of the sample that reported it. Memory
// and disk only count samples carrying both used and total.
const minuteRollup = `INSERT INTO metric_buckets(` + bucketColumns + `)
SELECT organization_id, node_id, 60, date_trunc('minute', recorded_at), count(*),
  count(cpu_percent), avg(cpu_percent), max(cpu_percent),
  count(*) FILTER (WHERE memory_used_bytes IS NOT NULL AND memory_total_bytes IS NOT NULL),
  avg(memory_used_bytes) FILTER (WHERE memory_total_bytes IS NOT NULL)::double precision,
  max(memory_total_bytes) FILTER (WHERE memory_used_bytes IS NOT NULL),
  count(*) FILTER (WHERE disk_used_bytes IS NOT NULL AND disk_total_bytes IS NOT NULL),
  avg(disk_used_bytes) FILTER (WHERE disk_total_bytes IS NOT NULL)::double precision,
  max(disk_total_bytes) FILTER (WHERE disk_used_bytes IS NOT NULL),
  COALESCE(sum(network_rx_delta_bytes), 0)::double precision,
  COALESCE(sum(network_tx_delta_bytes), 0)::double precision,
  COALESCE(sum(network_delta_ms), 0)::double precision / 1000
FROM metrics_raw WHERE recorded_at >= $1 AND recorded_at < $2
GROUP BY organization_id, node_id, date_trunc('minute', recorded_at)` + upsertBucket

const hourRollup = `INSERT INTO metric_buckets(` + bucketColumns + `)
SELECT organization_id, node_id, 3600, date_trunc('hour', bucket_start), sum(sample_count),
  sum(cpu_count), sum(cpu_avg * cpu_count) / NULLIF(sum(cpu_count), 0), max(cpu_max),
  sum(memory_count), sum(memory_used_avg * memory_count) / NULLIF(sum(memory_count), 0), max(memory_total_max),
  sum(disk_count), sum(disk_used_avg * disk_count) / NULLIF(sum(disk_count), 0), max(disk_total_max),
  sum(network_rx_bytes), sum(network_tx_bytes), sum(network_seconds)
FROM metric_buckets WHERE step_seconds = 60 AND bucket_start >= $1 AND bucket_start < $2
GROUP BY organization_id, node_id, date_trunc('hour', bucket_start)` + upsertBucket
