// Character colours: pure arithmetic, so it can be tested under node.
//
// A character's colour is the one the user picked, else the most vivid hue of their portrait,
// else a hue from their name. Whatever it comes from, it is pulled into a band of lightness
// that reads on the app's dark ground, and it is always written out as #rrggbb: the value
// reaches a style attribute, and hex is the one form that cannot be anything but a colour.

export type HSL = { h: number; s: number; l: number };

const HEX = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i;

/** Says a string is #rgb or #rrggbb. */
export function isHex(s: string): boolean {
  return HEX.test(s.trim());
}

export function hexToHsl(hex: string): HSL | null {
  let d = hex.trim().slice(1);
  if (!isHex(hex)) return null;
  if (d.length === 3) d = [...d].map((c) => c + c).join('');
  const [r, g, b] = [0, 2, 4].map((i) => parseInt(d.slice(i, i + 2), 16) / 255);
  return rgbToHsl(r, g, b);
}

/** r, g, b in 0..1. */
export function rgbToHsl(r: number, g: number, b: number): HSL {
  const max = Math.max(r, g, b);
  const min = Math.min(r, g, b);
  const l = (max + min) / 2;
  const c = max - min;
  if (c === 0) return { h: 0, s: 0, l };
  const s = c / (1 - Math.abs(2 * l - 1));
  let h: number;
  if (max === r) h = ((g - b) / c) % 6;
  else if (max === g) h = (b - r) / c + 2;
  else h = (r - g) / c + 4;
  return { h: (h * 60 + 360) % 360, s, l };
}

export function hslToHex({ h, s, l }: HSL): string {
  const c = (1 - Math.abs(2 * l - 1)) * s;
  const x = c * (1 - Math.abs(((h / 60) % 2) - 1));
  const m = l - c / 2;
  const [r, g, b] =
    h < 60 ? [c, x, 0] : h < 120 ? [x, c, 0] : h < 180 ? [0, c, x] : h < 240 ? [0, x, c] : h < 300 ? [x, 0, c] : [c, 0, x];
  return '#' + [r, g, b].map((v) => Math.round((v + m) * 255).toString(16).padStart(2, '0')).join('');
}

// The band a name colour is held to, on a dark ground.
const MIN_L = 0.62;
const MAX_L = 0.82;

/** The colour pulled into the band that reads on the dark ground, as #rrggbb. */
export function readable(hex: string): string {
  const c = hexToHsl(hex);
  if (!c) return '';
  return hslToHex({ h: c.h, s: c.s, l: Math.min(Math.max(c.l, MIN_L), MAX_L) });
}

/** A steady colour from a name, for someone with no picture to take one from. */
export function nameColour(name: string): string {
  let h = 0;
  for (const ch of name.trim().toLowerCase()) h = (h * 31 + ch.codePointAt(0)!) >>> 0;
  return hslToHex({ h: h % 360, s: 0.55, l: 0.7 });
}

/**
 * The k-th of n colours spread evenly round the wheel from one, keeping its saturation and
 * lightness: for characters who share a picture (a card of several people), whose portraits
 * would otherwise give them all the same colour. The 0th is the colour itself.
 */
export function spreadHue(hex: string, k: number, n: number): string {
  const c = hexToHsl(hex);
  if (!c || n <= 1 || k <= 0) return c ? hslToHex(c) : '';
  return hslToHex({ ...c, h: (c.h + (360 * k) / n) % 360 });
}

/**
 * The most vivid hue of a picture, from its RGBA pixels (as a canvas gives them), or '' when
 * it has none (a grey or empty picture). Hues are binned, each pixel weighted by how vivid it
 * is, so a red jumper outweighs a wider spread of skin and a dull background.
 */
export function vividHue(pixels: Uint8ClampedArray | number[]): string {
  const BINS = 36;
  const weight = new Array<number>(BINS).fill(0);
  const hue = new Array<number>(BINS).fill(0);
  const sat = new Array<number>(BINS).fill(0);
  for (let i = 0; i + 3 < pixels.length; i += 4) {
    if (pixels[i + 3] < 128) continue;
    const c = rgbToHsl(pixels[i] / 255, pixels[i + 1] / 255, pixels[i + 2] / 255);
    // Vivid: saturated and away from black and white.
    const w = c.s * c.s * (1 - Math.abs(2 * c.l - 1));
    if (w < 0.05) continue;
    const bin = Math.floor(c.h / (360 / BINS)) % BINS;
    weight[bin] += w;
    hue[bin] += c.h * w;
    sat[bin] += c.s * w;
  }
  let best = -1;
  for (let b = 0; b < BINS; b++) if (weight[b] > 0 && (best < 0 || weight[b] > weight[best])) best = b;
  if (best < 0) return '';
  const s = Math.min(Math.max(sat[best] / weight[best], 0.45), 0.85);
  return hslToHex({ h: hue[best] / weight[best], s, l: 0.68 });
}
