/**
 * Whether the screen currently open is holding edits nothing has written yet.
 *
 * A module-level rune, like the palette and the portrait cache, because the thing that needs
 * the answer is the tab bar in App.svelte and the thing that knows it is whichever editor
 * happens to be mounted. Passing it up through props would mean every tab's component
 * declaring a callback it does not otherwise need.
 *
 * `.svelte.ts` is what makes a rune legal outside a component — renaming this to `.ts` breaks
 * it silently at build time.
 *
 * There is deliberately ONE flag rather than a registry: exactly one campaign tab is mounted
 * at a time, so a second claimant would mean a bug rather than a case to support. Whoever
 * sets it must clear it when they unmount, which `$effect`'s cleanup does for free:
 *
 *     $effect(() => {
 *       markUnsaved(dirty);
 *       return () => markUnsaved(false);
 *     });
 */

let pending = $state(false);

/** Called by an editor whenever its dirty state changes, and with false as it unmounts. */
export function markUnsaved(value: boolean) {
  pending = value;
}

export function hasUnsaved(): boolean {
  return pending;
}
