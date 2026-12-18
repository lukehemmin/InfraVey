import { redirect } from 'next/navigation';
import { AuthScreen } from '@/components/auth-screen';
import { serverCoreFetch } from '@/lib/server-core';
import { readServerPreferences } from '@/lib/session-guard';
import type { SetupStatus } from '@/lib/types';

export const dynamic = 'force-dynamic';

export default async function SetupPage() {
  const [prefs, setupRes] = await Promise.all([
    readServerPreferences(),
    serverCoreFetch<SetupStatus>('/setup'),
  ]);

  if (setupRes.ok && setupRes.data.initialized) {
    redirect('/login');
  }

  return (
    <AuthScreen
      mode="setup"
      initialLocale={prefs.locale}
      initialTheme={prefs.theme}
      coreUnavailable={!setupRes.ok}
    />
  );
}
