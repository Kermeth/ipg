// The colour each character is shown in: their name in the transcript, on the stage and in the
// rail. Picked by the user, else taken from their portrait (sampled once per portrait version
// and held here), else from their name.
//
// Characters split from one card share its picture until they get their own, so the portrait
// alone would give them one colour. Characters whose pictures are the same image are spread
// evenly round the wheel from it instead, in name order, so the first keeps the picture's own.

import { nameColour, readable, spreadHue, vividHue } from './colour';
import { portraitFor } from './portraits.svelte';

type Sample = { hue: string; pic: string };

const sampled = $state<Record<string, Sample>>({});
const sampling = new Set<string>();
// Who has been seen holding each picture (by its fingerprint): character id -> name.
const holders = $state<Record<string, Record<string, string>>>({});

type Who = { id: string; name: string; colour?: string; hasPortrait?: boolean; portraitVersion?: number };

// A cheap fingerprint of a picture's data URI, so identical images can be told apart from
// different ones without keeping the (large) strings as keys.
function fingerprint(src: string): string {
  let h = 0x811c9dc5;
  for (let i = 0; i < src.length; i++) h = Math.imul(h ^ src.charCodeAt(i), 0x01000193) >>> 0;
  return `${src.length}:${h.toString(36)}`;
}

function hold(pic: string, id: string, name: string): void {
  for (const [p, ids] of Object.entries(holders)) {
    if (p !== pic && id in ids) delete ids[id];
  }
  const ids = (holders[pic] ??= {});
  if (ids[id] !== name) ids[id] = name;
}

// The portrait's sample, read from a small copy on a canvas: undefined until it has been read;
// hue is '' when the picture has none.
function fromPortrait(c: Who, version: number): Sample | undefined {
  const key = `${c.id}:${version}`;
  const hit = sampled[key];
  if (hit !== undefined) return hit;
  const src = portraitFor(c.id, version);
  if (!src || sampling.has(key)) return undefined;
  sampling.add(key);
  const pic = fingerprint(src);
  const img = new Image();
  img.onload = () => {
    let hue = '';
    try {
      const size = 48;
      const canvas = document.createElement('canvas');
      canvas.width = canvas.height = size;
      const ctx = canvas.getContext('2d', { willReadFrequently: true });
      ctx?.drawImage(img, 0, 0, size, size);
      hue = ctx ? vividHue(ctx.getImageData(0, 0, size, size).data) : '';
    } catch {
      hue = '';
    }
    sampled[key] = { hue, pic };
    sampling.delete(key);
  };
  img.onerror = () => {
    sampled[key] = { hue: '', pic };
    sampling.delete(key);
  };
  img.src = src;
  return undefined;
}

/**
 * The colour a character is shown in, always #rrggbb; '' while their portrait is still being
 * read, so a name does not flash one colour and then another (it shows plain meanwhile).
 */
export function colourOf(c: Who | undefined): string {
  if (!c) return '';
  const picked = c.colour ? readable(c.colour) : '';
  if (picked) return picked;
  if (c.hasPortrait) {
    const auto = fromPortrait(c, c.portraitVersion ?? 0);
    if (auto === undefined) return '';
    if (auto.hue) {
      // Recording who holds the picture happens outside the read, so a component's render
      // never writes the state it is reading.
      if (holders[auto.pic]?.[c.id] !== c.name) queueMicrotask(() => hold(auto.pic, c.id, c.name));
      const sharing = Object.entries(holders[auto.pic] ?? {}).sort(
        ([a, x], [b, y]) => x.localeCompare(y, undefined, { sensitivity: 'base' }) || a.localeCompare(b),
      );
      const k = sharing.findIndex(([id]) => id === c.id);
      return readable(sharing.length > 1 && k > 0 ? spreadHue(auto.hue, k, sharing.length) : auto.hue);
    }
  }
  return nameColour(c.name);
}
