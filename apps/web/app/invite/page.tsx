import { InviteScreen } from '@/components/invite-screen';
import { readServerPreferences } from '@/lib/session-guard';

export const dynamic = 'force-dynamic';

// Public: the invitee has no account yet. The token is read from the URL
// fragment in the browser, so this server render never sees it.
export default async function InvitePage() {
  const prefs = await readServerPreferences();
  return <InviteScreen initialLocale={prefs.locale} initialTheme={prefs.theme} />;
}
