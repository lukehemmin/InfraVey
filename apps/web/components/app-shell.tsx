'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { useState } from 'react';
import { ApiError, clientApi } from '@/lib/client-api';
import { canManageMembers } from '@/lib/invite-link';
import type { AuthUser, Locale, Theme } from '@/lib/types';
import { PreferencesProvider, usePreferences } from './preferences-provider';

export function AppShell({
  user,
  initialLocale,
  initialTheme,
  children,
}: {
  user: AuthUser;
  initialLocale: Locale;
  initialTheme: Theme;
  children: React.ReactNode;
}) {
  return (
    <PreferencesProvider initialLocale={initialLocale} initialTheme={initialTheme}>
      <AppShellInner user={user}>{children}</AppShellInner>
    </PreferencesProvider>
  );
}

function AppShellInner({ user, children }: { user: AuthUser; children: React.ReactNode }) {
  const pathname = usePathname();
  const { locale, theme, messages, setLocale, setTheme } = usePreferences();
  const [signingOut, setSigningOut] = useState(false);
  const [logoutError, setLogoutError] = useState<string | null>(null);

  const navItems = [
    { href: '/', label: messages.navOverview, active: pathname === '/' },
    { href: '/nodes', label: messages.navNodes, active: pathname === '/nodes' || pathname.startsWith('/nodes/') },
    ...(canManageMembers(user.role) ? [{ href: '/members', label: messages.navMembers, active: pathname === '/members' }] : []),
    { href: '/settings', label: messages.navSettings, active: pathname === '/settings' },
  ];

  async function handleLogout() {
    setSigningOut(true);
    setLogoutError(null);
    try {
      await clientApi<void>('/auth/logout', { method: 'POST' });
    } catch (error) {
      if (!(error instanceof ApiError && error.status === 401)) {
        setLogoutError(error instanceof ApiError ? error.message : messages.errorUnexpected);
        setSigningOut(false);
        return;
      }
    }
    window.location.replace('/login');
  }

  return (
    <div className="min-h-screen flex flex-col">
      <header className="sticky top-0 z-20 border-b border-[var(--border-hairline)] bg-[var(--surface-1)]">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-3 px-4 py-3 sm:px-6">
          <div className="flex items-center gap-6">
            <Link href="/" className="text-base font-semibold tracking-tight text-[var(--text-primary)]">
              {messages.brand}
            </Link>
            <nav aria-label="Primary" className="flex flex-wrap items-center gap-1">
              {navItems.map((item) => (
                <Link
                  key={item.href}
                  href={item.href}
                  aria-current={item.active ? 'page' : undefined}
                  className={`rounded-md px-3 py-1.5 text-sm font-medium transition-colors ${
                    item.active
                      ? 'bg-[var(--surface-2)] text-[var(--text-primary)]'
                      : 'text-[var(--text-secondary)] hover:bg-[var(--hover-wash)] hover:text-[var(--text-primary)]'
                  }`}
                >
                  {item.label}
                </Link>
              ))}
            </nav>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <label className="sr-only" htmlFor="shell-locale">
              {messages.localeLabel}
            </label>
            <select
              id="shell-locale"
              value={locale}
              onChange={(event) => setLocale(event.target.value as Locale)}
              className="rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] px-2 py-1 text-xs font-medium text-[var(--text-primary)]"
            >
              <option value="en">EN</option>
              <option value="ko">한국어</option>
            </select>

            <label className="sr-only" htmlFor="shell-theme">
              {messages.themeLabel}
            </label>
            <select
              id="shell-theme"
              value={theme}
              onChange={(event) => setTheme(event.target.value as Theme)}
              className="rounded-md border border-[var(--border-hairline)] bg-[var(--surface-1)] px-2 py-1 text-xs font-medium text-[var(--text-primary)]"
            >
              <option value="system">{messages.themeSystem}</option>
              <option value="light">{messages.themeLight}</option>
              <option value="dark">{messages.themeDark}</option>
            </select>

            <span className="hidden text-xs text-[var(--text-secondary)] md:inline">{user.email}</span>

            <button
              type="button"
              onClick={handleLogout}
              disabled={signingOut}
              className="rounded-md border border-[var(--border-hairline)] px-2.5 py-1 text-xs font-medium text-[var(--text-primary)] hover:bg-[var(--hover-wash)] disabled:opacity-60"
            >
              {signingOut ? messages.signingOut : messages.signOut}
            </button>
          </div>
        </div>
      </header>

      <main className="mx-auto w-full max-w-6xl flex-1 px-4 py-6 sm:px-6">
        {logoutError ? <p role="alert" className="mb-4 rounded-md border border-[var(--status-critical)] px-3 py-2 text-sm">{logoutError}</p> : null}
        {children}
      </main>
    </div>
  );
}
