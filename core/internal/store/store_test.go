package store

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestUpgradeMovesAgentCertificates upgrades a version-1 database holding an
// enrolled agent and checks that its certificate keeps authenticating.
// It creates and drops its own scratch database next to the test database.
func TestUpgradeMovesAgentCertificates(t *testing.T) {
	base := os.Getenv("INFRAVEY_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("set INFRAVEY_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	name := fmt.Sprintf("infravey_migration_%x", randomBytes(t, 6))
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Skipf("cannot create scratch database: %v", err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })

	cfg, err := pgxpool.ParseConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := migrateTo(ctx, db, 1); err != nil {
		t.Fatalf("migrate to v1: %v", err)
	}
	fp := randomBytes(t, 32)
	var agentID string
	err = db.QueryRow(ctx, `WITH o AS (INSERT INTO organizations(name) VALUES ('o') RETURNING id),
	  n AS (INSERT INTO nodes(organization_id,name) SELECT id,'n' FROM o RETURNING id, organization_id)
	  INSERT INTO agents(organization_id,node_id,fingerprint,expires_at)
	  SELECT organization_id, id, $1, now() + interval '30 days' FROM n RETURNING id`, fp).Scan(&agentID)
	if err != nil {
		t.Fatalf("seed v1 agent: %v", err)
	}

	if err := migrate(ctx, db); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	var active, used bool
	if err := db.QueryRow(ctx, `SELECT superseded_at IS NULL AND expires_at > now(), first_used_at IS NOT NULL
	  FROM agent_certificates WHERE agent_id=$1 AND fingerprint=$2`, agentID, fp).Scan(&active, &used); err != nil {
		t.Fatalf("certificate was not carried over: %v", err)
	}
	if !active || !used {
		t.Fatalf("carried-over certificate active=%v used=%v, want both true", active, used)
	}
	if err := migrate(ctx, db); err != nil {
		t.Fatalf("re-running migrations: %v", err)
	}
	var version int
	if err := db.QueryRow(ctx, `SELECT max(version) FROM schema_migrations`).Scan(&version); err != nil || version != len(migrations) {
		t.Fatalf("schema version = %d (%v), want %d", version, err, len(migrations))
	}
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}
