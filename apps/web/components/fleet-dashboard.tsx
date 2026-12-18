'use client';

import Link from 'next/link';
import { useCallback, useMemo, useRef, useState } from 'react';
import { ApiError, clientApi } from '@/lib/client-api';
import { formatDateTime } from '@/lib/format';
import type { NodeItem, NodesResponse } from '@/lib/types';
import { usePreferences } from './preferences-provider';
import { StatusBadge } from './status-badge';
import { usePolling } from './use-polling';

type StatusFilter = 'all' | 'online' | 'offline';

const DEFAULT_PAGE = 50;
const MAX_PAGE = 200;

export function FleetDashboard({
  initialNodes,
  initialCursor,
  initiallyUnavailable = false,
  mode,
}: {
  initialNodes: NodeItem[];
  initialCursor?: string;
  initiallyUnavailable?: boolean;
  mode: 'overview' | 'list';
}) {
  const { locale, messages } = usePreferences();
  const [nodes, setNodes] = useState<NodeItem[] | null>(initiallyUnavailable ? null : initialNodes);
  const [nextCursor, setNextCursor] = useState<string | undefined>(initialCursor);
  const [filter, setFilter] = useState<StatusFilter>('all');
  const [search, setSearch] = useState('');
  const [loading, setLoading] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const [pollError, setPollError] = useState<string | null>(null);
  // Only the most recent request may update the list, so a background
  // refresh that resolves late cannot drop pages loaded in the meantime.
  const requestSeq = useRef(0);
  const loadedCount = nodes?.length ?? 0;

  const refresh = useCallback(async () => {
    const seq = ++requestSeq.current;
    setLoading(true);
    setError(null);
    try {
      const res = await clientApi<NodesResponse>('/nodes');
      if (seq !== requestSeq.current) return;
      setNodes(res.items);
      setNextCursor(res.next_cursor);
      setPollError(null);
    } catch (err) {
      if (seq === requestSeq.current) setError(err instanceof ApiError ? err.message : messages.errorUnexpected);
    } finally {
      setLoading(false);
    }
  }, [messages.errorUnexpected]);

  const loadMore = useCallback(async () => {
    if (!nextCursor) return;
    const seq = ++requestSeq.current;
    setLoadingMore(true);
    setError(null);
    try {
      const res = await clientApi<NodesResponse>(`/nodes?cursor=${encodeURIComponent(nextCursor)}`);
      if (seq !== requestSeq.current) return;
      setNodes((prev) => {
        const unique = new Map((prev ?? []).map((item) => [item.id, item]));
        for (const item of res.items) unique.set(item.id, item);
        return [...unique.values()];
      });
      setNextCursor(res.next_cursor);
    } catch (err) {
      if (seq === requestSeq.current) setError(err instanceof ApiError ? err.message : messages.errorUnexpected);
    } finally {
      setLoadingMore(false);
    }
  }, [nextCursor, messages.errorUnexpected]);

  // Re-reads as many nodes as are currently loaded, so status stays current
  // for every visible row, not only the first page.
  usePolling(
    useCallback(async () => {
      if (loading || loadingMore) return;
      const seq = ++requestSeq.current;
      const want = Math.max(loadedCount, DEFAULT_PAGE);
      try {
        const collected: NodeItem[] = [];
        let cursor: string | undefined;
        do {
          const limit = Math.min(MAX_PAGE, want - collected.length);
          const res = await clientApi<NodesResponse>(
            `/nodes?limit=${limit}${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`,
          );
          collected.push(...res.items);
          cursor = res.next_cursor;
        } while (cursor && collected.length < want);
        if (seq !== requestSeq.current) return;
        setNodes(collected);
        setNextCursor(cursor);
        setPollError(null);
      } catch (err) {
        if (seq === requestSeq.current) setPollError(err instanceof ApiError ? err.message : messages.errorUnexpected);
      }
    }, [loading, loadingMore, loadedCount, messages.errorUnexpected]),
  );

  const counts = useMemo(() => {
    let online = 0;
    if (!nodes) return null;
    for (const node of nodes) {
      if (node.online) online += 1;
    }
    return { total: nodes.length, online, offline: nodes.length - online };
  }, [nodes]);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return (nodes ?? []).filter((node) => {
      if (filter === 'online' && !node.online) return false;
      if (filter === 'offline' && node.online) return false;
      if (!q) return true;
      return (
        node.name.toLowerCase().includes(q) ||
        node.hostname.toLowerCase().includes(q) ||
        node.os.toLowerCase().includes(q) ||
        node.arch.toLowerCase().includes(q)
      );
    });
  }, [nodes, filter, search]);

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-[var(--text-primary)]">
            {mode === 'overview' ? messages.overviewTitle : messages.nodesTitle}
          </h1>
          <p className="mt-1 text-sm text-[var(--text-secondary)]">
            {mode === 'overview' ? messages.overviewSubtitle : messages.nodesSubtitle}
          </p>
        </div>
        <button
          type="button"
          onClick={refresh}
          disabled={loading || loadingMore}
          className="rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] px-3 py-1.5 text-sm font-medium text-[var(--text-primary)] hover:bg-[var(--hover-wash)] disabled:opacity-60"
        >
          {loading ? messages.refreshing : messages.refresh}
        </button>
      </div>

      {/* Stat tiles: proportional figures, no pie/donut for 2-state counts */}
      {counts ? <div className={`grid grid-cols-1 gap-4 sm:grid-cols-3 transition-opacity ${loading ? 'opacity-60' : ''}`}>
        <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-1)] p-4">
          <p className="text-xs font-medium text-[var(--text-secondary)]">{nextCursor ? messages.loadedNodesLabel : messages.totalNodes}</p>
          <p className="mt-2 text-3xl font-semibold tracking-tight text-[var(--text-primary)]">{counts.total}</p>
        </div>
        <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-1)] p-4">
          <p className="flex items-center gap-1.5 text-xs font-medium text-[var(--text-secondary)]">
            <span aria-hidden="true" className="inline-block h-2 w-2 rounded-full bg-[var(--status-good)]" />
            <span>{messages.onlineNodes}</span>
          </p>
          <p className="mt-2 text-3xl font-semibold tracking-tight text-[var(--text-primary)]">{counts.online}</p>
        </div>
        <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-1)] p-4">
          <p className="flex items-center gap-1.5 text-xs font-medium text-[var(--text-secondary)]">
            <span aria-hidden="true" className="inline-block h-2 w-2 rounded-full bg-[var(--status-critical)]" />
            <span>{messages.offlineNodes}</span>
          </p>
          <p className="mt-2 text-3xl font-semibold tracking-tight text-[var(--text-primary)]">{counts.offline}</p>
        </div>
      </div> : null}
      {nextCursor && counts ? <p className="text-xs text-[var(--text-secondary)]">{messages.partialInventory}</p> : null}

      {/* Single left-aligned filter row above the table */}
      <div className="flex flex-wrap items-center gap-3">
        <div className="inline-flex rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] p-0.5 text-xs">
          {(['all', 'online', 'offline'] as const).map((option) => (
            <button
              key={option}
              type="button"
              onClick={() => setFilter(option)}
              aria-pressed={filter === option}
              className={`rounded px-3 py-1 font-medium ${
                filter === option
                  ? 'bg-[var(--surface-2)] text-[var(--text-primary)]'
                  : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
              }`}
            >
              {option === 'all'
                ? messages.filterAll
                : option === 'online'
                  ? messages.filterOnline
                  : messages.filterOffline}
            </button>
          ))}
        </div>

        <input
          type="search"
          value={search}
          onChange={(event) => setSearch(event.target.value)}
          placeholder={messages.searchPlaceholder}
          aria-label={messages.searchPlaceholder}
          className="w-full max-w-xs rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] px-3 py-1.5 text-sm text-[var(--text-primary)] placeholder:text-[var(--text-secondary)]"
        />
      </div>

      {error || !nodes ? (
        <div role="alert" className="rounded-md border border-[var(--status-critical)] bg-[var(--surface-1)] px-4 py-3 text-sm text-[var(--text-primary)]">
          {error ?? messages.errorUnexpected}
        </div>
      ) : null}
      {pollError && !error && nodes ? (
        <div role="status" className="rounded-md border border-[var(--status-critical)] bg-[var(--surface-1)] px-4 py-3 text-sm text-[var(--text-primary)]">
          <span aria-hidden="true">⚠ </span>
          {messages.autoRefreshFailed.replace('{error}', pollError)}
        </div>
      ) : null}

      {!nodes || loading || loadingMore ? null : nodes.length === 0 ? (
        <div className="rounded-lg border border-dashed border-[var(--border-hairline)] bg-[var(--surface-1)] p-8 text-center text-sm text-[var(--text-secondary)]">
          <p>{messages.emptyNodes}</p>
          <Link
            href="/settings"
            className="mt-3 inline-block rounded-md bg-[var(--series-1)] px-3 py-1.5 text-xs font-medium text-[var(--accent-ink)]"
          >
            {messages.navSettings}
          </Link>
        </div>
      ) : filtered.length === 0 ? (
        <div className="rounded-lg border border-dashed border-[var(--border-hairline)] bg-[var(--surface-1)] p-8 text-center text-sm text-[var(--text-secondary)]">
          {messages.emptyFilteredNodes}
        </div>
      ) : (
        <div className={`overflow-x-auto rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-1)] transition-opacity ${loading ? 'opacity-60' : ''}`}>
          <table className="w-full border-collapse text-left text-sm">
            <thead className="border-b border-[var(--border-hairline)] bg-[var(--surface-2)] text-xs font-medium text-[var(--text-secondary)]">
              <tr>
                <th className="px-4 py-3">{messages.nodeColumn}</th>
                <th className="px-4 py-3">{messages.statusColumn}</th>
                <th className="px-4 py-3">{messages.hostColumn}</th>
                <th className="px-4 py-3">{messages.platformColumn}</th>
                <th className="px-4 py-3">{messages.capabilitiesColumn}</th>
                <th className="px-4 py-3 text-right">{messages.lastSeenColumn}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[var(--border-hairline)]">
              {filtered.map((node) => (
                <tr key={node.id} className="hover:bg-[var(--hover-wash)]">
                  <td className="px-4 py-3 font-medium text-[var(--text-primary)]">
                    <Link href={`/nodes/${encodeURIComponent(node.id)}`} className="hover:underline">
                      {node.name}
                    </Link>
                  </td>
                  <td className="px-4 py-3">
                    <StatusBadge online={node.online} messages={messages} />
                  </td>
                  <td className="px-4 py-3 font-mono text-xs text-[var(--text-secondary)]">{node.hostname}</td>
                  <td className="px-4 py-3 text-xs text-[var(--text-secondary)]">
                    {node.os} / {node.arch}
                  </td>
                  <td className="px-4 py-3">
                    {node.capabilities.length > 0 ? (
                      <div className="flex flex-wrap gap-1">
                        {node.capabilities.map((cap) => (
                          <span
                            key={cap}
                            className="rounded border border-[var(--border-hairline)] bg-[var(--surface-2)] px-1.5 py-0.5 text-[11px] text-[var(--text-secondary)]"
                          >
                            {cap}
                          </span>
                        ))}
                      </div>
                    ) : (
                      <span className="text-xs text-[var(--text-secondary)]">{messages.noCapabilities}</span>
                    )}
                  </td>
                  <td className="px-4 py-3 text-right text-xs tabular-nums text-[var(--text-secondary)]">
                    {node.last_seen_at ? formatDateTime(node.last_seen_at, locale) : messages.neverSeen}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {nextCursor ? (
        <div className="flex justify-center">
          <button
            type="button"
            onClick={loadMore}
            disabled={loadingMore || loading}
            className="rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] px-4 py-2 text-sm font-medium text-[var(--text-primary)] hover:bg-[var(--hover-wash)] disabled:opacity-60"
          >
            {loadingMore ? messages.submitting : messages.loadMore}
          </button>
        </div>
      ) : null}
    </div>
  );
}
