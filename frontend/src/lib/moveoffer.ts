/**
 * Spots a nearby place named in what the player wrote, so the chat can offer to go there. It
 * never moves anybody: naming the kitchen is not going to it.
 */

export interface NearPlace {
  id: string;
  /** The name as the story says it, without what tells it from another ("Kitchen"). */
  plain: string;
}

const ARTICLES = /^(?:the|an?|el|la|los|las|una?)\s+/;

/** Lowercase, without accents, every run of anything but letters and digits one space. */
function fold(s: string): string {
  return s
    .normalize('NFD')
    .replace(/\p{M}/gu, '')
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, ' ')
    .trim();
}

/** The place the text names, or null. Of several, the one named last ("from the bar to the
 *  cellar"); a name inside a longer one ("Tavern" in "Old Tavern") does not count. */
export function placeNamed<T extends NearPlace>(text: string, near: T[]): T | null {
  const hay = ` ${fold(text)} `;
  if (hay.length < 3) return null;
  const hits: { place: T; from: number; to: number }[] = [];
  for (const place of near) {
    const name = fold(place.plain).replace(ARTICLES, '');
    if (!name) continue;
    const at = hay.lastIndexOf(` ${name} `);
    if (at >= 0) hits.push({ place, from: at, to: at + name.length });
  }
  const whole = hits.filter((h) => !hits.some((o) => o !== h && o.from <= h.from && o.to >= h.to && o.to - o.from > h.to - h.from));
  whole.sort((a, b) => b.to - a.to);
  return whole[0]?.place ?? null;
}
