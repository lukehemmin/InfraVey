import { cookies } from 'next/headers';
import { redirect } from 'next/navigation';
import { isLocale, isTheme, LOCALE_COOKIE, THEME_COOKIE } from '@/lib/preferences';
import { serverCoreFetch } from '@/lib/server-core';
import type { AuthUser, Locale, SetupStatus, Theme } from '@/lib/types';

export async function readServerPreferences(): Promise<{ locale: Locale; theme: Theme }> {
  const store = await cookies();
  const rawLocale = store.get(LOCALE_COOKIE)?.value;
  const rawTheme = store.get(THEME_COOKIE)?.value;
  return {
    locale: isLocale(rawLocale) ? rawLocale : 'en',
    theme: isTheme(rawTheme) ? rawTheme : 'system',
  };
}

export async function requireAuthenticatedUser(): Promise<{ user: AuthUser; locale: Locale; theme: Theme }> {
  const [prefs, setupRes, meRes] = await Promise.all([
    readServerPreferences(),
    serverCoreFetch<SetupStatus>('/setup'),
    serverCoreFetch<AuthUser>('/auth/me'),
  ]);

  if (setupRes.ok && !setupRes.data.initialized) {
    redirect('/setup');
  }
  if (!meRes.ok) {
    redirect('/login');
  }
  return { user: meRes.data, ...prefs };
}
