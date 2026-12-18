'use client';

import { useState } from 'react';
import { ApiError, clientApi } from '@/lib/client-api';
import { formatDateTime } from '@/lib/format';
import { fill, roleName } from '@/lib/i18n';
import { buildInviteLink } from '@/lib/invite-link';
import type { CreatedInvitation, Invitation, InvitationsResponse, Member, MembersResponse, Role } from '@/lib/types';
import { usePreferences } from './preferences-provider';

const inputClass =
  'mt-1.5 w-full rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] px-3 py-2 text-sm text-[var(--text-primary)]';
const smallButton =
  'whitespace-nowrap rounded border border-[var(--border-hairline)] bg-[var(--surface-1)] px-2.5 py-1 text-xs font-medium text-[var(--text-primary)] hover:bg-[var(--hover-wash)] disabled:opacity-60';

export function MembersView({
  initialMembers,
  initialInvitations,
  initialError,
}: {
  initialMembers: MembersResponse | null;
  initialInvitations: Invitation[];
  initialError: boolean;
}) {
  const { locale, messages } = usePreferences();
  const [members, setMembers] = useState<Member[]>(initialMembers?.items ?? []);
  const [assignable, setAssignable] = useState<Role[]>(initialMembers?.assignable_roles ?? []);
  const [invitations, setInvitations] = useState<Invitation[]>(initialInvitations);
  const [error, setError] = useState<string | null>(initialError ? messages.errorSetupUnavailable : null);
  const [busy, setBusy] = useState<string | null>(null);
  const [email, setEmail] = useState('');
  const [role, setRole] = useState<Role | ''>(initialMembers?.assignable_roles.at(-1) ?? '');
  const [created, setCreated] = useState<CreatedInvitation | null>(null);
  const [copied, setCopied] = useState(false);

  async function reload() {
    const [m, i] = await Promise.all([
      clientApi<MembersResponse>('/members'),
      clientApi<InvitationsResponse>('/invitations'),
    ]);
    setMembers(m.items);
    setAssignable(m.assignable_roles);
    setInvitations(i.items);
  }

  // Runs one mutation at a time, then re-reads both lists so the page always
  // shows what Core stored rather than an optimistic guess.
  async function run(key: string, action: () => Promise<void>) {
    setBusy(key);
    setError(null);
    try {
      await action();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : messages.errorUnexpected);
    }
    try {
      await reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : messages.errorUnexpected);
    } finally {
      setBusy(null);
    }
  }

  function handleInvite(event: React.FormEvent) {
    event.preventDefault();
    if (!email.trim() || !role) return;
    setCreated(null);
    setCopied(false);
    void run('invite', async () => {
      const res = await clientApi<CreatedInvitation>('/invitations', {
        method: 'POST',
        body: JSON.stringify({ email: email.trim(), role }),
      });
      setCreated(res);
      setEmail('');
    });
  }

  const link = created ? buildInviteLink(window.location.origin, created.token) : '';

  async function handleCopy() {
    try {
      await navigator.clipboard.writeText(link);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }

  function changeRole(member: Member, next: Role) {
    if (next === member.role) return;
    void run(`role:${member.id}`, () =>
      clientApi<void>(`/members/${encodeURIComponent(member.id)}/role`, { method: 'POST', body: JSON.stringify({ role: next }) }),
    );
  }

  function toggleDisabled(member: Member) {
    if (!member.disabled && !window.confirm(fill(messages.disableMemberConfirm, { email: member.email }))) return;
    void run(`status:${member.id}`, () =>
      clientApi<void>(`/members/${encodeURIComponent(member.id)}/${member.disabled ? 'enable' : 'disable'}`, { method: 'POST' }),
    );
  }

  function revoke(invitation: Invitation) {
    if (!window.confirm(fill(messages.revokeInvitationConfirm, { email: invitation.email }))) return;
    void run(`revoke:${invitation.id}`, () =>
      clientApi<void>(`/invitations/${encodeURIComponent(invitation.id)}/revoke`, { method: 'POST' }),
    );
  }

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight text-[var(--text-primary)]">{messages.membersTitle}</h1>
        <p className="mt-1 text-sm text-[var(--text-secondary)]">{messages.membersSubtitle}</p>
      </div>

      {error ? (
        <div role="alert" className="rounded-md border border-[var(--status-critical)] bg-[var(--surface-1)] px-4 py-3 text-sm text-[var(--text-primary)]">
          {error}
        </div>
      ) : null}

      <section className="rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-1)] p-5">
        <h2 className="text-base font-semibold text-[var(--text-primary)]">{messages.inviteTitle}</h2>
        <p className="mt-1 text-xs text-[var(--text-secondary)]">{messages.inviteSubtitle}</p>
        <form onSubmit={handleInvite} className="mt-4 flex flex-wrap items-end gap-3">
          <div className="min-w-[220px] flex-1">
            <label htmlFor="invite-email" className="block text-xs font-medium text-[var(--text-secondary)]">
              {messages.emailLabel}
            </label>
            <input id="invite-email" type="email" required autoComplete="off" value={email} onChange={(e) => setEmail(e.target.value)} className={inputClass} />
          </div>
          <div className="min-w-[160px]">
            <label htmlFor="invite-role" className="block text-xs font-medium text-[var(--text-secondary)]">
              {messages.roleLabel}
            </label>
            <select id="invite-role" required value={role} onChange={(e) => setRole(e.target.value as Role)} className={inputClass}>
              {assignable.map((r) => (
                <option key={r} value={r}>
                  {roleName(messages, r)}
                </option>
              ))}
            </select>
          </div>
          <button
            type="submit"
            disabled={busy !== null || assignable.length === 0}
            className="rounded-md bg-[var(--series-1)] px-4 py-2 text-sm font-medium text-[var(--accent-ink)] disabled:opacity-60"
          >
            {busy === 'invite' ? messages.submitting : messages.inviteSubmit}
          </button>
        </form>

        {created ? (
          <div className="mt-4 space-y-2 rounded-md border border-[var(--border-hairline)] bg-[var(--surface-2)] p-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-xs font-medium text-[var(--text-secondary)]">
                {fill(messages.inviteLinkLabel, { email: created.email })}
              </span>
              <button type="button" onClick={handleCopy} className={smallButton}>
                {copied ? messages.copied : messages.copyLink}
              </button>
            </div>
            <pre data-testid="invite-link" className="overflow-x-auto rounded bg-[var(--surface-1)] p-2.5 font-mono text-xs text-[var(--text-primary)]">
              {link}
            </pre>
            <p className="text-xs tabular-nums text-[var(--text-secondary)]">
              {roleName(messages, created.role)} · {messages.enrollmentExpiresLabel}: {formatDateTime(created.expires_at, locale)}
            </p>
          </div>
        ) : null}
      </section>

      <section className="rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-1)] p-5">
        <h2 className="text-base font-semibold text-[var(--text-primary)]">{messages.pendingInvitationsTitle}</h2>
        {invitations.length === 0 ? (
          <p className="mt-3 text-sm text-[var(--text-secondary)]">{messages.noPendingInvitations}</p>
        ) : (
          <ul className="mt-3 divide-y divide-[var(--border-hairline)]" aria-label={messages.pendingInvitationsTitle}>
            {invitations.map((inv) => (
              <li key={inv.id} className="flex flex-wrap items-center justify-between gap-3 py-2.5 text-sm">
                <div className="min-w-0">
                  <p className="break-all font-medium text-[var(--text-primary)]">{inv.email}</p>
                  <p className="text-xs tabular-nums text-[var(--text-secondary)]">
                    {roleName(messages, inv.role)} · {messages.enrollmentExpiresLabel}: {formatDateTime(inv.expires_at, locale)}
                  </p>
                </div>
                {inv.manageable ? (
                  <button type="button" onClick={() => revoke(inv)} disabled={busy !== null} className={smallButton}>
                    {messages.revokeInvitation}
                  </button>
                ) : null}
              </li>
            ))}
          </ul>
        )}
      </section>

      <section className="rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-1)]">
        <h2 className="px-5 pt-5 text-base font-semibold text-[var(--text-primary)]">{messages.membersListTitle}</h2>
        <div className="mt-3 overflow-x-auto">
          <table className="w-full border-collapse text-left text-sm">
            <thead className="border-y border-[var(--border-hairline)] bg-[var(--surface-2)] text-xs font-medium text-[var(--text-secondary)]">
              <tr>
                <th className="px-5 py-3">{messages.memberColumn}</th>
                <th className="whitespace-nowrap px-5 py-3">{messages.roleColumn}</th>
                <th className="whitespace-nowrap px-5 py-3">{messages.statusColumn}</th>
                <th className="whitespace-nowrap px-5 py-3 text-right">{messages.actionsColumn}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[var(--border-hairline)]">
              {members.map((m) => (
                <tr key={m.id}>
                  <td className="min-w-[180px] px-5 py-3 font-medium text-[var(--text-primary)]">
                    <span className="break-all">{m.email}</span>
                    {m.self ? (
                      <span className="ml-2 rounded border border-[var(--border-hairline)] bg-[var(--surface-2)] px-1.5 py-0.5 text-[11px] font-normal text-[var(--text-secondary)]">
                        {messages.youBadge}
                      </span>
                    ) : null}
                  </td>
                  <td className="whitespace-nowrap px-5 py-3">
                    {m.manageable ? (
                      <select
                        aria-label={fill(messages.changeRoleLabel, { email: m.email })}
                        value={m.role}
                        disabled={busy !== null}
                        onChange={(e) => changeRole(m, e.target.value as Role)}
                        className="rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] px-2 py-1 text-xs text-[var(--text-primary)]"
                      >
                        {assignable.map((r) => (
                          <option key={r} value={r}>
                            {roleName(messages, r)}
                          </option>
                        ))}
                      </select>
                    ) : (
                      <span className="text-xs text-[var(--text-secondary)]">{roleName(messages, m.role)}</span>
                    )}
                  </td>
                  <td className="whitespace-nowrap px-5 py-3 text-xs text-[var(--text-secondary)]">{m.disabled ? messages.memberDisabled : messages.memberActive}</td>
                  <td className="px-5 py-3 text-right">
                    {m.manageable ? (
                      <button type="button" onClick={() => toggleDisabled(m)} disabled={busy !== null} className={smallButton}>
                        {m.disabled ? messages.enableMember : messages.disableMember}
                      </button>
                    ) : null}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>
    </div>
  );
}

/** Shown to roles that cannot manage members (the API would answer 403). */
export function MembersReadOnly() {
  const { messages } = usePreferences();
  return (
    <div className="space-y-4">
      <h1 className="text-2xl font-semibold tracking-tight text-[var(--text-primary)]">{messages.membersTitle}</h1>
      <p role="note" className="rounded-md border border-[var(--border-hairline)] bg-[var(--surface-2)] px-3 py-2 text-sm text-[var(--text-secondary)]">
        {messages.membersReadOnly}
      </p>
    </div>
  );
}
