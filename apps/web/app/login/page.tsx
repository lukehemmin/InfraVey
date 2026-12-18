import { redirect } from 'next/navigation';
import { AuthScreen } from '@/components/auth-screen';
import { serverCoreFetch } from '@/lib/server-core';
import { readServerPreferences } from '@/lib/session-guard';
import type { AuthUser, SetupStatus } from '@/lib/types';

export const dynamic = 'force-dynamic';

export default async function LoginPage({ searchParams }: { searchParams: Promise<Record<string, string | string[] | undefined>> }) {
  const [prefs, setupRes, meRes, query] = await Promise.all([
    readServerPreferences(),
    serverCoreFetch<SetupStatus>('/setup'),
    serverCoreFetch<AuthUser>('/auth/me'),
    searchParams,
  ]);

  if (setupRes.ok && !setupRes.data.initialized) {
    redirect('/setup');
  }
  if (meRes.ok) {
    redirect('/');
  }

  return (
    <AuthScreen
      mode="login"
      initialLocale={prefs.locale}
      initialTheme={prefs.theme}
      coreUnavailable={!setupRes.ok}
      invited={query.invited === '1'}
    />
  );
}
