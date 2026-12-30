/**
 * Spots where the player's words lead, so the chat can offer to go there. It never moves
 * anybody: naming the kitchen is not going to it.
 */
import { goingTo } from './going.ts';

export interface NearPlace {
  id: string;
  /** The name as the story says it, without what tells it from another ("Kitchen"). */
  plain: string;
}

/** A place that may be further off than a step. */
export interface AnyPlace extends NearPlace {
  near: boolean;
}

/** Where to offer to go: a place on the map, or the name of one it does not have. */
export type Offer<T> = { place: T; fresh: '' } | { place: null; fresh: string };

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
  return lastNamed(text, near)?.place ?? null;
}

function lastNamed<T extends NearPlace>(text: string, near: T[]): { place: T; from: number } | null {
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
  return whole[0] ?? null;
}

const bare = (name: string) => fold(name).replace(ARTICLES, '');

/** Whether one name is the other, or its last words: "the station" is the Train Station. */
function same(said: string, name: string): boolean {
  return !!said && !!name && (said === name || name.endsWith(` ${said}`));
}

/**
 * What the text gives reason to offer. A nearby place needs only its name. One further off, or
 * one the map does not have, needs the words to say the player goes there. here is where they
 * are, which is never offered. Its spots are no reason to stay silent: the tracker notes "train
 * station" as a spot of the street from the very line that says the player went there.
 */
export function offerFor<T extends AnyPlace>(
  text: string,
  places: T[],
  here: string,
  player = '',
  others: string[] = [],
): Offer<T> | null {
  const near = lastNamed(text, places.filter((p) => p.near));
  const nearest: Offer<T> | null = near && { place: near.place, fresh: '' };
  const going = goingTo(text, player, others);
  if (!going) return nearest;
  // A nearby place named after the move is where it ends ("to the counter in the Bar").
  if (near && near.from >= fold(text.slice(0, going.at)).length) return nearest;

  const said = bare(going.name);
  const exact = places.filter((p) => bare(p.plain) === said);
  const place = exact.find((p) => p.near) ?? exact[0];
  if (place) return { place, fresh: '' };
  if (same(said, bare(here))) return nearest;
  const partly = places.filter((p) => same(said, bare(p.plain)));
  if (partly.length === 1) return { place: partly[0], fresh: '' };
  // Several it could be: adding one more would only make it worse.
  if (partly.length || !going.addable) return nearest;
  return { place: null, fresh: going.name };
}

// Rooms are named for what they are; any other place said from a room is taken to lie outside.
const ROOM =
  /\b(?:room|kitchen|bath|bathroom|toilet|bedroom|hall|hallway|corridor|cellar|basement|attic|balcony|pantry|study|office|lounge|garage|terrace|chamber|vault|crypt|library|habitacion|cuarto|cocina|bano|aseo|dormitorio|salon|pasillo|sotano|atico|desvan|balcon|despensa|estudio|oficina|garaje|terraza|camara|cripta|biblioteca|sala)\b/;

/** Which map a new place most likely goes on: levels are the maps from the inside of here
 *  outwards, so the second is the one here is on. The user can choose another. */
export function levelFor(name: string, levels: { id: string }[], indoors: boolean): string {
  const on = levels[1]?.id ?? '';
  return indoors && on && !ROOM.test(fold(name)) ? (levels[2]?.id ?? '') : on;
}
