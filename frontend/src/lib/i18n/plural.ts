/**
 * Picks plural forms: `{n|# change|# changes}` is the first form when n is one in the
 * locale's plural rules, else the second, with `#` standing for the number. English and
 * Spanish need only one/other; a language with more forms would need more alternatives.
 */
export function plurals(text: string, params: Record<string, string | number>, lang: string): string {
  return text.replace(/\{(\w+)\|([^|{}]*)\|([^|{}]*)\}/g, (whole, name: string, one: string, other: string) => {
    const v = params[name];
    const n = typeof v === 'number' ? v : Number(v);
    if (v === undefined || Number.isNaN(n)) return whole;
    const form = new Intl.PluralRules(lang).select(n) === 'one' ? one : other;
    return form.replaceAll('#', String(v));
  });
}
