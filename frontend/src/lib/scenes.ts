import { calendarLabel, hhmm } from './clock';

// How a scene of the trail is named on screen: its card's title, else its place, else its
// number in the story. Go keeps the parts; this only words them.

type Translate = (key: string, vars?: Record<string, string | number>) => string;

export interface SceneParts {
  n: number;
  title: string;
  place: string;
  clock: { day: number; hour: number; minute: number; date: string } | null;
}

/** The scene's name: its title, else where it was, else "Scene n" (n counts from 1). */
export function sceneName(s: SceneParts, t: Translate): string {
  return s.title.trim() || s.place.trim() || t('trail.sceneN', { n: s.n });
}

/** When it began ("Day 2 · 14:30", or the calendar date), or "" from before the clock. */
export function sceneWhen(s: SceneParts, locale: string, t: Translate): string {
  if (!s.clock) return '';
  const day = calendarLabel(s.clock.date, locale) ?? t('scene.day', { n: s.clock.day });
  return `${day} · ${hhmm(s.clock)}`;
}
