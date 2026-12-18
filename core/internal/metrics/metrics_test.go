package metrics_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"math"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"infra.local/infravey/core/internal/metrics"
	"infra.local/infravey/core/internal/store"
)

// scratchDB creates a migrated database of its own, so this test does not
// race other packages that share INFRAVEY_TEST_DATABASE_URL.
func scratchDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	base := os.Getenv("INFRAVEY_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("set INFRAVEY_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close(context.Background()) })
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := fmt.Sprintf("infravey_metrics_%x", b)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Skipf("cannot create scratch database: %v", err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	// ConnString() would return the original string, so set the database on
	// the parsed config instead of round-tripping it.
	cfg, err := pgxpool.ParseConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	db, err := store.OpenConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

type sample struct {
	at                 time.Time
	cpu                *float64
	memUsed, memTotal  *int64
	drx, dtx           *int64
	ms                 *int32
	rxCounter, txCount *int64
}

func f(v float64) *float64 { return &v }
func i(v int64) *int64     { return &v }
func ms(v int32) *int32    { return &v }

func TestRollupAndQuery(t *testing.T) {
	db := scratchDB(t)
	ctx := context.Background()
	var org, node string
	if err := db.QueryRow(ctx, `WITH o AS (INSERT INTO organizations(name) VALUES ('o') RETURNING id)
	  INSERT INTO nodes(organization_id,name) SELECT id,'n' FROM o RETURNING organization_id, id`).Scan(&org, &node); err != nil {
		t.Fatal(err)
	}
	insert := func(s sample) {
		t.Helper()
		if _, err := db.Exec(ctx, `INSERT INTO metrics_raw(organization_id,node_id,recorded_at,cpu_percent,memory_used_bytes,memory_total_bytes,
		  network_rx_bytes,network_tx_bytes,network_rx_delta_bytes,network_tx_delta_bytes,network_delta_ms) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
			org, node, s.at, s.cpu, s.memUsed, s.memTotal, s.rxCounter, s.txCount, s.drx, s.dtx, s.ms); err != nil {
			t.Fatal(err)
		}
	}
	var dbNow time.Time
	if err := db.QueryRow(ctx, `SELECT now()`).Scan(&dbNow); err != nil {
		t.Fatal(err)
	}
	// Two full minutes, three hours ago, inside one hour.
	m0 := dbNow.UTC().Add(-3 * time.Hour).Truncate(time.Hour).Add(10 * time.Minute)
	m1 := m0.Add(time.Minute)
	insert(sample{at: m0.Add(5 * time.Second), cpu: f(10), memUsed: i(100), memTotal: i(1000), rxCounter: i(5000), txCount: i(10)}) // first sample: no delta
	insert(sample{at: m0.Add(10 * time.Second), cpu: f(30), memUsed: i(300), memTotal: i(1000), drx: i(5000), dtx: i(500), ms: ms(5000)})
	insert(sample{at: m0.Add(15 * time.Second), memUsed: i(200), memTotal: i(1000), drx: i(1000), dtx: i(0), ms: ms(5000)}) // CPU unavailable
	insert(sample{at: m1.Add(1 * time.Second)})                                                                             // nothing measured
	insert(sample{at: m1.Add(6 * time.Second), cpu: f(60), drx: i(0), dtx: i(0), ms: ms(5000)})

	if err := metrics.Rollup(ctx, db); err != nil {
		t.Fatalf("rollup: %v", err)
	}
	if err := metrics.Rollup(ctx, db); err != nil { // idempotent
		t.Fatalf("second rollup: %v", err)
	}

	type bucket struct {
		samples, cpuN, memN int
		cpuAvg, cpuMax      *float64
		memAvg              *float64
		rx, secs            float64
	}
	get := func(step int, at time.Time) bucket {
		t.Helper()
		var b bucket
		if err := db.QueryRow(ctx, `SELECT sample_count, cpu_count, memory_count, cpu_avg, cpu_max, memory_used_avg, network_rx_bytes, network_seconds
		  FROM metric_buckets WHERE node_id=$1 AND step_seconds=$2 AND bucket_start=$3`, node, step, at).
			Scan(&b.samples, &b.cpuN, &b.memN, &b.cpuAvg, &b.cpuMax, &b.memAvg, &b.rx, &b.secs); err != nil {
			t.Fatalf("bucket %d@%s: %v", step, at, err)
		}
		return b
	}
	b0 := get(60, m0)
	if b0.samples != 3 || b0.cpuN != 2 || *b0.cpuAvg != 20 || *b0.cpuMax != 30 || b0.memN != 3 || *b0.memAvg != 200 || b0.rx != 6000 || b0.secs != 10 {
		t.Fatalf("minute 0 = %+v", b0)
	}
	b1 := get(60, m1)
	if b1.samples != 2 || b1.cpuN != 1 || *b1.cpuAvg != 60 || b1.memN != 0 || b1.memAvg != nil || b1.secs != 5 {
		t.Fatalf("minute 1 = %+v (memory must stay NULL, not 0)", b1)
	}
	h := get(3600, m0.Truncate(time.Hour))
	// Hourly CPU is weighted by sample count: (10+30+60)/3, not (20+60)/2.
	if h.samples != 5 || h.cpuN != 3 || math.Abs(*h.cpuAvg-100.0/3) > 1e-9 || *h.cpuMax != 60 || h.rx != 6000 || h.secs != 15 {
		t.Fatalf("hour = %+v", h)
	}

	// A sample that commits late, just before the watermark, is still folded in.
	var done time.Time
	if err := db.QueryRow(ctx, `SELECT done_until FROM metric_rollup_state`).Scan(&done); err != nil {
		t.Fatal(err)
	}
	late := done.Add(-30 * time.Second)
	insert(sample{at: late, cpu: f(50)})
	if err := metrics.Rollup(ctx, db); err != nil {
		t.Fatal(err)
	}
	if lb := get(60, late.UTC().Truncate(time.Minute)); lb.cpuN < 1 {
		t.Fatalf("late sample missing from its minute: %+v", lb)
	}

	// Recent raw samples serve short windows with per-sample rates.
	insert(sample{at: dbNow.Add(-20 * time.Second), cpu: f(5), drx: i(2500), dtx: i(1250), ms: ms(5000), rxCounter: i(9000), txCount: i(900)})
	raw, err := metrics.Query(ctx, db, org, node, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if raw.Resolution != "raw" || raw.StepSeconds != 0 || len(raw.Items) == 0 {
		t.Fatalf("raw series = %+v", raw)
	}
	last := raw.Items[len(raw.Items)-1]
	if last.NetRXRate == nil || *last.NetRXRate != 500 || *last.NetTXRate != 250 || last.NetRX == nil || *last.NetRX != 9000 {
		t.Fatalf("raw rate point = %+v", last)
	}
	for _, p := range raw.Items[:len(raw.Items)-1] {
		if p.NetRXRate != nil && p.RecordedAt == late.UTC().Format(time.RFC3339Nano) {
			t.Fatal("a sample without a delta must have no rate")
		}
	}

	day, err := metrics.Query(ctx, db, org, node, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if day.Resolution != "1m" || day.StepSeconds != 60 {
		t.Fatalf("24h resolution = %s", day.Resolution)
	}
	var found bool
	for _, p := range day.Items {
		if p.RecordedAt == m0.Format(time.RFC3339Nano) {
			found = true
			if p.NetRXRate == nil || *p.NetRXRate != 600 || p.MemUsed == nil || *p.MemUsed != 200 || p.NetRX != nil {
				t.Fatalf("minute point = %+v", p)
			}
		}
		if p.RecordedAt == m1.Format(time.RFC3339Nano) && (p.MemUsed != nil || p.MemTotal != nil) {
			t.Fatalf("unmeasured memory must be null in buckets: %+v", p)
		}
	}
	if !found {
		t.Fatal("minute bucket missing from 24h series")
	}
	month, err := metrics.Query(ctx, db, org, node, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if month.Resolution != "1h" || len(month.Items) == 0 || *month.Items[0].NetRXRate != 400 {
		t.Fatalf("30d series = %+v", month)
	}

	// Raw retention waits for the rollup watermark.
	old := dbNow.Add(-25 * time.Hour)
	insert(sample{at: old, cpu: f(1)})
	if _, err := db.Exec(ctx, `UPDATE metric_rollup_state SET done_until = $1`, old.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.Prune(ctx, db); err != nil {
		t.Fatal(err)
	}
	var kept int
	_ = db.QueryRow(ctx, `SELECT count(*) FROM metrics_raw WHERE recorded_at=$1`, old).Scan(&kept)
	if kept != 1 {
		t.Fatal("raw sample was pruned before it was rolled up")
	}
	if err := metrics.Rollup(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := store.Prune(ctx, db); err != nil {
		t.Fatal(err)
	}
	_ = db.QueryRow(ctx, `SELECT count(*) FROM metrics_raw WHERE recorded_at=$1`, old).Scan(&kept)
	if kept != 0 {
		t.Fatal("rolled-up raw sample older than 24h should be pruned")
	}
	if b := get(60, old.UTC().Truncate(time.Minute)); b.cpuN != 1 {
		t.Fatalf("pruned sample should survive in its bucket: %+v", b)
	}
}

func TestResolution(t *testing.T) {
	for _, c := range []struct {
		window time.Duration
		want   string
	}{{5 * time.Minute, "raw"}, {time.Hour, "raw"}, {6 * time.Hour, "1m"}, {24 * time.Hour, "1m"}, {7 * 24 * time.Hour, "1h"}} {
		if got, _ := metrics.Resolution(c.window); got != c.want {
			t.Errorf("Resolution(%s) = %s, want %s", c.window, got, c.want)
		}
	}
}
