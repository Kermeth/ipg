/** Story-time helpers. Go breaks the clock down (world.At); this only formats and does arithmetic. */

export const MINUTES_PER_DAY = 24 * 60;

export interface ClockParts {
  minutes: number;
  day: number;
  hour: number;
  minute: number;
  part: string;
  date: string;
}

export function hhmm(c: { hour: number; minute: number }): string {
  return `${String(c.hour).padStart(2, '0')}:${String(c.minute).padStart(2, '0')}`;
}

/**
 * The date label: a calendar date in the UI's language when the world has a calendar,
 * otherwise null so the caller shows "Day N". Dates are parsed as UTC so no time zone
 * shifts them a day.
 */
export function calendarLabel(date: string, locale: string): string | null {
  if (!date) return null;
  const d = new Date(`${date}T00:00:00Z`);
  if (Number.isNaN(d.getTime())) return null;
  return new Intl.DateTimeFormat(locale, {
    weekday: 'long', day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC',
  }).format(d);
}

/** Minutes to add to reach the next given hour (tomorrow if it has passed today). */
export function untilNext(minutes: number, hour: number): number {
  const today = minutes % MINUTES_PER_DAY;
  let delta = hour * 60 - today;
  if (delta <= 0) delta += MINUTES_PER_DAY;
  return delta;
}

/** The parts of the day in order (Go's world.Part* keys), with the hour a jump to each lands
 *  on: inside the part as Go bounds it (world.PartOf), at the hour a scene there would open. */
export const PART_HOURS: { part: string; hour: number }[] = [
  { part: 'dawn', hour: 6 },
  { part: 'morning', hour: 8 },
  { part: 'midday', hour: 12 },
  { part: 'afternoon', hour: 15 },
  { part: 'evening', hour: 19 },
  { part: 'night', hour: 22 },
];

/** A journey time, short: "25 min", "1 h 30 min", "2 d 3 h". */
export function shortDuration(minutes: number): string {
  if (minutes <= 0) return '0 min';
  const d = Math.floor(minutes / MINUTES_PER_DAY);
  const h = Math.floor((minutes % MINUTES_PER_DAY) / 60);
  const m = minutes % 60;
  const parts: string[] = [];
  if (d) parts.push(`${d} d`);
  if (h) parts.push(`${h} h`);
  if (m && !d) parts.push(`${m} min`);
  return parts.join(' ');
}

/** A sign for each part of the day (Go's world.Part* keys), shown on the time chip. */
const PART_EMOJI: Record<string, string> = {
  night: '🌙',
  dawn: '🌅',
  morning: '🌤️',
  midday: '☀️',
  afternoon: '🌇',
  evening: '🌆',
};

export function partEmoji(part: string): string {
  return PART_EMOJI[part] ?? '';
}
