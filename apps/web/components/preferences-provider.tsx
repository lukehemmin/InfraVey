'use client';

import { createContext, useCallback, useContext, useEffect, useState } from 'react';
import { useRouter } from 'next/navigation';
import { getMessages, type Messages } from '@/lib/i18n';
import { LOCALE_COOKIE, THEME_COOKIE } from '@/lib/preferences';
import type { Locale, Theme } from '@/lib/types';

interface PreferencesContextValue {
  locale: Locale;
  theme: Theme;
  messages: Messages;
  setLocale: (next: Locale) => void;
  setTheme: (next: Theme) => void;
}

const PreferencesContext = createContext<PreferencesContextValue | null>(null);

function writeCookie(name: string, value: string) {
  const secure = typeof window !== 'undefined' && window.location.protocol === 'https:' ? '; Secure' : '';
  document.cookie = `${name}=${encodeURIComponent(value)}; Path=/; Max-Age=31536000; SameSite=Lax${secure}`;
}

export function PreferencesProvider({
  initialLocale,
  initialTheme,
  children,
}: {
  initialLocale: Locale;
  initialTheme: Theme;
  children: React.ReactNode;
}) {
  const router = useRouter();
  const [locale, setLocaleState] = useState<Locale>(initialLocale);
  const [theme, setThemeState] = useState<Theme>(initialTheme);

  useEffect(() => {
    document.documentElement.lang = locale;
  }, [locale]);

  useEffect(() => {
    if (theme === 'system') {
      document.documentElement.removeAttribute('data-theme');
    } else {
      document.documentElement.setAttribute('data-theme', theme);
    }
  }, [theme]);

  const setLocale = useCallback(
    (next: Locale) => {
      setLocaleState(next);
      writeCookie(LOCALE_COOKIE, next);
      router.refresh();
    },
    [router],
  );

  const setTheme = useCallback(
    (next: Theme) => {
      setThemeState(next);
      writeCookie(THEME_COOKIE, next);
    },
    [],
  );

  return (
    <PreferencesContext.Provider value={{ locale, theme, messages: getMessages(locale), setLocale, setTheme }}>
      {children}
    </PreferencesContext.Provider>
  );
}

export function usePreferences(): PreferencesContextValue {
  const ctx = useContext(PreferencesContext);
  if (!ctx) {
    throw new Error('usePreferences must be used within PreferencesProvider');
  }
  return ctx;
}
