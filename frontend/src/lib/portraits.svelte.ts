// Portrait cache.
//
// A portrait crosses the Go/JS boundary as a data URI, which is cheap once and wasteful
// repeatedly: the transcript re-renders on every streamed token, and PlayView reloads after
// every turn. So each portrait is fetched once per version and held here.
//
// The cache key includes the version the store bumps on every write, so a replaced portrait
// can never be served from a stale entry — the new version is simply a key that has not been
// fetched yet. Old entries are dropped when their character is re-fetched at a new version.

import { PortraitService } from '../../bindings/ipg/internal/app';

// Rune-backed so a component reading a portrait re-renders when the fetch lands, with no
// subscription bookkeeping — the same approach as the locale in i18n.
const loaded = $state<Record<string, string>>({});
const inFlight = new Set<string>();

function keyFor(characterId: string, version: number): string {
  return `${characterId}:${version}`;
}

/**
 * The portrait for a character at a given version, or '' when there is none yet.
 *
 * Returns synchronously and starts a fetch on a miss, so a component can render initials
 * immediately and get the picture when it arrives.
 */
export function portraitFor(characterId: string, version: number): string {
  if (!characterId) return '';
  const key = keyFor(characterId, version);
  const hit = loaded[key];
  if (hit !== undefined) return hit;

  if (!inFlight.has(key)) {
    inFlight.add(key);
    void (async () => {
      try {
        loaded[key] = (await PortraitService.Get(characterId)) ?? '';
      } catch {
        // A portrait that will not load is not worth an error message: the caller falls
        // back to initials, which is a perfectly good face for someone who has none.
        loaded[key] = '';
      } finally {
        inFlight.delete(key);
      }
    })();
  }
  return '';
}

/**
 * Forget every cached version of one character.
 *
 * Called after setting or clearing a portrait: the version has moved, so the old entry can
 * never be read again, and keeping it would leak the bytes for the life of the session.
 */
export function forgetPortrait(characterId: string): void {
  const prefix = `${characterId}:`;
  for (const key of Object.keys(loaded)) {
    if (key.startsWith(prefix)) delete loaded[key];
  }
}

/**
 * One of a character's expression portraits at a given version, or '' until it has loaded
 * (or when it is gone): the caller draws the main portrait meanwhile.
 */
export function expressionFor(characterId: string, label: string, version: number): string {
  if (!characterId || !label) return '';
  const key = `${characterId}:x:${label}:${version}`;
  const hit = loaded[key];
  if (hit !== undefined) return hit;
  if (!inFlight.has(key)) {
    inFlight.add(key);
    void (async () => {
      try {
        loaded[key] = (await PortraitService.GetExpression(characterId, label)) ?? '';
      } catch {
        loaded[key] = '';
      } finally {
        inFlight.delete(key);
      }
    })();
  }
  return '';
}

// Whole pictures for the stage, cached the same way: by character, label and version.
function cached(key: string, load: () => Promise<string>): string {
  const hit = loaded[key];
  if (hit !== undefined) return hit;
  if (!inFlight.has(key)) {
    inFlight.add(key);
    void (async () => {
      try {
        loaded[key] = (await load()) ?? '';
      } catch {
        loaded[key] = '';
      } finally {
        inFlight.delete(key);
      }
    })();
  }
  return '';
}

/** One expression's whole sprite, or '' until loaded (or when none is kept). */
export function spriteFor(characterId: string, label: string, version: number): string {
  if (!characterId || !label) return '';
  return cached(`${characterId}:s:${label}:${version}`, () => PortraitService.GetSprite(characterId, label));
}

/** A character's whole main picture, or '' until loaded (or when none is kept). */
export function stageFor(characterId: string, version: number): string {
  if (!characterId) return '';
  return cached(`${characterId}:stage:${version}`, () => PortraitService.GetStage(characterId));
}

/** A place's backdrop, or '' until loaded (or when it has none). */
export function backdropFor(locationId: string, version: number): string {
  if (!locationId || version <= 0) return '';
  return cached(`${locationId}:backdrop:${version}`, () => PortraitService.GetBackdrop(locationId));
}
