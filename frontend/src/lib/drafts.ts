// What is typed in the composer and not sent, one per world, so leaving the chat (another tab,
// another world, closing the app) does not lose it. Kept by the browser, on this computer.

const key = (worldId: string) => `ipg.draft.${worldId}`;

// Used alone when the browser keeps nothing.
const memory = new Map<string, string>();

export function loadDraft(worldId: string): string {
  try {
    return localStorage.getItem(key(worldId)) ?? '';
  } catch {
    return memory.get(worldId) ?? '';
  }
}

/** Blank text forgets the draft. */
export function saveDraft(worldId: string, text: string): void {
  const keep = text.trim() !== '';
  try {
    if (keep) localStorage.setItem(key(worldId), text);
    else localStorage.removeItem(key(worldId));
  } catch {
    if (keep) memory.set(worldId, text);
    else memory.delete(worldId);
  }
}
