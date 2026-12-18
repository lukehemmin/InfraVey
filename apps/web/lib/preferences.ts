import type { Locale, Theme } from './types';

export const LOCALE_COOKIE = 'infravey_locale';
export const THEME_COOKIE = 'infravey_theme';
export const SUPPORTED_LOCALES: readonly Locale[] = ['en', 'ko'];
export const SUPPORTED_THEMES: readonly Theme[] = ['system', 'light', 'dark'];

export function isLocale(value: string | undefined): value is Locale {
  return value === 'en' || value === 'ko';
}

export function isTheme(value: string | undefined): value is Theme {
  return value === 'system' || value === 'light' || value === 'dark';
}
