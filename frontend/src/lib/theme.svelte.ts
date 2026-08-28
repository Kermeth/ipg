// The active palette, and the CSS custom properties it drives.
//
// Module-level runes, like the i18n locale: reading `palettes()` or `activeId()` inside a
// component makes that component re-render when either changes, with no subscription
// bookkeeping. The colours themselves are applied to the document element rather than passed
// down as props, so a run anywhere in the app is coloured by one stylesheet rule.

import { ThemeService } from '../../bindings/ipg/internal/app';
import type { Palette } from '../../bindings/ipg/internal/theme/models';

let all = $state<Palette[]>([]);
let active = $state('');
let loaded = $state(false);

export function palettes(): Palette[] {
  return all;
}

export function activeId(): string {
  return active;
}

/** The palette in force, or undefined before the first load completes. */
export function activePalette(): Palette | undefined {
  return all.find((p) => p.id === active);
}

export function isLoaded(): boolean {
  return loaded;
}

/**
 * Paint the document with a palette.
 *
 * The three colours reach the DOM only through these three properties. Everything upstream —
 * the hex-only rule in internal/theme, the validation on save and again on read — exists to
 * protect this one line, because a custom property is a place where a string becomes CSS.
 */
export function apply(p: Palette | undefined): void {
  const root = document.documentElement;
  if (!p) {
    for (const name of ['action', 'speech', 'plain']) {
      root.style.removeProperty(`--prose-${name}`);
    }
    return;
  }
  root.style.setProperty('--prose-action', p.action);
  root.style.setProperty('--prose-speech', p.speech);
  root.style.setProperty('--prose-plain', p.plain);
}

/** Adopt a set returned by the backend, which is the authority on what exists. */
function adopt(set: { palettes: Palette[] | null; activeId: string }): void {
  all = set.palettes ?? [];
  active = set.activeId;
  loaded = true;
  apply(activePalette());
}

/**
 * Load the palettes once at startup.
 *
 * Failure is deliberately swallowed: the stylesheet carries a full set of fallback colours,
 * so a theme that cannot be read costs the user their colour choice and nothing else. Refusing
 * to render the app because a preference did not load would be the worse trade by far.
 */
export async function load(): Promise<void> {
  try {
    adopt(await ThemeService.List());
  } catch {
    loaded = true;
  }
}

export async function choose(id: string): Promise<void> {
  adopt(await ThemeService.SetActive(id));
}

export async function save(p: Palette): Promise<void> {
  adopt(await ThemeService.Save(p));
}

export async function remove(id: string): Promise<void> {
  adopt(await ThemeService.Delete(id));
}

/**
 * Show a palette without saving it, so the editor's colour pickers change the transcript
 * under the cursor. `revert()` puts the saved one back when the edit is abandoned.
 */
export function preview(p: Palette): void {
  apply(p);
}

export function revert(): void {
  apply(activePalette());
}
