// The light of the hour on the stage: a tint laid over the scene and how much it is dimmed,
// from the story clock. Pure, so it can be tested under node; Go owns the clock, this only
// turns its hour into colours.
//
// Keyframes through the day, blended between neighbours (across midnight too), so the stage
// shifts a little with every minute that passes rather than jumping at an hour.

export type Light = {
  /** The tint colour, #rrggbb (it reaches a style attribute). */
  tint: string;
  /** How strongly the tint is laid over the backdrop, 0..1. */
  alpha: number;
  /** Brightness of the backdrop, 0..1. */
  dim: number;
  /** Brightness of the people, who are lit less than the scene so they stay readable. */
  figures: number;
};

type Key = { at: number; tint: [number, number, number]; alpha: number; dim: number; figures: number };

const h = (hours: number, minutes = 0) => hours * 60 + minutes;

const KEYS: Key[] = [
  { at: h(0), tint: [26, 42, 108], alpha: 0.45, dim: 0.55, figures: 0.8 }, // night
  { at: h(4, 30), tint: [26, 42, 108], alpha: 0.45, dim: 0.55, figures: 0.8 },
  { at: h(6), tint: [255, 154, 107], alpha: 0.24, dim: 0.82, figures: 0.94 }, // dawn
  { at: h(7, 30), tint: [255, 232, 192], alpha: 0.08, dim: 1, figures: 1 }, // morning
  { at: h(12), tint: [255, 255, 255], alpha: 0, dim: 1, figures: 1 }, // midday
  { at: h(16), tint: [255, 210, 122], alpha: 0.12, dim: 1, figures: 1 }, // afternoon
  { at: h(18, 30), tint: [255, 122, 69], alpha: 0.3, dim: 0.8, figures: 0.93 }, // dusk
  { at: h(20), tint: [74, 58, 138], alpha: 0.38, dim: 0.65, figures: 0.86 }, // evening
  { at: h(22), tint: [26, 42, 108], alpha: 0.45, dim: 0.55, figures: 0.8 }, // night
];

// Under a roof: daylight through windows, a little dimmer than outside, then warm lamplight
// from evening to morning instead of moonlight.
const INDOOR_KEYS: Key[] = [
  { at: h(0), tint: [255, 150, 60], alpha: 0.26, dim: 0.72, figures: 0.93 }, // lamps
  { at: h(5), tint: [255, 150, 60], alpha: 0.26, dim: 0.72, figures: 0.93 },
  { at: h(7), tint: [255, 236, 205], alpha: 0.06, dim: 0.95, figures: 1 }, // morning windows
  { at: h(12), tint: [255, 255, 255], alpha: 0, dim: 0.95, figures: 1 },
  { at: h(17), tint: [255, 214, 150], alpha: 0.1, dim: 0.92, figures: 1 }, // late sun
  { at: h(19, 30), tint: [255, 150, 60], alpha: 0.26, dim: 0.72, figures: 0.93 }, // lamps lit
];

const DAY = 24 * 60;

function hex([r, g, b]: number[]): string {
  return '#' + [r, g, b].map((v) => Math.round(Math.min(Math.max(v, 0), 255)).toString(16).padStart(2, '0')).join('');
}

/** The light at a minute of the day (any integer: it wraps), outdoors or under a roof. */
export function lightAt(minuteOfDay: number, indoors = false): Light {
  const keys = indoors ? INDOOR_KEYS : KEYS;
  const m = ((Math.round(minuteOfDay) % DAY) + DAY) % DAY;
  let i = keys.length - 1;
  while (i > 0 && keys[i].at > m) i--;
  const a = keys[i];
  const b = keys[i + 1] ?? { ...keys[0], at: DAY };
  const t = b.at === a.at ? 0 : (m - a.at) / (b.at - a.at);
  const mix = (x: number, y: number) => x + (y - x) * t;
  return {
    tint: hex(a.tint.map((v, k) => mix(v, b.tint[k]))),
    alpha: Math.round(mix(a.alpha, b.alpha) * 1000) / 1000,
    dim: Math.round(mix(a.dim, b.dim) * 1000) / 1000,
    figures: Math.round(mix(a.figures, b.figures) * 1000) / 1000,
  };
}
