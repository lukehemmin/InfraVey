'use client';

import { useState } from 'react';
import { ApiError, clientApi } from '@/lib/client-api';
import type { Locale, Theme } from '@/lib/types';
import { PreferencesProvider, usePreferences } from './preferences-provider';

export function AuthScreen({
  mode,
  initialLocale,
  initialTheme,
  coreUnavailable,
  invited,
}: {
  mode: 'login' | 'setup';
  initialLocale: Locale;
  initialTheme: Theme;
  coreUnavailable?: boolean;
  /** Login after accepting an invitation. */
  invited?: boolean;
}) {
  return (
    <PreferencesProvider initialLocale={initialLocale} initialTheme={initialTheme}>
      <AuthForm mode={mode} coreUnavailable={coreUnavailable} invited={invited} />
    </PreferencesProvider>
  );
}

function AuthForm({ mode, coreUnavailable, invited }: { mode: 'login' | 'setup'; coreUnavailable?: boolean; invited?: boolean }) {
  const { locale, theme, messages, setLocale, setTheme } = usePreferences();
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [setupToken, setSetupToken] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(coreUnavailable ? messages.errorSetupUnavailable : null);

  async function handleSubmit(event: React.FormEvent) {
    event.preventDefault();
    setSubmitting(true);
    setError(null);
    try {
      if (mode === 'setup') {
        await clientApi<void>('/setup', {
          method: 'POST',
          body: JSON.stringify({
            email: email.trim(),
            password,
            setup_token: setupToken.trim(),
          }),
        });
        window.location.replace('/login');
      } else {
        await clientApi<void>('/auth/login', {
          method: 'POST',
          body: JSON.stringify({
            email: email.trim(),
            password,
          }),
        });
        window.location.replace('/');
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message : messages.errorUnexpected);
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <div className="flex min-h-screen flex-col items-center justify-center px-4 py-10">
      <div className="mb-6 flex w-full max-w-md items-center justify-between">
        <span className="text-base font-semibold tracking-tight text-[var(--text-primary)]">{messages.brand}</span>
        <div className="flex items-center gap-2">
          <select
            aria-label={messages.localeLabel}
            value={locale}
            onChange={(event) => setLocale(event.target.value as Locale)}
            className="rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] px-2 py-1 text-xs text-[var(--text-primary)]"
          >
            <option value="en">EN</option>
            <option value="ko">한국어</option>
          </select>
          <select
            aria-label={messages.themeLabel}
            value={theme}
            onChange={(event) => setTheme(event.target.value as Theme)}
            className="rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] px-2 py-1 text-xs text-[var(--text-primary)]"
          >
            <option value="system">{messages.themeSystem}</option>
            <option value="light">{messages.themeLight}</option>
            <option value="dark">{messages.themeDark}</option>
          </select>
        </div>
      </div>

      <main className="w-full max-w-md rounded-lg border border-[var(--border-hairline)] bg-[var(--surface-1)] p-6">
        <h1 className="text-xl font-semibold tracking-tight text-[var(--text-primary)]">
          {mode === 'setup' ? messages.setupTitle : messages.loginTitle}
        </h1>
        <p className="mt-1 text-sm text-[var(--text-secondary)]">
          {mode === 'setup' ? messages.setupSubtitle : messages.loginSubtitle}
        </p>

        {invited && mode === 'login' ? (
          <p role="status" className="mt-4 rounded-md border border-[var(--status-good)] px-3 py-2 text-sm text-[var(--text-primary)]">
            {messages.loginInvitedNotice}
          </p>
        ) : null}

        <form onSubmit={handleSubmit} className="mt-6 space-y-4">
          <div>
            <label htmlFor="auth-email" className="block text-xs font-medium text-[var(--text-secondary)]">
              {messages.emailLabel}
            </label>
            <input
              id="auth-email"
              type="email"
              required
              autoComplete="email"
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              className="mt-1.5 w-full rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] px-3 py-2 text-sm text-[var(--text-primary)]"
            />
          </div>

          <div>
            <label htmlFor="auth-password" className="block text-xs font-medium text-[var(--text-secondary)]">
              {messages.passwordLabel}
            </label>
            <input
              id="auth-password"
              type="password"
              required
              autoComplete={mode === 'setup' ? 'new-password' : 'current-password'}
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              className="mt-1.5 w-full rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] px-3 py-2 text-sm text-[var(--text-primary)]"
            />
          </div>

          {mode === 'setup' ? (
            <div>
              <label htmlFor="auth-setup-token" className="block text-xs font-medium text-[var(--text-secondary)]">
                {messages.setupTokenLabel}
              </label>
              <input
                id="auth-setup-token"
                type="password"
                required
                autoComplete="off"
                value={setupToken}
                onChange={(event) => setSetupToken(event.target.value)}
                className="mt-1.5 w-full rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] px-3 py-2 font-mono text-sm text-[var(--text-primary)]"
              />
            </div>
          ) : null}

          {error ? (
            <div role="alert" className="rounded-md border border-[var(--status-critical)] px-3 py-2 text-xs text-[var(--text-primary)]">
              {error}
            </div>
          ) : null}

          <button
            type="submit"
            disabled={submitting}
            className="w-full rounded-md bg-[var(--series-1)] px-4 py-2 text-sm font-medium text-[var(--accent-ink)] disabled:opacity-60"
          >
            {submitting ? messages.submitting : mode === 'setup' ? messages.setupSubmit : messages.loginSubmit}
          </button>
        </form>
      </main>
    </div>
  );
}
