package store

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed 001_initial.sql
var initial string

func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("invalid database configuration")
	}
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
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(804105949);
 CREATE TABLE IF NOT EXISTS schema_migrations(version integer PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`, pgx.QueryExecModeSimpleProtocol); err != nil {
		return err
	}
	var applied bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version=1)`).Scan(&applied); err != nil {
		return err
	}
	if !applied {
		if _, err = tx.Exec(ctx, initial, pgx.QueryExecModeSimpleProtocol); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES (1)`); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// Prune limits each statement to keep maintenance from holding large locks.
func Prune(ctx context.Context, db *pgxpool.Pool) error {
	for _, query := range []string{
		`DELETE FROM user_sessions WHERE token_hash IN (SELECT token_hash FROM user_sessions WHERE expires_at<=now() LIMIT 5000)`,
		`DELETE FROM agent_enrollment_tokens WHERE token_hash IN (SELECT token_hash FROM agent_enrollment_tokens WHERE expires_at<=now() LIMIT 5000)`,
		`DELETE FROM metrics_raw WHERE (node_id,recorded_at) IN (SELECT node_id,recorded_at FROM metrics_raw WHERE recorded_at < now()-interval '24 hours' ORDER BY recorded_at LIMIT 50000)`,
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
