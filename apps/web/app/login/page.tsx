import { redirect } from 'next/navigation';
import { AuthScreen } from '@/components/auth-screen';
import { serverCoreFetch } from '@/lib/server-core';
import { readServerPreferences } from '@/lib/session-guard';
import type { AuthUser, SetupStatus } from '@/lib/types';

export const dynamic = 'force-dynamic';

export default async function LoginPage() {
  const [prefs, setupRes, meRes] = await Promise.all([
    readServerPreferences(),
    serverCoreFetch<SetupStatus>('/setup'),
    serverCoreFetch<AuthUser>('/auth/me'),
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
    />
  );
}
