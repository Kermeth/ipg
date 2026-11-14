// One way to confirm, everywhere: a small question that opens beside the button that asked
// (Confirm.svelte, mounted once in App.svelte), always on screen, instead of the browser's
// confirm() box or an inline question that can open out of sight.

export type Question = {
  message: string;
  // The confirming button's words; the default is "Continue".
  ok: string;
  // A destructive answer: the button is red and the cancel button takes the focus.
  danger: boolean;
  // An optional checkbox asked with it (deleting a character's card lore, say).
  check: { label: string; value: boolean } | null;
  // Where the question opens: next to this element, else in the middle of the window.
  anchor: Element | null;
  answer: (ok: boolean, checked: boolean) => void;
};

// Raw, not deep: a question is compared by identity when it is answered, and a deep proxy of
// it would never be the object that was asked.
class Asking {
  current = $state.raw<Question | null>(null);
}
export const asking = new Asking();

// The last element pressed, for when the button that asked does not keep the focus.
let pressed: Element | null = null;
if (typeof window !== 'undefined') {
  window.addEventListener('pointerdown', (e) => (pressed = e.target as Element | null), true);
}

function anchorNow(): Element | null {
  const focused = document.activeElement;
  if (focused && focused !== document.body && focused.isConnected) return focused;
  return pressed?.isConnected ? pressed : null;
}

type Options = { ok?: string; danger?: boolean };

/** Asks with a checkbox; resolves to whether it was confirmed and the box's last state. */
export function askCheck(
  message: string,
  check: { label: string; value: boolean },
  opts: Options = {},
): Promise<{ ok: boolean; checked: boolean }> {
  // A second question answers the first with no.
  asking.current?.answer(false, false);
  return new Promise((resolve) => {
    const q: Question = {
      message,
      ok: opts.ok ?? '',
      danger: opts.danger ?? false,
      check: check.label ? { ...check } : null,
      anchor: anchorNow(),
      answer: (ok, checked) => {
        if (asking.current === q) asking.current = null;
        resolve({ ok, checked });
      },
    };
    asking.current = q;
  });
}

/** Asks a yes/no question beside the button that was pressed. */
export async function ask(message: string, opts: Options = {}): Promise<boolean> {
  return (await askCheck(message, { label: '', value: false }, opts)).ok;
}
