/** The first of the system's languages (BCP 47 tags, "es-MX") the app has, else the fallback. */
export function systemLocale(languages: readonly string[], known: readonly string[], fallback: string): string {
  for (const tag of languages) {
    const lang = tag.toLowerCase().split('-')[0];
    if (known.includes(lang)) return lang;
  }
  return fallback;
}

/** Items in the given language first, the rest after, each group in its own order. */
export function inLanguageFirst<T extends { language: string }>(items: readonly T[], lang: string): T[] {
  return [...items.filter((i) => i.language === lang), ...items.filter((i) => i.language !== lang)];
}
