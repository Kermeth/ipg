// "Write for me" writes over the composer. What the player had typed is kept beside it, so it
// can be put back.

/** What to keep when a draft is about to replace text: the player's own words, or what was
 *  already kept when text is only the last draft (`drafted`), untouched. */
export function keepTyped(text: string, drafted: string, kept: string): string {
  if (!text.trim()) return '';
  return drafted && text === drafted ? kept : text;
}
