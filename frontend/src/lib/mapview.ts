/** One map at a time out of a world whose places hold places. "" is the world's own map. */

export interface Place {
  id: string;
  parentId: string;
  name: string;
}

export interface Way {
  a: string;
  b: string;
  minutes: number;
}

/** A place and all it lies inside, from the place outwards. A loop in bad data ends it. */
export function chain(places: Map<string, Place>, id: string): string[] {
  const out: string[] = [];
  while (id && places.has(id) && !out.includes(id)) {
    out.push(id);
    id = places.get(id)!.parentId;
  }
  return out;
}

/** What a place is drawn as on a level: itself, the place there holding it, or "" when it is
 *  not in that level at all. */
export function shownAs(places: Map<string, Place>, level: string, id: string): string {
  return chain(places, id).find((x) => places.get(x)!.parentId === level) ?? '';
}

/** The ways drawn on a level: a road into a place inside a city is drawn to the city. Several
 *  between the same two are one, the quickest. */
export function waysOn(places: Map<string, Place>, level: string, ways: Way[]): Way[] {
  const out = new Map<string, Way>();
  for (const w of ways) {
    let [a, b] = [shownAs(places, level, w.a), shownAs(places, level, w.b)];
    if (!a || !b || a === b) continue;
    if (a > b) [a, b] = [b, a];
    const had = out.get(a + b);
    if (!had || w.minutes < had.minutes) out.set(a + b, { a, b, minutes: w.minutes });
  }
  return [...out.values()];
}

/** The places on a level with a way out of it: to the place whose map it is, or past it. */
export function waysOut(places: Map<string, Place>, level: string, ways: Way[]): Set<string> {
  const out = new Set<string>();
  if (!level) return out;
  for (const w of ways) {
    const [a, b] = [shownAs(places, level, w.a), shownAs(places, level, w.b)];
    if (a && !b) out.add(a);
    if (b && !a) out.add(b);
  }
  return out;
}

/** Where a place may be moved to: anywhere but itself, what it holds, and where it is. */
export function holdersFor<T extends Place>(places: Map<string, T>, id: string): T[] {
  const now = places.get(id)?.parentId ?? '';
  return [...places.values()].filter((p) => p.id !== now && !chain(places, p.id).includes(id));
}

/** Whether a key press asks to delete the selected place: the Delete key alone, and not where
 *  it deletes text. */
export function deletes(e: Pick<KeyboardEvent, 'key' | 'repeat' | 'ctrlKey' | 'altKey' | 'shiftKey' | 'metaKey' | 'target'>): boolean {
  if (e.key !== 'Delete' || e.repeat || e.ctrlKey || e.altKey || e.shiftKey || e.metaKey) return false;
  const at = e.target as { tagName?: string; isContentEditable?: boolean } | null;
  return !at?.isContentEditable && !['INPUT', 'TEXTAREA', 'SELECT'].includes(at?.tagName ?? '');
}

/** Which of the names are blank, on the map already, or used by an earlier one (null is left
 *  out). Go refuses the same: two places of one name on one map cannot be told apart. */
export function takenNames(names: (string | null)[], onMap: string[]): Set<number> {
  const key = (s: string) => s.trim().split(/\s+/).join(' ').toLowerCase();
  const seen = new Set(onMap.map(key));
  const out = new Set<number>();
  names.forEach((n, i) => {
    if (n === null) return;
    if (!key(n) || seen.has(key(n))) out.add(i);
    seen.add(key(n));
  });
  return out;
}

/** The rooms each kept room will be reached from, past any left out: what Go stores (keptRooms
 *  in app/makeplaces.go; keep the two in step). A room left out gets none. */
export function waysIn(rooms: { from: number[] | null; skip: boolean }[]): number[][] {
  const leads: number[][] = [];
  const first = rooms.findIndex((r) => !r.skip);
  rooms.forEach((r, i) => {
    const from = new Set((r.from ?? []).filter((f) => f >= 0 && f < i).flatMap((f) => (rooms[f].skip ? leads[f] : [f])));
    leads.push(!r.skip && i !== first && !from.size ? [first] : [...from]);
  });
  return leads.map((l, i) => (rooms[i].skip ? [] : l));
}
