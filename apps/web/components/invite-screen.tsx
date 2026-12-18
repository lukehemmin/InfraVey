'use client';

import { useEffect, useState } from 'react';
import { ApiError, clientApi } from '@/lib/client-api';
import { formatDateTime } from '@/lib/format';
import { fill, roleName } from '@/lib/i18n';
import { parseInviteFragment } from '@/lib/invite-link';
import type { InvitationPreview, Locale, Theme } from '@/lib/types';
import { PreferencesProvider, usePreferences } from './preferences-provider';

export function InviteScreen({ initialLocale, initialTheme }: { initialLocale: Locale; initialTheme: Theme }) {
  return (
    <PreferencesProvider initialLocale={initialLocale} initialTheme={initialTheme}>
      <InviteForm />
    </PreferencesProvider>
  );
}

type State =
  | { kind: 'checking' }
  | { kind: 'missing' }
  | { kind: 'invalid' }
  | { kind: 'error'; message: string }
  | { kind: 'ready'; token: string; preview: InvitationPreview };

const inputClass =
  'mt-1.5 w-full rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] px-3 py-2 text-sm text-[var(--text-primary)]';

function InviteForm() {
  const { locale, messages } = usePreferences();
  const [state, setState] = useState<State>({ kind: 'checking' });
  const [password, setPassword] = useState('');
  const [confirm, setConfirm] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);

  useEffect(() => {
    const token = parseInviteFragment(window.location.hash);
    let cancelled = false;
    const check = token
      ? clientApi<InvitationPreview>('/invitations/inspect', { method: 'POST', body: JSON.stringify({ token }) }).then(
          (preview): State => ({ kind: 'ready', token, preview }),
          (err): State =>
            err instanceof ApiError && err.code === 'invalid_invitation'
              ? { kind: 'invalid' }
              : { kind: 'error', message: err instanceof ApiError ? err.message : '' },
        )
      : Promise.resolve<State>({ kind: 'missing' });
    void check.then((next) => {
      if (cancelled) return;
      setState(next);
      // The secret is in memory now; drop it from the address bar and history.
      if (window.location.hash) window.history.replaceState(null, '', window.location.pathname);
    });
    return () => {
      cancelled = true;
    };
  }, []);

  async function handleSubmit(event: React.FormEvent) {
    event.preventDefault();
    if (state.kind !== 'ready') return;
    if (password !== confirm) {
      setFormError(messages.passwordMismatch);
      return;
    }
    setSubmitting(true);
    setFormError(null);
    try {
      await clientApi<void>('/invitations/accept', {
        method: 'POST',
        body: JSON.stringify({ token: state.token, password }),
      });
      window.location.replace('/login?invited=1');
    } catch (err) {
      if (err instanceof ApiError && err.code === 'invalid_invitation') setState({ kind: 'invalid' });
      else setFormError(err instanceof ApiError ? err.message : messages.errorUnexpected);
      setSubmitting(false);
    }
  }

  return (
    <div className="flex min-h-screen flex-col items-center justify-center px-4 py-10">
      <div className="mb-6 w-full max-w-md">
        <span className="text-base font-semibold tracking-tight text-[var(--text-primary)]">{messages.brand}</span>
      </div>
      <main className="w-full max-w-md rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-1)] p-6">
        <h1 className="text-xl font-semibold tracking-tight text-[var(--text-primary)]">{messages.inviteAcceptTitle}</h1>
        {state.kind === 'checking' ? (
          <p role="status" className="mt-3 text-sm text-[var(--text-secondary)]">{messages.inviteChecking}</p>
        ) : state.kind !== 'ready' ? (
          <p role="alert" className="mt-4 rounded-md border border-[var(--status-critical)] px-3 py-2 text-sm text-[var(--text-primary)]">
            {state.kind === 'missing'
              ? messages.inviteMissingToken
              : state.kind === 'invalid'
                ? messages.inviteInvalid
                : state.message || messages.errorSetupUnavailable}
          </p>
        ) : (
          <>
            <p className="mt-1 text-sm text-[var(--text-secondary)]">{messages.inviteAcceptSubtitle}</p>
            <p className="mt-3 text-sm text-[var(--text-primary)]">
              {fill(messages.inviteAcceptFor, {
                role: roleName(messages, state.preview.role),
                date: formatDateTime(state.preview.expires_at, locale),
              })}
            </p>
            <form onSubmit={handleSubmit} className="mt-6 space-y-4">
              <div>
                <label htmlFor="invite-accept-email" className="block text-xs font-medium text-[var(--text-secondary)]">
                  {messages.emailLabel}
                </label>
                <input id="invite-accept-email" type="email" readOnly value={state.preview.email} autoComplete="username" className={`${inputClass} bg-[var(--surface-2)]`} />
              </div>
              <div>
                <label htmlFor="invite-accept-password" className="block text-xs font-medium text-[var(--text-secondary)]">
                  {messages.passwordLabel}
                </label>
                <input
                  id="invite-accept-password"
                  type="password"
                  required
                  minLength={12}
                  maxLength={128}
                  autoComplete="new-password"
                  aria-describedby="invite-password-hint"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  className={inputClass}
                />
                <p id="invite-password-hint" className="mt-1 text-xs text-[var(--text-secondary)]">{messages.passwordHint}</p>
              </div>
              <div>
                <label htmlFor="invite-accept-confirm" className="block text-xs font-medium text-[var(--text-secondary)]">
                  {messages.confirmPasswordLabel}
                </label>
                <input
                  id="invite-accept-confirm"
                  type="password"
                  required
                  autoComplete="new-password"
                  value={confirm}
                  onChange={(e) => setConfirm(e.target.value)}
                  className={inputClass}
                />
              </div>
              {formError ? (
                <div role="alert" className="rounded-md border border-[var(--status-critical)] px-3 py-2 text-xs text-[var(--text-primary)]">
                  {formError}
                </div>
              ) : null}
              <button
                type="submit"
                disabled={submitting}
                className="w-full rounded-md bg-[var(--series-1)] px-4 py-2 text-sm font-medium text-[var(--accent-ink)] disabled:opacity-60"
              >
                {submitting ? messages.submitting : messages.inviteAcceptSubmit}
              </button>
            </form>
          </>
        )}
      </main>
    </div>
  );
}
