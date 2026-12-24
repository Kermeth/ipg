/** The chat's keyboard shortcuts: which key does what, and the list the help popup shows. */

export type ShortcutAction =
  | 'help'
  | 'search'
  | 'escape'
  | 'regenerate'
  | 'continue'
  | 'impersonate'
  | 'talk'
  | 'roll'
  | 'stage'
  | 'preview'
  | 'swipePrev'
  | 'swipeNext';

/** Alt with a key, by physical key so any layout works. AltGr (Ctrl+Alt on Windows) never
 *  counts: on many layouts it types characters such as @ and €. */
const ALT: Record<string, ShortcutAction> = {
  KeyR: 'regenerate',
  KeyC: 'continue',
  KeyI: 'impersonate',
  KeyT: 'talk',
  KeyD: 'roll',
  KeyS: 'stage',
  KeyP: 'preview',
  ArrowLeft: 'swipePrev',
  ArrowRight: 'swipeNext',
};

type Keyish = Pick<KeyboardEvent, 'key' | 'code' | 'altKey' | 'ctrlKey' | 'metaKey' | 'shiftKey'>;

/** The shortcut a key press means on the chat screen, or null. */
export function shortcutOf(e: Keyish): ShortcutAction | null {
  if (e.key === 'F1' || ((e.ctrlKey || e.metaKey) && !e.altKey && (e.key === '/' || e.code === 'Slash'))) return 'help';
  if ((e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.code === 'KeyF') return 'search';
  if (e.key === 'Escape' && !e.altKey && !e.ctrlKey && !e.metaKey) return 'escape';
  if (e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey) return ALT[e.code] ?? null;
  return null;
}

/** What each action's key is called, for button titles. */
export const KEY_LABEL: Partial<Record<ShortcutAction, string>> = {
  regenerate: 'Alt+R',
  continue: 'Alt+C',
  impersonate: 'Alt+I',
  talk: 'Alt+T',
  roll: 'Alt+D',
  stage: 'Alt+S',
  preview: 'Alt+P',
  escape: 'Esc',
  help: 'F1',
  search: 'Ctrl+F',
};

/** "Regenerate (Alt+R)". */
export function withKey(label: string, action: ShortcutAction): string {
  const k = KEY_LABEL[action];
  return k ? `${label} (${k})` : label;
}

/** The help popup's list, in groups; each item's text is the i18n key `keys.<id>`. */
export const SHORTCUT_GROUPS: { id: string; items: { keys: string[]; id: string }[] }[] = [
  {
    id: 'writing',
    items: [
      { keys: ['Enter'], id: 'send' },
      { keys: ['Shift', 'Enter'], id: 'newline' },
      { keys: ['↑'], id: 'editLast' },
      { keys: ['Ctrl', 'Enter'], id: 'saveEdit' },
      { keys: ['Esc'], id: 'cancelEdit' },
    ],
  },
  {
    id: 'story',
    items: [
      { keys: ['Alt', 'R'], id: 'regenerate' },
      { keys: ['Alt', 'C'], id: 'continue' },
      { keys: ['Alt', 'I'], id: 'impersonate' },
      { keys: ['Alt', 'T'], id: 'talk' },
      { keys: ['Alt', 'D'], id: 'roll' },
      { keys: ['Alt', '←'], id: 'swipePrev' },
      { keys: ['Alt', '→'], id: 'swipeNext' },
      { keys: ['Esc'], id: 'stop' },
    ],
  },
  {
    id: 'view',
    items: [
      { keys: ['Alt', 'S'], id: 'stage' },
      { keys: ['Alt', 'P'], id: 'preview' },
      { keys: ['Ctrl', 'F'], id: 'search' },
      { keys: ['F1'], id: 'help' },
    ],
  },
];
