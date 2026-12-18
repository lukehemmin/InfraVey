import { AppShell } from '@/components/app-shell';
import { MembersReadOnly, MembersView } from '@/components/members-view';
import { canManageMembers } from '@/lib/invite-link';
import { serverCoreFetch } from '@/lib/server-core';
import { requireAuthenticatedUser } from '@/lib/session-guard';
import type { InvitationsResponse, MembersResponse } from '@/lib/types';

export const dynamic = 'force-dynamic';

export default async function MembersPage() {
  const { user, locale, theme } = await requireAuthenticatedUser();
  if (!canManageMembers(user.role)) {
    return (
      <AppShell user={user} initialLocale={locale} initialTheme={theme}>
        <MembersReadOnly />
      </AppShell>
    );
  }
  const [membersRes, invitationsRes] = await Promise.all([
    serverCoreFetch<MembersResponse>('/members'),
    serverCoreFetch<InvitationsResponse>('/invitations'),
  ]);
  return (
    <AppShell user={user} initialLocale={locale} initialTheme={theme}>
      <MembersView
        initialMembers={membersRes.ok ? membersRes.data : null}
        initialInvitations={invitationsRes.ok ? invitationsRes.data.items : []}
        initialError={!membersRes.ok || !invitationsRes.ok}
      />
    </AppShell>
  );
}
