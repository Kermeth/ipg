/** Turns a tracker pass's delta into short readable lines for the trackers panel. */

export interface Delta {
  minutes: number;
  characters: CharChange[] | null;
  arrived: string[] | null;
  left: string[] | null;
}

export interface CharChange {
  name: string;
  outfit: string | null;
  gained: string[] | null;
  lost: string[] | null;
  mood: string | null;
  relation: string | null;
  closeness: number;
}

type T = (key: string, params?: Record<string, string | number>) => string;

/** One line per change: time first, then each person, then arrivals and departures. */
export function describeDelta(d: Delta, t: T, duration: (m: number) => string): string[] {
  const out: string[] = [];
  if (d.minutes > 0) out.push(t('trackers.timePassed', { time: duration(d.minutes) }));
  for (const c of d.characters ?? []) {
    const parts: string[] = [];
    if (c.mood) parts.push(t('trackers.moodNow', { mood: c.mood }));
    if (c.relation) parts.push(t('trackers.relationNow', { relation: c.relation }));
    if (c.closeness) parts.push(t('trackers.closenessChange', { n: c.closeness > 0 ? `+${c.closeness}` : String(c.closeness) }));
    if (c.outfit) parts.push(t('trackers.wearingNow', { outfit: c.outfit }));
    if (c.gained?.length) parts.push(t('trackers.gained', { items: c.gained.join(', ') }));
    if (c.lost?.length) parts.push(t('trackers.lost', { items: c.lost.join(', ') }));
    if (parts.length) out.push(`${c.name}: ${parts.join('; ')}`);
  }
  if (d.arrived?.length) out.push(t('trackers.arrived', { names: d.arrived.join(', ') }));
  if (d.left?.length) out.push(t('trackers.left', { names: d.left.join(', ') }));
  return out;
}

/** Inventory edited as text, one item per line (commas also split). */
export function parseItems(text: string): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const raw of text.split(/[\n,]/)) {
    const item = raw.trim().replace(/\s+/g, ' ');
    const key = item.toLowerCase();
    if (item && !seen.has(key)) {
      seen.add(key);
      out.push(item);
    }
  }
  return out;
}
