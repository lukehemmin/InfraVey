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
  network_rx_bytes: number | null;
  network_tx_bytes: number | null;
}

export interface MetricsResponse {
  items: MetricSample[];
}

export interface EnrollmentTokenResponse {
  token: string;
  expires_at: string;
}
