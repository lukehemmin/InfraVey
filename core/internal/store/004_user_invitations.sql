-- One-time invitations for adding members. Only the SHA-256 of the token is
-- stored. A row is pending while it is neither accepted nor revoked and has
-- not expired; re-inviting an email revokes its earlier pending invitation.
CREATE TABLE user_invitations (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
  organization_id uuid NOT NULL REFERENCES organizations(id),
  email text NOT NULL,
  role text NOT NULL CHECK (role IN ('administrator','operator','viewer')),
  invited_by uuid REFERENCES users(id),
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  expires_at timestamptz NOT NULL,
  accepted_at timestamptz,
  revoked_at timestamptz,
  CHECK (accepted_at IS NULL OR revoked_at IS NULL)
);
CREATE INDEX user_invitations_org_email ON user_invitations(organization_id, email);
CREATE INDEX user_invitations_expiry ON user_invitations(expires_at);
