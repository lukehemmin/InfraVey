'use client';

import Link from 'next/link';
import { useCallback, useMemo, useRef, useState } from 'react';
import { ApiError, clientApi } from '@/lib/client-api';
import {
  computeUsagePercent,
  credentialState,
  formatBitRate,
  formatBytes,
  formatDate,
  formatDateTime,
  formatPercent,
  sortSamplesChronologically,
  toBitsPerSecond,
  type SeriesPoint,
} from '@/lib/format';
import type { Messages } from '@/lib/i18n';
import type { Locale, MetricResolution, MetricSample, MetricsResponse, NodeItem } from '@/lib/types';
import { MetricChart } from './metric-chart';
import { usePreferences } from './preferences-provider';
import { StatusBadge } from './status-badge';
import { usePolling } from './use-polling';

/** Agent certificate status; the warning states use an icon and text, not color alone. */
function CredentialLine({ node, locale, messages }: { node: NodeItem; locale: Locale; messages: Messages }) {
  // Reference time fixed at mount; the 30-day warning window makes refresh precision irrelevant.
  const [nowMs] = useState(() => Date.now());
  const state = credentialState(node.agent, nowMs);
  if (state === 'none') return null;
  const expires = node.agent?.certificate_expires_at ?? null;
  const warn = state !== 'valid';
  let text: string;
  if (state === 'revoked') text = messages.certRevoked;
  else if (state === 'inactive') text = messages.certInactive;
  else text = (state === 'expiring' ? messages.certExpiringSoon : messages.certValidUntil).replace('{date}', formatDate(expires, locale));
  return (
    <p
      role={warn ? 'status' : undefined}
      className={`break-keep text-xs ${warn ? 'font-medium text-[var(--status-critical)]' : 'text-[var(--text-secondary)]'}`}
    >
      {warn ? <span aria-hidden="true">⚠ </span> : null}
      {messages.agentCertificate}: <span className="tabular-nums">{text}</span>
    </p>
  );
}

const WINDOWS = [5, 15, 60, 360, 1440, 10080, 43200] as const;
type WindowMinutes = (typeof WINDOWS)[number];

