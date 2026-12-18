import { AppShell } from '@/components/app-shell';
import { FleetDashboard } from '@/components/fleet-dashboard';
import { serverCoreFetch } from '@/lib/server-core';
import { requireAuthenticatedUser } from '@/lib/session-guard';
import type { NodesResponse } from '@/lib/types';

export const dynamic = 'force-dynamic';

export default async function OverviewPage() {
  const { user, locale, theme } = await requireAuthenticatedUser();
  const nodesRes = await serverCoreFetch<NodesResponse>('/nodes');

  return (
    <AppShell user={user} initialLocale={locale} initialTheme={theme}>
      <FleetDashboard
        mode="overview"
        initiallyUnavailable={!nodesRes.ok}
        initialNodes={nodesRes.ok ? nodesRes.data.items : []}
        initialCursor={nodesRes.ok ? nodesRes.data.next_cursor : undefined}
      />
    </AppShell>
  );
}
