import type { AgentInfo, Locale, MetricSample } from './types';

export type CredentialState = 'none' | 'revoked' | 'inactive' | 'expiring' | 'valid';

/** Automatic renewal starts months ahead, so under 30 days left means it is failing. */
export const CERT_WARNING_DAYS = 30;

export function credentialState(agent: AgentInfo | null, nowMs: number): CredentialState {
  if (!agent) return 'none';
  if (agent.revoked) return 'revoked';
  const expires = agent.certificate_expires_at ? Date.parse(agent.certificate_expires_at) : Number.NaN;
  if (Number.isNaN(expires) || expires <= nowMs) return 'inactive';
  return expires - nowMs < CERT_WARNING_DAYS * 86_400_000 ? 'expiring' : 'valid';
}

export interface SeriesPoint {
  index: number;
  recordedAt: string;
  timestampMs: number;
  value: number | null;
}

export interface SeriesSegment {
  points: { index: number; timestampMs: number; value: number }[];
}

export function formatBytes(bytes: number | null, locale: Locale): string {
  if (bytes === null || !Number.isFinite(bytes)) return '—';
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'];
  let value = bytes;
  let unitIndex = 0;
  while (Math.abs(value) >= 1024 && unitIndex < units.length - 1) {
    value /= 1024;
    unitIndex += 1;
  }
  const formatter = new Intl.NumberFormat(locale === 'ko' ? 'ko-KR' : 'en-US', {
    maximumFractionDigits: value >= 100 || unitIndex === 0 ? 0 : 1,
  });
  return `${formatter.format(value)} ${units[unitIndex]}`;
}

export function formatPercent(value: number | null, locale: Locale): string {
  if (value === null || !Number.isFinite(value)) return '—';
  const formatter = new Intl.NumberFormat(locale === 'ko' ? 'ko-KR' : 'en-US', {
    minimumFractionDigits: 1,
    maximumFractionDigits: 1,
  });
  return `${formatter.format(value)}%`;
}

export function formatDateTime(iso: string | null, locale: Locale): string {
  if (!iso) return '—';
  const ms = Date.parse(iso);
  if (Number.isNaN(ms)) return iso;
  return new Intl.DateTimeFormat(locale === 'ko' ? 'ko-KR' : 'en-US', {
    timeZone: 'UTC',
    timeZoneName: 'short',
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  }).format(new Date(ms));
}

/** Calendar date with year, for dates that can be months or years away. */
export function formatDate(iso: string | null, locale: Locale): string {
  if (!iso) return '—';
  const ms = Date.parse(iso);
  if (Number.isNaN(ms)) return iso;
  return new Intl.DateTimeFormat(locale === 'ko' ? 'ko-KR' : 'en-US', {
    timeZone: 'UTC',
    timeZoneName: 'short',
    year: 'numeric',
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  }).format(new Date(ms));
}

/** Axis label; spans longer than ~a day add the date so midnight is not ambiguous. */
export function formatTimeTick(ms: number, locale: Locale, spanMs = 0): string {
  const long = spanMs > 20 * 3_600_000;
  return new Intl.DateTimeFormat(locale === 'ko' ? 'ko-KR' : 'en-US', {
    timeZone: 'UTC',
    ...(long ? { month: 'short', day: 'numeric' } : {}),
    hour: '2-digit',
    minute: '2-digit',
    ...(spanMs <= 2 * 3_600_000 ? { second: '2-digit' } : {}),
  }).format(new Date(ms));
}

/** Network rate in bits per second with decimal (SI) prefixes, as NICs are rated. */
export function formatBitRate(bitsPerSecond: number | null, locale: Locale): string {
  if (bitsPerSecond === null || !Number.isFinite(bitsPerSecond) || bitsPerSecond < 0) return '—';
  const units = ['bit/s', 'kbit/s', 'Mbit/s', 'Gbit/s', 'Tbit/s'];
  let value = bitsPerSecond;
  let unitIndex = 0;
  while (value >= 1000 && unitIndex < units.length - 1) {
    value /= 1000;
    unitIndex += 1;
  }
  const formatter = new Intl.NumberFormat(locale === 'ko' ? 'ko-KR' : 'en-US', {
    maximumFractionDigits: value >= 100 || unitIndex === 0 ? 0 : 1,
  });
  return `${formatter.format(value)} ${units[unitIndex]}`;
}

/** Bytes per second from the API to bits per second for display. */
export function toBitsPerSecond(bytesPerSecond: number | null): number | null {
  return bytesPerSecond === null || !Number.isFinite(bytesPerSecond) ? null : bytesPerSecond * 8;
}

export function computeUsagePercent(used: number | null, total: number | null): number | null {
  if (used === null || total === null || !Number.isFinite(used) || !Number.isFinite(total) || total <= 0 || used < 0 || used > total) return null;
  return (used / total) * 100;
}

/**
 * Splits a chronologically sorted series into contiguous non-null segments,
 * adding an intentional gap whenever an entry is null or whenever the interval
 * exceeds 2.5x the median positive sampling cadence (min 90s).
 */
export function buildSegments(points: SeriesPoint[]): SeriesSegment[] {
  const validIntervals: number[] = [];
  for (let i = 1; i < points.length; i += 1) {
    const dt = points[i].timestampMs - points[i - 1].timestampMs;
    if (dt > 0) validIntervals.push(dt);
  }
  validIntervals.sort((a, b) => a - b);
  const medianDt = validIntervals.length > 0 ? validIntervals[Math.floor(validIntervals.length / 2)] : 0;
  const gapThresholdMs = Math.max(90_000, medianDt * 2.5);

  const segments: SeriesSegment[] = [];
  let current: SeriesSegment['points'] = [];

  for (let i = 0; i < points.length; i += 1) {
    const pt = points[i];
    if (pt.value === null || !Number.isFinite(pt.value)) {
      if (current.length > 0) {
        segments.push({ points: current });
        current = [];
      }
      continue;
    }
    const prev = current[current.length - 1];
    if (prev && pt.timestampMs - prev.timestampMs > gapThresholdMs) {
      segments.push({ points: current });
      current = [];
    }
    current.push({ index: pt.index, timestampMs: pt.timestampMs, value: pt.value });
  }
  if (current.length > 0) {
    segments.push({ points: current });
  }
  return segments;
}

export function sortSamplesChronologically(items: MetricSample[]): MetricSample[] {
  return [...items].sort((a, b) => Date.parse(a.recorded_at) - Date.parse(b.recorded_at));
}

export function computeNiceMax(maxObserved: number, isPercent: boolean): number {
  if (isPercent) return 100;
  if (!Number.isFinite(maxObserved) || maxObserved <= 0) return 1000;
  const magnitude = Math.pow(10, Math.floor(Math.log10(maxObserved)));
  const normalized = maxObserved / magnitude;
  const factor = normalized <= 1 ? 1 : normalized <= 2 ? 2 : normalized <= 5 ? 5 : 10;
  return factor * magnitude;
}
