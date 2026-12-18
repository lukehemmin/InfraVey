CREATE TABLE organizations (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name text NOT NULL
);
CREATE TABLE users (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  email text NOT NULL UNIQUE,
  password_hash text NOT NULL,
  disabled_at timestamptz
);
CREATE TABLE organization_members (
  organization_id uuid NOT NULL REFERENCES organizations(id),
  user_id uuid NOT NULL REFERENCES users(id),
  role text NOT NULL CHECK (role IN ('owner','administrator','operator','viewer')),
  PRIMARY KEY (organization_id,user_id)
);
CREATE TABLE installation (
  singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
  organization_id uuid NOT NULL REFERENCES organizations(id)
);
CREATE TABLE user_sessions (
  token_hash bytea PRIMARY KEY,
  organization_id uuid NOT NULL,
  user_id uuid NOT NULL,
  expires_at timestamptz NOT NULL,
  FOREIGN KEY (organization_id,user_id) REFERENCES organization_members(organization_id,user_id) ON DELETE CASCADE
);
CREATE INDEX user_sessions_expiry ON user_sessions(expires_at);
CREATE TABLE nodes (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  organization_id uuid NOT NULL REFERENCES organizations(id),
  name text NOT NULL,
  hostname text NOT NULL DEFAULT '',
  os text NOT NULL DEFAULT '',
  arch text NOT NULL DEFAULT '',
  last_seen_at timestamptz,
  UNIQUE (organization_id,id)
);
CREATE TABLE agent_enrollment_tokens (
  token_hash bytea PRIMARY KEY,
  organization_id uuid NOT NULL REFERENCES organizations(id),
  name text NOT NULL,
  expires_at timestamptz NOT NULL
);
CREATE INDEX agent_enrollment_tokens_expiry ON agent_enrollment_tokens(expires_at);
CREATE TABLE agents (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  organization_id uuid NOT NULL,
  node_id uuid NOT NULL UNIQUE,
  fingerprint bytea NOT NULL UNIQUE,
  expires_at timestamptz NOT NULL,
  revoked_at timestamptz,
  FOREIGN KEY (organization_id,node_id) REFERENCES nodes(organization_id,id)
);
CREATE TABLE metrics_raw (
  organization_id uuid NOT NULL,
  node_id uuid NOT NULL,
  recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  cpu_percent double precision,
  memory_total_bytes bigint,
  memory_used_bytes bigint,
  disk_total_bytes bigint,
  disk_used_bytes bigint,
  network_rx_bytes bigint,
  network_tx_bytes bigint,
  PRIMARY KEY (node_id,recorded_at),
  FOREIGN KEY (organization_id,node_id) REFERENCES nodes(organization_id,id)
);
CREATE INDEX metrics_raw_expiry ON metrics_raw(recorded_at);
CREATE TABLE audit_logs (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  organization_id uuid NOT NULL REFERENCES organizations(id),
  actor_id uuid REFERENCES users(id),
  action text NOT NULL,
  target_id uuid,
  created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX audit_logs_org_time ON audit_logs(organization_id,created_at DESC);
