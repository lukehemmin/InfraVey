export type Locale = 'en' | 'ko';
export type Theme = 'system' | 'light' | 'dark';

export interface ApiErrorEnvelope {
  error: {
    code: string;
    message: string;
  };
}

export interface SetupStatus {
  initialized: boolean;
}

export interface AuthUser {
  id: string;
  email: string;
  role: string;
  organization_id: string;
}

export interface NodeItem {
  id: string;
  name: string;
  hostname: string;
  os: string;
  arch: string;
  last_seen_at: string | null;
  online: boolean;
  capabilities: string[];
  /** Null when the node has no agent identity. */
  agent: AgentInfo | null;
}

export interface AgentInfo {
  revoked: boolean;
  /** Latest active certificate expiry; null when none is active (revoked or expired). */
  certificate_expires_at: string | null;
}

export interface NodesResponse {
  items: NodeItem[];
  next_cursor?: string;
}

export interface MetricSample {
  recorded_at: string;
  cpu_percent: number | null;
  memory_total_bytes: number | null;
  memory_used_bytes: number | null;
  disk_total_bytes: number | null;
  disk_used_bytes: number | null;
  /** Cumulative counters; raw samples only (null in aggregated buckets). */
  network_rx_bytes: number | null;
  network_tx_bytes: number | null;
  /** Average transfer rate measured by the agent; null when not measured. */
  network_rx_bytes_per_second: number | null;
  network_tx_bytes_per_second: number | null;
}

export type MetricResolution = 'raw' | '1m' | '1h';

export interface MetricsResponse {
  items: MetricSample[];
  resolution: MetricResolution;
  /** Bucket width in seconds; 0 for raw samples. */
  step_seconds: number;
}

export interface EnrollmentTokenResponse {
  token: string;
  expires_at: string;
}

export type Role = 'owner' | 'administrator' | 'operator' | 'viewer';

export interface Member {
  id: string;
  email: string;
  role: Role;
  disabled: boolean;
  /** The signed-in user. */
  self: boolean;
  /** True when the signed-in user may change this member's role or status. */
  manageable: boolean;
}

export interface MembersResponse {
  items: Member[];
  /** Roles the signed-in user may grant (always lower than their own). */
  assignable_roles: Role[];
}

export interface Invitation {
  id: string;
  email: string;
  role: Role;
  created_at: string;
  expires_at: string;
  manageable: boolean;
}

export interface InvitationsResponse {
  items: Invitation[];
}

export interface CreatedInvitation {
  id: string;
  email: string;
  role: Role;
  /** Single-use secret; shown once and never retrievable again. */
  token: string;
  expires_at: string;
}

export interface InvitationPreview {
  email: string;
  role: Role;
  expires_at: string;
}
