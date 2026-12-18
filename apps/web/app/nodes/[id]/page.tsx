import Link from 'next/link';
import { AppShell } from '@/components/app-shell';
import { NodeDetailView } from '@/components/node-detail-view';
import { getMessages } from '@/lib/i18n';
import { serverCoreFetch } from '@/lib/server-core';
import { requireAuthenticatedUser } from '@/lib/session-guard';
import type { MetricsResponse, NodeItem } from '@/lib/types';

export const dynamic = 'force-dynamic';

export default async function NodeDetailPage({ params }: { params: Promise<{ id: string }> }) {
  const { user, locale, theme } = await requireAuthenticatedUser();
  const { id } = await params;
  const encodedId = encodeURIComponent(id);

  const [nodeRes, metricsRes] = await Promise.all([
    serverCoreFetch<NodeItem>(`/nodes/${encodedId}`),
    serverCoreFetch<MetricsResponse>(`/nodes/${encodedId}/metrics?minutes=5`),
  ]);

  const messages = getMessages(locale);

  return (
    <AppShell user={user} initialLocale={locale} initialTheme={theme}>
      {nodeRes.ok ? (
        <NodeDetailView
          initialNode={nodeRes.data}
          initialMetrics={metricsRes.ok ? metricsRes.data.items : null}
          canManageAgents={user.role === 'owner' || user.role === 'administrator'}
        />
      ) : (
        <div className="space-y-4 rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-1)] p-6">
          <p className="text-sm text-[var(--text-primary)]">{messages.nodeNotFound}</p>
          <Link href="/nodes" className="text-xs font-medium text-[var(--series-1)] hover:underline">
            ← {messages.backToNodes}
          </Link>
        </div>
      )}
    </AppShell>
  );
}
