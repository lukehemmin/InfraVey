-- An agent identity can hold more than one certificate during renewal.
-- A certificate is active while it is neither superseded nor expired and
-- its agent is not revoked. The first use of a newer certificate supersedes
-- the others, so at most one older certificate overlaps a pending renewal.
CREATE TABLE agent_certificates (
  fingerprint bytea PRIMARY KEY CHECK (octet_length(fingerprint) = 32),
  agent_id uuid NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  first_used_at timestamptz,
  superseded_at timestamptz
);
CREATE INDEX agent_certificates_agent ON agent_certificates(agent_id, created_at DESC);

INSERT INTO agent_certificates(fingerprint, agent_id, expires_at, first_used_at)
SELECT fingerprint, id, expires_at, clock_timestamp() FROM agents;

ALTER TABLE agents DROP COLUMN fingerprint, DROP COLUMN expires_at;
