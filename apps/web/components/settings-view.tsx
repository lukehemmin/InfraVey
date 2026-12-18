'use client';

import { useState } from 'react';
import { ApiError, clientApi } from '@/lib/client-api';
import { formatDateTime } from '@/lib/format';
import { roleName } from '@/lib/i18n';
import type { AuthUser, EnrollmentTokenResponse, Locale, Theme } from '@/lib/types';
import { usePreferences } from './preferences-provider';

export function SettingsView({ user }: { user: AuthUser }) {
  const { locale, theme, messages, setLocale, setTheme } = usePreferences();
  const [nodeName, setNodeName] = useState('');
  const [issuing, setIssuing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [issued, setIssued] = useState<EnrollmentTokenResponse | null>(null);
  const [copied, setCopied] = useState(false);

  async function handleIssueToken(event: React.FormEvent) {
    event.preventDefault();
    const trimmed = nodeName.trim();
    if (!trimmed) return;
    setIssuing(true);
    setError(null);
    setCopied(false);
    try {
      const response = await clientApi<EnrollmentTokenResponse>('/agents/enrollment-tokens', {
        method: 'POST',
        body: JSON.stringify({ name: trimmed }),
      });
      setIssued(response);
      setNodeName('');
    } catch (err) {
      setError(err instanceof ApiError ? err.message : messages.errorUnexpected);
    } finally {
      setIssuing(false);
    }
  }

  async function handleCopy() {
    if (!issued) return;
    try {
      await navigator.clipboard.writeText(issued.token);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight text-[var(--text-primary)]">{messages.settingsTitle}</h1>
        <p className="mt-1 text-sm text-[var(--text-secondary)]">{messages.settingsSubtitle}</p>
      </div>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        {/* Session details */}
        <section className="rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-1)] p-5">
          <h2 className="text-base font-semibold text-[var(--text-primary)]">{messages.sessionTitle}</h2>
          <p className="mt-1 text-xs text-[var(--text-secondary)]">{messages.sessionSubtitle}</p>
          <dl className="mt-4 divide-y divide-[var(--border-hairline)] text-sm">
            <div className="flex justify-between gap-4 py-2.5">
              <dt className="text-[var(--text-secondary)]">{messages.emailLabel}</dt>
              <dd className="font-medium text-[var(--text-primary)]">{user.email}</dd>
            </div>
            <div className="flex justify-between gap-4 py-2.5">
              <dt className="text-[var(--text-secondary)]">{messages.roleLabel}</dt>
              <dd className="font-medium text-[var(--text-primary)]">{roleName(messages, user.role)}</dd>
            </div>
            <div className="flex justify-between gap-4 py-2.5">
              <dt className="text-[var(--text-secondary)]">{messages.userIdLabel}</dt>
              <dd className="font-mono text-xs text-[var(--text-primary)]">{user.id}</dd>
            </div>
            <div className="flex justify-between gap-4 py-2.5">
              <dt className="text-[var(--text-secondary)]">{messages.organizationLabel}</dt>
              <dd className="font-mono text-xs text-[var(--text-primary)]">{user.organization_id}</dd>
            </div>
          </dl>
        </section>

        {/* Preferences */}
        <section className="rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-1)] p-5">
          <h2 className="text-base font-semibold text-[var(--text-primary)]">{messages.preferencesTitle}</h2>
          <p className="mt-1 text-xs text-[var(--text-secondary)]">{messages.preferencesSubtitle}</p>
          <div className="mt-4 space-y-4">
            <div>
              <label htmlFor="pref-locale" className="block text-xs font-medium text-[var(--text-secondary)]">
                {messages.localeLabel}
              </label>
              <select
                id="pref-locale"
                value={locale}
                onChange={(event) => setLocale(event.target.value as Locale)}
                className="mt-1.5 w-full rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] px-3 py-2 text-sm text-[var(--text-primary)]"
              >
                <option value="en">English</option>
                <option value="ko">한국어 (Korean)</option>
              </select>
            </div>
            <div>
              <label htmlFor="pref-theme" className="block text-xs font-medium text-[var(--text-secondary)]">
                {messages.themeLabel}
              </label>
              <select
                id="pref-theme"
                value={theme}
                onChange={(event) => setTheme(event.target.value as Theme)}
                className="mt-1.5 w-full rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] px-3 py-2 text-sm text-[var(--text-primary)]"
              >
                <option value="system">{messages.themeSystem}</option>
                <option value="light">{messages.themeLight}</option>
                <option value="dark">{messages.themeDark}</option>
              </select>
            </div>
          </div>
        </section>
      </div>

      {/* Agent enrollment token generator */}
      <section className="rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-1)] p-5">
        <h2 className="text-base font-semibold text-[var(--text-primary)]">{messages.enrollmentTitle}</h2>
        <p className="mt-1 text-xs text-[var(--text-secondary)]">{messages.enrollmentSubtitle}</p>

        {user.role === 'owner' || user.role === 'administrator' ? <>
        <form onSubmit={handleIssueToken} className="mt-4 flex flex-wrap items-end gap-3">
          <div className="min-w-[240px] flex-1">
            <label htmlFor="enrollment-node-name" className="block text-xs font-medium text-[var(--text-secondary)]">
              {messages.enrollmentNameLabel}
            </label>
            <input
              id="enrollment-node-name"
              type="text"
              required
              value={nodeName}
              onChange={(event) => setNodeName(event.target.value)}
              placeholder={messages.enrollmentNamePlaceholder}
              className="mt-1.5 w-full rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] px-3 py-2 text-sm text-[var(--text-primary)]"
            />
          </div>
          <button
            type="submit"
            disabled={issuing}
            className="rounded-md bg-[var(--series-1)] px-4 py-2 text-sm font-medium text-[var(--accent-ink)] disabled:opacity-60"
          >
            {issuing ? messages.submitting : messages.enrollmentSubmit}
          </button>
        </form>

        {error ? (
          <div role="alert" className="mt-4 rounded-md border border-[var(--status-critical)] px-3 py-2 text-xs text-[var(--text-primary)]">
            {error}
          </div>
        ) : null}

        {issued ? (
          <div className="mt-4 space-y-2 rounded-md border border-[var(--border-hairline)] bg-[var(--surface-2)] p-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-xs font-medium text-[var(--text-secondary)]">{messages.enrollmentResultLabel}</span>
              <button
                type="button"
                onClick={handleCopy}
                className="rounded border border-[var(--border-hairline)] bg-[var(--surface-1)] px-2.5 py-1 text-xs font-medium text-[var(--text-primary)] hover:bg-[var(--hover-wash)]"
              >
                {copied ? messages.copied : messages.copyToken}
              </button>
            </div>
            <pre className="overflow-x-auto rounded bg-[var(--surface-1)] p-2.5 font-mono text-xs text-[var(--text-primary)]">
              {issued.token}
            </pre>
            <p className="text-xs tabular-nums text-[var(--text-secondary)]">
              {messages.enrollmentExpiresLabel}: {formatDateTime(issued.expires_at, locale)}
            </p>
          </div>
        ) : null}
        </> : <p role="note" className="mt-4 rounded-md border border-[var(--border-hairline)] bg-[var(--surface-2)] px-3 py-2 text-sm text-[var(--text-secondary)]">{messages.enrollmentReadOnly}</p>}
      </section>
    </div>
  );
}
