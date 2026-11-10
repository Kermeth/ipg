// The colour each character is shown in: their name in the transcript, on the stage and in the
// rail. Picked by the user, else taken from their portrait (sampled once per portrait version
// and held here), else from their name.

import { nameColour, readable, vividHue } from './colour';
import { portraitFor } from './portraits.svelte';

const sampled = $state<Record<string, string>>({});
const sampling = new Set<string>();

type Who = { id: string; name: string; colour?: string; hasPortrait?: boolean; portraitVersion?: number };

// The portrait's vivid hue, read from a small copy on a canvas: undefined until it has been
// read, '' when the picture has none.
function fromPortrait(id: string, version: number): string | undefined {
  const key = `${id}:${version}`;
  const hit = sampled[key];
  if (hit !== undefined) return hit;
  const src = portraitFor(id, version);
  if (!src || sampling.has(key)) return undefined;
  sampling.add(key);
  const img = new Image();
  img.onload = () => {
    try {
      const size = 48;
      const canvas = document.createElement('canvas');
      canvas.width = canvas.height = size;
      const ctx = canvas.getContext('2d', { willReadFrequently: true });
      ctx?.drawImage(img, 0, 0, size, size);
      sampled[key] = ctx ? vividHue(ctx.getImageData(0, 0, size, size).data) : '';
    } catch {
      sampled[key] = '';
    }
    sampling.delete(key);
  };
  img.onerror = () => {
    sampled[key] = '';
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
    const auto = fromPortrait(c.id, c.portraitVersion ?? 0);
    if (auto === undefined) return '';
    if (auto) return readable(auto);
  }
  return nameColour(c.name);
}
