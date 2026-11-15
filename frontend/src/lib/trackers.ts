/** Turns a tracker pass's delta into short readable lines for the trackers panel. */

export interface Delta {
  minutes: number;
  characters: CharChange[] | null;
  arrived: string[] | null;
  left: string[] | null;
  threads?: ThreadChanges | null;
  newSpots?: string[] | null;
}

export interface ThreadChanges {
  opened: { text: string; place: string }[] | null;
  advanced: { id: string; text?: string; note?: string }[] | null;
  closed: { id: string; text?: string; outcome: string }[] | null;
  heard: { id: string; text?: string; note?: string }[] | null;
}

export interface CharChange {
  name: string;
  spot?: string | null;
  position?: string | null;
  outfit?: string | null;
  clothes?: GarmentLike[] | null;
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
    if (c.spot) parts.push(t('trackers.spotNow', { spot: c.spot }));
    if (c.position) parts.push(t('trackers.positionNow', { position: c.position }));
    if (c.mood) parts.push(t('trackers.moodNow', { mood: c.mood }));
    if (c.relation) parts.push(t('trackers.relationNow', { relation: c.relation }));
    if (c.closeness) parts.push(t('trackers.closenessChange', { n: c.closeness > 0 ? `+${c.closeness}` : String(c.closeness) }));
    if (c.outfit) parts.push(t('trackers.wearingNow', { outfit: c.outfit }));
    for (const g of c.clothes ?? []) parts.push(garmentChange(g, t));
    if (c.gained?.length) parts.push(t('trackers.gained', { items: c.gained.join(', ') }));
    if (c.lost?.length) parts.push(t('trackers.lost', { items: c.lost.join(', ') }));
    if (parts.length) out.push(`${c.name}: ${parts.join('; ')}`);
  }
  if (d.arrived?.length) out.push(t('trackers.arrived', { names: d.arrived.join(', ') }));
  if (d.left?.length) out.push(t('trackers.left', { names: d.left.join(', ') }));
  if (d.newSpots?.length) out.push(t('trackers.newSpots', { spots: d.newSpots.join(', ') }));
  const th = d.threads;
  for (const o of th?.opened ?? []) out.push(t('trackers.threadOpened', { text: o.text }));
  for (const h of th?.heard ?? []) out.push(t('trackers.threadHeard', { text: h.text ?? '' }));
  for (const a of th?.advanced ?? []) out.push(t('trackers.threadAdvanced', { text: a.text ?? '', note: a.note ?? '' }));
  for (const c of th?.closed ?? []) {
    out.push(t(c.outcome === 'faded' ? 'trackers.threadFaded' : 'trackers.threadResolved', { text: c.text ?? '' }));
  }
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

// Garments as the screen shows them: what is on (open ones marked) and what came off, where.

export interface GarmentLike {
  item: string;
  state: string;
  where?: string;
}

export const GARMENT_STATES = ['worn', 'open', 'off'] as const;

/** What is still on, open garments marked, joined; '' for none. */
export function wornText(gs: GarmentLike[], t: T): string {
  return gs
    .filter((g) => g.state !== 'off')
    .map((g) => (g.state === 'open' ? t('trackers.garmentOpen', { item: g.item }) : g.item))
    .join(', ');
}

/** What came off in this scene, with where it is; '' for none. */
export function offText(gs: GarmentLike[], t: T): string {
  return gs
    .filter((g) => g.state === 'off')
    .map((g) => (g.where ? t('trackers.garmentWhere', { item: g.item, where: g.where }) : g.item))
    .join(', ');
}

/** One change a tracker pass made to a garment, for the pass summary. */
export function garmentChange(g: GarmentLike, t: T): string {
  switch (g.state) {
    case 'open':
      return t('trackers.garmentOpened', { item: g.item });
    case 'off':
      return g.where ? t('trackers.garmentOffWhere', { item: g.item, where: g.where }) : t('trackers.garmentOff', { item: g.item });
    default:
      return t('trackers.garmentOn', { item: g.item });
  }
}
