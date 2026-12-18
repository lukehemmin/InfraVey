-- Network byte deltas measured by the agent per interface (reset-safe), so
-- Core never infers a rate from summed cumulative counters.
ALTER TABLE metrics_raw
  ADD COLUMN network_rx_delta_bytes bigint CHECK (network_rx_delta_bytes >= 0),
  ADD COLUMN network_tx_delta_bytes bigint CHECK (network_tx_delta_bytes >= 0),
  ADD COLUMN network_delta_ms integer CHECK (network_delta_ms BETWEEN 1 AND 60000),
  ADD CONSTRAINT metrics_raw_network_delta_complete CHECK (
    (network_rx_delta_bytes IS NULL) = (network_tx_delta_bytes IS NULL)
    AND (network_rx_delta_bytes IS NULL) = (network_delta_ms IS NULL));

-- 1-minute buckets are aggregated from metrics_raw; 1-hour buckets from the
-- 1-minute ones. Counts let coarser buckets weight averages exactly, and a
-- bucket with no measurement keeps a NULL average instead of a 0.
CREATE TABLE metric_buckets (
  organization_id uuid NOT NULL,
  node_id uuid NOT NULL,
  step_seconds integer NOT NULL CHECK (step_seconds IN (60, 3600)),
  bucket_start timestamptz NOT NULL,
  sample_count integer NOT NULL CHECK (sample_count > 0),
  cpu_count integer NOT NULL,
  cpu_avg double precision,
  cpu_max double precision,
  memory_count integer NOT NULL,
  memory_used_avg double precision,
  memory_total_max bigint,
  disk_count integer NOT NULL,
  disk_used_avg double precision,
  disk_total_max bigint,
  -- Bytes moved and the seconds those deltas cover; rate = bytes / seconds.
  network_rx_bytes double precision NOT NULL,
  network_tx_bytes double precision NOT NULL,
  network_seconds double precision NOT NULL,
  PRIMARY KEY (node_id, step_seconds, bucket_start),
  FOREIGN KEY (organization_id, node_id) REFERENCES nodes(organization_id, id)
);
CREATE INDEX metric_buckets_expiry ON metric_buckets(step_seconds, bucket_start);

-- Raw samples before done_until have been folded into buckets. The rollup
-- re-reads a short margin before it, because samples can commit late.
CREATE TABLE metric_rollup_state (
  singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
  done_until timestamptz NOT NULL
);
