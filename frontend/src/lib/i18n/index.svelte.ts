// Minimal i18n: JSON catalogs plus a rune-backed locale.
//
// Deliberately dependency-free. The app is offline-first, and frontend/.npmrc gates new
// packages behind a 7-day release age, so a library here buys little. Adding a language is
// dropping in a JSON file and listing it in LOCALES.

import en from './en.json';
import es from './es.json';
import { plurals } from './plural';

export const LOCALES = {
  en: 'English',
  es: 'Español',
} as const;

export type Locale = keyof typeof LOCALES;

type Catalog = Record<string, string>;

const catalogs: Record<Locale, Catalog> = { en, es };

const FALLBACK: Locale = 'en';

// Module-level rune: reading it inside t() during render makes every translated string
// re-evaluate when the locale changes, with no subscription bookkeeping.
let current = $state<Locale>(FALLBACK);

export function locale(): Locale {
  return current;
}

export function setLocale(next: string): void {
  current = isLocale(next) ? next : FALLBACK;
}

export function isLocale(v: string): v is Locale {
  return Object.prototype.hasOwnProperty.call(LOCALES, v);
}

/**
 * Translate a key, interpolating {placeholders}.
 * Falls back to English, then to the key itself, so a missing string is visible
 * in the UI rather than rendering as blank.
 */
export function t(key: string, params?: Record<string, string | number>): string {
  const text = catalogs[current]?.[key] ?? catalogs[FALLBACK][key] ?? key;
  if (!params) return text;
  return Object.entries(params).reduce(
    (acc, [k, v]) => acc.replaceAll(`{${k}}`, String(v)),
    plurals(text, params, current),
  );
}

/** Translate a backend error code. Go never sends prose, only codes. */
export function tError(code: string | undefined | null): string {
  if (!code) return '';
  return t(`err.${code}`);
}
