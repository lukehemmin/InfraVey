package metrics

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxWindow is the longest window Query serves.
const MaxWindow = 30 * 24 * time.Hour

// Point is one sample or bucket. Pointers are nil when the value was not
// measured; nothing is filled with 0.
type Point struct {
	RecordedAt string   `json:"recorded_at"`
	CPU        *float64 `json:"cpu_percent"`
	MemTotal   *int64   `json:"memory_total_bytes"`
	MemUsed    *int64   `json:"memory_used_bytes"`
	DiskTotal  *int64   `json:"disk_total_bytes"`
	DiskUsed   *int64   `json:"disk_used_bytes"`
	// Cumulative counters exist only for raw samples.
	NetRX *int64 `json:"network_rx_bytes"`
	NetTX *int64 `json:"network_tx_bytes"`
	// Average transfer rates over the time covered by agent-measured deltas.
	NetRXRate *float64 `json:"network_rx_bytes_per_second"`
	NetTXRate *float64 `json:"network_tx_bytes_per_second"`
}

type Series struct {
	Resolution  string  `json:"resolution"`
	StepSeconds int     `json:"step_seconds"`
	Items       []Point `json:"items"`
}

// Resolution picks raw samples for short windows (about 720 points per hour
// at 5 s) and buckets beyond, keeping a chart under ~1,500 points.
func Resolution(window time.Duration) (name string, step int) {
	switch {
	case window <= time.Hour:
		return "raw", 0
	case window <= 24*time.Hour:
		return "1m", 60
	default:
		return "1h", 3600
	}
}

const maxRawPoints = 2000

// Query returns the node's series for the trailing window, oldest first.
// The caller must have checked that the node belongs to org.
func Query(ctx context.Context, db *pgxpool.Pool, org, node string, window time.Duration) (Series, error) {
	name, step := Resolution(window)
	s := Series{Resolution: name, StepSeconds: step, Items: []Point{}}
	if step == 0 {
		return s, queryRaw(ctx, db, org, node, window, &s)
	}
	return s, queryBuckets(ctx, db, org, node, window, step, &s)
}

func queryRaw(ctx context.Context, db *pgxpool.Pool, org, node string, window time.Duration, s *Series) error {
	rows, err := db.Query(ctx, `SELECT recorded_at, cpu_percent, memory_total_bytes, memory_used_bytes,
	  disk_total_bytes, disk_used_bytes, network_rx_bytes, network_tx_bytes,
	  network_rx_delta_bytes, network_tx_delta_bytes, network_delta_ms
	FROM metrics_raw WHERE organization_id=$1 AND node_id=$2 AND recorded_at >= now() - make_interval(secs => $3)
	ORDER BY recorded_at DESC LIMIT $4`, org, node, window.Seconds(), maxRawPoints)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var at time.Time
		var p Point
		var drx, dtx *int64
		var ms *int32
		if err := rows.Scan(&at, &p.CPU, &p.MemTotal, &p.MemUsed, &p.DiskTotal, &p.DiskUsed, &p.NetRX, &p.NetTX, &drx, &dtx, &ms); err != nil {
			return err
		}
		p.RecordedAt = at.UTC().Format(time.RFC3339Nano)
		if ms != nil && *ms > 0 && drx != nil && dtx != nil {
			p.NetRXRate = rate(float64(*drx), float64(*ms)/1000)
			p.NetTXRate = rate(float64(*dtx), float64(*ms)/1000)
		}
		s.Items = append(s.Items, p)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	slices.Reverse(s.Items)
	return nil
}

func queryBuckets(ctx context.Context, db *pgxpool.Pool, org, node string, window time.Duration, step int, s *Series) error {
	// Include the bucket the window starts in, so the oldest edge is not cut.
	rows, err := db.Query(ctx, `SELECT bucket_start, cpu_avg, memory_total_max, memory_used_avg,
	  disk_total_max, disk_used_avg, network_rx_bytes, network_tx_bytes, network_seconds
	FROM metric_buckets WHERE organization_id=$1 AND node_id=$2 AND step_seconds=$3
	  AND bucket_start > now() - make_interval(secs => $4) - make_interval(secs => $3)
	ORDER BY bucket_start`, org, node, step, window.Seconds())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var at time.Time
		var p Point
		var memUsed, diskUsed *float64
		var rx, tx, secs float64
		if err := rows.Scan(&at, &p.CPU, &p.MemTotal, &memUsed, &p.DiskTotal, &diskUsed, &rx, &tx, &secs); err != nil {
			return err
		}
		p.RecordedAt = at.UTC().Format(time.RFC3339Nano)
		p.MemUsed, p.DiskUsed = roundBytes(memUsed), roundBytes(diskUsed)
		if p.MemUsed == nil {
			p.MemTotal = nil
		}
		if p.DiskUsed == nil {
			p.DiskTotal = nil
		}
		if secs > 0 {
			p.NetRXRate, p.NetTXRate = rate(rx, secs), rate(tx, secs)
		}
		s.Items = append(s.Items, p)
	}
	return rows.Err()
}

func rate(bytes, seconds float64) *float64 {
	if seconds <= 0 || bytes < 0 || math.IsNaN(bytes) || math.IsInf(bytes, 0) {
		return nil
	}
	v := bytes / seconds
	return &v
}

func roundBytes(v *float64) *int64 {
	if v == nil || math.IsNaN(*v) || *v < 0 || *v >= math.MaxInt64 {
		return nil
	}
	n := int64(math.Round(*v))
	return &n
}