export function NodeDetailView({
  initialNode,
  initialMetrics,
  canManageAgents,
}: {
  initialNode: NodeItem;
  initialMetrics: MetricSample[] | null;
  canManageAgents: boolean;
}) {
  const { locale, messages } = usePreferences();
  const [node, setNode] = useState<NodeItem>(initialNode);
  const [samples, setSamples] = useState<MetricSample[] | null>(() => initialMetrics && sortSamplesChronologically(initialMetrics));
  const [windowMinutes, setWindowMinutes] = useState<WindowMinutes>(5);
  // The server-rendered first window (5 min) is always raw samples.
  const [resolution, setResolution] = useState<MetricResolution>('raw');
  // Summary tiles show the newest raw sample even when the charts show averages.
  const [latestRaw, setLatestRaw] = useState<MetricSample | null>(null);
  const [showTexture, setShowTexture] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [revoking, setRevoking] = useState(false);
  const [revokedNotice, setRevokedNotice] = useState<string | null>(null);

  const [pollError, setPollError] = useState<string | null>(null);
  // Only the most recent request may update state, so a slow background
  // refresh cannot overwrite a window the user selected afterwards.
  const requestSeq = useRef(0);

  const loadTelemetry = useCallback(
    async (minutes: WindowMinutes, background = false) => {
      const seq = ++requestSeq.current;
      if (!background) {
        setLoading(true);
        setError(null);
      }
      try {
        const base = `/nodes/${encodeURIComponent(node.id)}`;
        const [nodeRes, metricsRes, recentRes] = await Promise.all([
          clientApi<NodeItem>(base),
          clientApi<MetricsResponse>(`${base}/metrics?minutes=${minutes}`),
          minutes > 60 ? clientApi<MetricsResponse>(`${base}/metrics?minutes=1`) : Promise.resolve(null),
        ]);
        if (seq !== requestSeq.current) return;
        setNode(nodeRes);
        setSamples(sortSamplesChronologically(metricsRes.items));
        setResolution(metricsRes.resolution);
        setLatestRaw(recentRes ? (sortSamplesChronologically(recentRes.items).at(-1) ?? null) : null);
        setWindowMinutes(minutes);
        setPollError(null);
      } catch (err) {
        if (seq !== requestSeq.current) return;
        const message = err instanceof ApiError ? err.message : messages.errorUnexpected;
        if (background) setPollError(message);
        else setError(message);
      } finally {
        if (!background) setLoading(false);
      }
    },
    [node.id, messages.errorUnexpected],
  );

  usePolling(
    useCallback(async () => {
      if (loading || revoking) return;
      await loadTelemetry(windowMinutes, true);
    }, [loadTelemetry, windowMinutes, loading, revoking]),
  );

  async function handleRevoke() {
    if (!window.confirm(messages.revokeConfirm)) return;
    setRevoking(true);
    setError(null);
    setRevokedNotice(null);
    try {
      await clientApi<void>(`/agents/${encodeURIComponent(node.id)}/revoke`, { method: 'POST' });
      setRevokedNotice(messages.revokedMessage);
      await loadTelemetry(windowMinutes);
    } catch (err) {
      setError(err instanceof ApiError ? err.message : messages.errorUnexpected);
    } finally {
      setRevoking(false);
    }
  }

  const seriesData = useMemo(() => {
    const cpu: SeriesPoint[] = [];
    const memory: SeriesPoint[] = [];
    const disk: SeriesPoint[] = [];
    const rx: SeriesPoint[] = [];
    const tx: SeriesPoint[] = [];

    samples?.forEach((sample, index) => {
      const timestampMs = Date.parse(sample.recorded_at);
      if (Number.isNaN(timestampMs)) return;
      cpu.push({ index, recordedAt: sample.recorded_at, timestampMs, value: sample.cpu_percent });
      memory.push({
        index,
        recordedAt: sample.recorded_at,
        timestampMs,
        value: computeUsagePercent(sample.memory_used_bytes, sample.memory_total_bytes),
      });
      disk.push({
        index,
        recordedAt: sample.recorded_at,
        timestampMs,
        value: computeUsagePercent(sample.disk_used_bytes, sample.disk_total_bytes),
      });
      rx.push({ index, recordedAt: sample.recorded_at, timestampMs, value: toBitsPerSecond(sample.network_rx_bytes_per_second) });
      tx.push({ index, recordedAt: sample.recorded_at, timestampMs, value: toBitsPerSecond(sample.network_tx_bytes_per_second) });
    });

    return { cpu, memory, disk, rx, tx };
  }, [samples]);

  const latest = resolution === 'raw' ? samples?.at(-1) : latestRaw;
  const bucketNote =
    resolution === '1m' ? messages.perMinuteAverages : resolution === '1h' ? messages.perHourAverages : undefined;

  function labelForWindow(minutes: WindowMinutes): string {
    if (minutes === 5) return messages.window5m;
    if (minutes === 15) return messages.window15m;
    if (minutes === 60) return messages.window60m;
    if (minutes === 360) return messages.window360m;
    if (minutes === 1440) return messages.window1440m;
    if (minutes === 10080) return messages.window10080m;
    return messages.window43200m;
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-2">
          <Link href="/nodes" className="text-xs font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)]">
            ← {messages.backToNodes}
          </Link>
          <div className="flex flex-wrap items-center gap-3">
            <h1 className="text-2xl font-semibold tracking-tight text-[var(--text-primary)]">{node.name}</h1>
            <StatusBadge online={node.online} messages={messages} />
          </div>
          <p className="font-mono text-xs text-[var(--text-secondary)]">
            {node.hostname} · {node.os}/{node.arch} · {messages.lastSeen}:{' '}
            <span className="tabular-nums">
              {node.last_seen_at ? formatDateTime(node.last_seen_at, locale) : messages.neverSeen}
            </span>
          </p>
          <CredentialLine node={node} locale={locale} messages={messages} />
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => loadTelemetry(windowMinutes)}
            disabled={loading || revoking}
            className="rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] px-3 py-1.5 text-xs font-medium text-[var(--text-primary)] hover:bg-[var(--hover-wash)] disabled:opacity-60"
          >
            {loading ? messages.refreshing : messages.refresh}
          </button>
          {canManageAgents ? <button
            type="button"
            onClick={handleRevoke}
            disabled={revoking || loading || revokedNotice !== null}
            className="rounded-md border border-[var(--status-critical)] bg-[var(--surface-1)] px-3 py-1.5 text-xs font-medium text-[var(--status-critical)] hover:bg-[var(--hover-wash)] disabled:opacity-60"
          >
            {revoking ? messages.revokingNode : messages.revokeNode}
          </button> : null}
        </div>
      </div>

      {/* Capabilities */}
      <div className="flex flex-wrap items-center gap-2 text-xs">
        <span className="font-medium text-[var(--text-secondary)]">{messages.capabilities}:</span>
        {node.capabilities.length > 0 ? (
          node.capabilities.map((cap) => (
            <span
              key={cap}
              className="rounded border border-[var(--border-hairline)] bg-[var(--surface-1)] px-2 py-0.5 text-[var(--text-primary)]"
            >
              {cap}
            </span>
          ))
        ) : (
          <span className="text-[var(--text-secondary)]">{messages.noCapabilities}</span>
        )}
      </div>

      {revokedNotice ? (
        <div role="status" className="rounded-md border border-[var(--status-good)] bg-[var(--surface-1)] px-4 py-3 text-sm text-[var(--text-primary)]">
          {revokedNotice}
        </div>
      ) : null}

      {error || !samples ? (
        <div role="alert" className="rounded-md border border-[var(--status-critical)] bg-[var(--surface-1)] px-4 py-3 text-sm text-[var(--text-primary)]">
          {error ?? messages.errorUnexpected}
        </div>
      ) : null}
      {pollError && !error ? (
        <div role="status" className="rounded-md border border-[var(--status-critical)] bg-[var(--surface-1)] px-4 py-3 text-sm text-[var(--text-primary)]">
          <span aria-hidden="true">⚠ </span>
          {messages.autoRefreshFailed.replace('{error}', pollError)}
        </div>
      ) : null}

      {/* Single left-aligned filter row scoping all charts below */}
      <div className="flex flex-wrap items-center justify-between gap-3 border-y border-[var(--border-hairline)] py-3">
        <div className="flex flex-wrap items-center gap-3">
          <span className="text-xs font-medium text-[var(--text-secondary)]">{messages.metricsWindowLabel}</span>
          <div className="inline-flex flex-wrap rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] p-0.5 text-xs">
            {WINDOWS.map((minutes) => (
              <button
                key={minutes}
                type="button"
                onClick={() => loadTelemetry(minutes)}
                disabled={loading || revoking}
                aria-pressed={windowMinutes === minutes}
                className={`whitespace-nowrap rounded px-2.5 py-1 font-medium ${
                  windowMinutes === minutes
                    ? 'bg-[var(--surface-2)] text-[var(--text-primary)]'
                    : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
                }`}
              >
                {labelForWindow(minutes)}
              </button>
            ))}
          </div>
        </div>

        <label className="inline-flex items-center gap-2 text-xs text-[var(--text-secondary)]">
          <input
            type="checkbox"
            checked={showTexture}
            onChange={(event) => setShowTexture(event.target.checked)}
            className="rounded border-[var(--border-hairline)]"
          />
          <span>{messages.textureLabel}</span>
        </label>
      </div>

      {/* Latest summary tiles (proportional figures, real data or em-dash when null) */}
      <div className={`grid grid-cols-2 gap-4 lg:grid-cols-4 transition-opacity ${loading ? 'opacity-60' : ''}`}>
        <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-1)] p-4">
          <p className="text-xs text-[var(--text-secondary)]">{messages.cpuUsage}</p>
          <p className="mt-1.5 text-2xl font-semibold text-[var(--text-primary)]">
            {latest ? formatPercent(latest.cpu_percent, locale) : messages.unavailableValue}
          </p>
        </div>
        <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-1)] p-4">
          <p className="text-xs text-[var(--text-secondary)]">{messages.memoryUsage}</p>
          <p className="mt-1.5 text-2xl font-semibold text-[var(--text-primary)]">
            {latest
              ? formatPercent(computeUsagePercent(latest.memory_used_bytes, latest.memory_total_bytes), locale)
              : messages.unavailableValue}
          </p>
          {latest && latest.memory_used_bytes !== null && latest.memory_total_bytes !== null ? (
            <p className="mt-0.5 text-xs tabular-nums text-[var(--text-secondary)]">
              {formatBytes(latest.memory_used_bytes, locale)} / {formatBytes(latest.memory_total_bytes, locale)}
            </p>
          ) : null}
        </div>
        <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-1)] p-4">
          <p className="text-xs text-[var(--text-secondary)]">{messages.diskUsage}</p>
          <p className="mt-1.5 text-2xl font-semibold text-[var(--text-primary)]">
            {latest
              ? formatPercent(computeUsagePercent(latest.disk_used_bytes, latest.disk_total_bytes), locale)
              : messages.unavailableValue}
          </p>
          {latest && latest.disk_used_bytes !== null && latest.disk_total_bytes !== null ? (
            <p className="mt-0.5 text-xs tabular-nums text-[var(--text-secondary)]">
              {formatBytes(latest.disk_used_bytes, locale)} / {formatBytes(latest.disk_total_bytes, locale)}
            </p>
          ) : null}
        </div>
        <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-1)] p-4">
          <p className="text-xs text-[var(--text-secondary)]">{messages.networkRates}</p>
          <p className="mt-1.5 text-sm font-semibold tabular-nums text-[var(--text-primary)]">
            RX {latest ? formatBitRate(toBitsPerSecond(latest.network_rx_bytes_per_second), locale) : messages.unavailableValue}
          </p>
          <p className="text-sm font-semibold tabular-nums text-[var(--text-secondary)]">
            TX {latest ? formatBitRate(toBitsPerSecond(latest.network_tx_bytes_per_second), locale) : messages.unavailableValue}
          </p>
        </div>
      </div>

      {!samples ? null : samples.length === 0 ? (
        <div className="rounded-lg border border-dashed border-[var(--border-hairline)] bg-[var(--surface-1)] p-8 text-center text-sm text-[var(--text-secondary)]">
          {messages.noMetrics}
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
          <MetricChart
            subtitle={bucketNote}
            title={messages.cpuUsage}
            series={[{ id: 'cpu', label: messages.cpuUsage, colorVar: '--series-1', points: seriesData.cpu }]}
            isPercent
            formatValue={(v) => formatPercent(v, locale)}
            locale={locale}
            messages={messages}
            loading={loading}
            showTexture={showTexture}
          />
          <MetricChart
            subtitle={bucketNote}
            title={messages.memoryUsage}
            series={[{ id: 'memory', label: messages.memoryUsage, colorVar: '--series-1', points: seriesData.memory }]}
            isPercent
            formatValue={(v) => formatPercent(v, locale)}
            locale={locale}
            messages={messages}
            loading={loading}
            showTexture={showTexture}
          />
          <MetricChart
            subtitle={bucketNote}
            title={messages.diskUsage}
            series={[{ id: 'disk', label: messages.diskUsage, colorVar: '--series-1', points: seriesData.disk }]}
            isPercent
            formatValue={(v) => formatPercent(v, locale)}
            locale={locale}
            messages={messages}
            loading={loading}
            showTexture={showTexture}
          />
          <MetricChart
            subtitle={bucketNote}
            title={messages.networkRates}
            series={[
              { id: 'rx', label: messages.networkRx, colorVar: '--series-1', points: seriesData.rx },
              { id: 'tx', label: messages.networkTx, colorVar: '--series-2', points: seriesData.tx },
            ]}
            isPercent={false}
            formatValue={(v) => formatBitRate(v, locale)}
            locale={locale}
            messages={messages}
            loading={loading}
            showTexture={showTexture}
          />
        </div>
      )}
    </div>
  );
}
