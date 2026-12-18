import type { Metadata } from 'next';
import { cookies } from 'next/headers';
import './globals.css';
import { isLocale, isTheme, LOCALE_COOKIE, THEME_COOKIE } from '@/lib/preferences';
import type { Locale, Theme } from '@/lib/types';

export const metadata: Metadata = {
  title: 'InfraVey',
  description: 'Infrastructure telemetry and agent inventory console',
};

export default async function RootLayout({ children }: { children: React.ReactNode }) {
  const store = await cookies();
  const rawLocale = store.get(LOCALE_COOKIE)?.value;
  const rawTheme = store.get(THEME_COOKIE)?.value;
  const locale: Locale = isLocale(rawLocale) ? rawLocale : 'en';
  const theme: Theme = isTheme(rawTheme) ? rawTheme : 'system';

  return (
    <html lang={locale} data-theme={theme === 'system' ? undefined : theme} suppressHydrationWarning>
      <body className="antialiased selection:bg-[var(--series-1)] selection:text-white">{children}</body>
    </html>
  );
}
