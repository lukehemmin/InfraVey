import test from 'node:test';
import assert from 'node:assert/strict';
import {
  buildSegments,
  computeNiceMax,
  computeUsagePercent,
  formatBitRate,
  formatBytes,
  formatPercent,
  formatTimeTick,
  toBitsPerSecond,
  sortSamplesChronologically,
} from '../lib/format.ts';

test('buildSegments splits on null samples and large time gaps without fabricating points', () => {
  const base = Date.parse('2026-12-18T10:00:00Z');
  const points = [
    { index: 0, recordedAt: new Date(base).toISOString(), timestampMs: base, value: 12 },
    { index: 1, recordedAt: new Date(base + 15_000).toISOString(), timestampMs: base + 15_000, value: 18 },
    { index: 2, recordedAt: new Date(base + 30_000).toISOString(), timestampMs: base + 30_000, value: null },
    { index: 3, recordedAt: new Date(base + 45_000).toISOString(), timestampMs: base + 45_000, value: 25 },
    { index: 4, recordedAt: new Date(base + 300_000).toISOString(), timestampMs: base + 300_000, value: 30 },
  ];

  const segments = buildSegments(points);
  assert.equal(segments.length, 3);
  assert.deepEqual(
    segments.map((seg) => seg.points.map((p) => p.value)),
    [[12, 18], [25], [30]],
  );
});

test('computeUsagePercent returns null when total is zero or fields are null', () => {
  assert.equal(computeUsagePercent(null, 100), null);
  assert.equal(computeUsagePercent(50, null), null);
  assert.equal(computeUsagePercent(50, 0), null);
  assert.equal(computeUsagePercent(50, 200), 25);
});

test('formatBytes and formatPercent render em-dash for unavailable null fields', () => {
  assert.equal(formatBytes(null, 'en'), '—');
  assert.equal(formatPercent(null, 'ko'), '—');
  assert.equal(formatBytes(1024, 'en'), '1 KiB');
  assert.equal(formatPercent(42.5, 'en'), '42.5%');
});

test('sortSamplesChronologically orders unsorted samples ascending', () => {
  const sorted = sortSamplesChronologically([
    {
      recorded_at: '2026-12-18T10:02:00Z',
      cpu_percent: 20,
      memory_total_bytes: null,
      memory_used_bytes: null,
      disk_total_bytes: null,
      disk_used_bytes: null,
      network_rx_bytes: null,
      network_tx_bytes: null,
    },
    {
      recorded_at: '2026-12-18T10:01:00Z',
      cpu_percent: 10,
      memory_total_bytes: null,
      memory_used_bytes: null,
      disk_total_bytes: null,
      disk_used_bytes: null,
      network_rx_bytes: null,
      network_tx_bytes: null,
    },
  ]);
  assert.deepEqual(
    sorted.map((s) => s.cpu_percent),
    [10, 20],
  );
  assert.equal(computeNiceMax(340, false), 500);
  assert.equal(computeNiceMax(12, true), 100);
});

test('credentialState flags revoked, missing and soon-expiring agent certificates', async () => {
  const { credentialState } = await import('../lib/format.ts');
  const now = Date.parse('2026-12-18T00:00:00Z');
  const day = 86_400_000;
  const at = (ms) => new Date(ms).toISOString();
  assert.equal(credentialState(null, now), 'none');
  assert.equal(credentialState({ revoked: true, certificate_expires_at: null }, now), 'revoked');
  assert.equal(credentialState({ revoked: false, certificate_expires_at: null }, now), 'inactive');
  assert.equal(credentialState({ revoked: false, certificate_expires_at: at(now - 1) }, now), 'inactive');
  assert.equal(credentialState({ revoked: false, certificate_expires_at: at(now + 29 * day) }, now), 'expiring');
  assert.equal(credentialState({ revoked: false, certificate_expires_at: at(now + 200 * day) }, now), 'valid');
});

test('formatDate includes the year so far-off expiry dates are unambiguous', async () => {
  const { formatDate } = await import('../lib/format.ts');
  assert.match(formatDate('2027-12-18T11:45:30Z', 'en'), /2027/);
  assert.match(formatDate('2027-12-18T11:45:30Z', 'ko'), /2027/);
  assert.equal(formatDate(null, 'en'), '—');
});

test('network rates are shown in SI bits per second and never invent a value', () => {
  assert.equal(formatBitRate(toBitsPerSecond(125_000), 'en'), '1 Mbit/s');
  assert.equal(formatBitRate(toBitsPerSecond(0), 'en'), '0 bit/s', 'a measured idle link is 0, not unavailable');
  assert.equal(formatBitRate(999, 'en'), '999 bit/s');
  assert.equal(formatBitRate(1_250_000_000, 'en'), '1.3 Gbit/s');
  assert.equal(toBitsPerSecond(null), null);
  assert.equal(formatBitRate(null, 'en'), '—');
  assert.equal(formatBitRate(-1, 'en'), '—');
});

test('time ticks include the date for multi-day windows and seconds for short ones', () => {
  const ms = Date.parse('2026-12-18T13:05:09Z');
  assert.match(formatTimeTick(ms, 'en', 5 * 60_000), /05:09/);
  assert.doesNotMatch(formatTimeTick(ms, 'en', 6 * 3_600_000), /Dec|:09/);
  assert.match(formatTimeTick(ms, 'en', 7 * 86_400_000), /Dec 18/);
});
