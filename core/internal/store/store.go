package store

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	//go:embed 001_initial.sql
	migration001 string
	//go:embed 002_agent_certificates.sql
	migration002 string
	//go:embed 003_metric_rollups.sql
	migration003 string
	//go:embed 004_user_invitations.sql
	migration004 string
)

// migrations are applied in order; never edit or reorder an applied entry.
var migrations = []string{migration001, migration002, migration003, migration004}

func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("invalid database configuration")
	}
	return OpenConfig(ctx, cfg)
}

// OpenConfig is Open for an already parsed configuration (tests use it to
// point at a scratch database).
func OpenConfig(ctx context.Context, cfg *pgxpool.Config) (*pgxpool.Pool, error) {
	cfg.MaxConns = 12
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = "7000"
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err = migrate(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func migrate(ctx context.Context, db *pgxpool.Pool) error {
	return migrateTo(ctx, db, len(migrations))
}

// migrateTo applies pending migrations up to target in one transaction.
func migrateTo(ctx context.Context, db *pgxpool.Pool, target int) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(804105949);
 CREATE TABLE IF NOT EXISTS schema_migrations(version integer PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`, pgx.QueryExecModeSimpleProtocol); err != nil {
		return err
	}
	var current int
	if err = tx.QueryRow(ctx, `SELECT COALESCE(max(version), 0) FROM schema_migrations`).Scan(&current); err != nil {
		return err
	}
	if current > len(migrations) {
		return fmt.Errorf("database schema version %d is newer than this Core build supports (%d)", current, len(migrations))
	}
	for version := current + 1; version <= target; version++ {
		if _, err = tx.Exec(ctx, migrations[version-1], pgx.QueryExecModeSimpleProtocol); err != nil {
			return fmt.Errorf("apply migration %d: %w", version, err)
		}
		if _, err = tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES ($1)`, version); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// Prune limits each statement to keep maintenance from holding large locks.
// Raw samples are kept until the rollup has folded them into buckets, so a
// failing rollup delays deletion instead of losing history; before the
// first rollup the state subquery is NULL and nothing raw is deleted.
func Prune(ctx context.Context, db *pgxpool.Pool) error {
	for _, query := range []string{
		`DELETE FROM user_sessions WHERE token_hash IN (SELECT token_hash FROM user_sessions WHERE expires_at<=now() LIMIT 5000)`,
		`DELETE FROM agent_enrollment_tokens WHERE token_hash IN (SELECT token_hash FROM agent_enrollment_tokens WHERE expires_at<=now() LIMIT 5000)`,
		// Finished or expired invitations stay listed in the audit log only.
		`DELETE FROM user_invitations WHERE id IN (SELECT id FROM user_invitations WHERE expires_at < now()-interval '30 days' LIMIT 5000)`,
		`DELETE FROM metrics_raw WHERE (node_id,recorded_at) IN (SELECT node_id,recorded_at FROM metrics_raw WHERE recorded_at < now()-interval '24 hours' AND recorded_at < (SELECT done_until - interval '5 minutes' FROM metric_rollup_state) ORDER BY recorded_at LIMIT 50000)`,
		`DELETE FROM metric_buckets WHERE (node_id,step_seconds,bucket_start) IN (SELECT node_id,step_seconds,bucket_start FROM metric_buckets WHERE step_seconds=60 AND bucket_start < now()-interval '7 days' LIMIT 50000)`,
		`DELETE FROM metric_buckets WHERE (node_id,step_seconds,bucket_start) IN (SELECT node_id,step_seconds,bucket_start FROM metric_buckets WHERE step_seconds=3600 AND bucket_start < now()-interval '400 days' LIMIT 50000)`,
	} {
		if _, err := db.Exec(ctx, query); err != nil {
			return err
		}
	}
	return nil
}

func Audit(ctx context.Context, tx pgx.Tx, org string, user *string, action string, target *string) error {
	_, err := tx.Exec(ctx, `INSERT INTO audit_logs(organization_id, actor_id, action, target_id) VALUES ($1,$2,$3,$4)`, org, user, action, target)
	return err
}
