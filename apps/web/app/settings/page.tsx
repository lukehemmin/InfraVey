import { AppShell } from '@/components/app-shell';
import { SettingsView } from '@/components/settings-view';
import { requireAuthenticatedUser } from '@/lib/session-guard';

export const dynamic = 'force-dynamic';

export default async function SettingsPage() {
  const { user, locale, theme } = await requireAuthenticatedUser();

  return (
    <AppShell user={user} initialLocale={locale} initialTheme={theme}>
      <SettingsView user={user} />
    </AppShell>
  );
}
