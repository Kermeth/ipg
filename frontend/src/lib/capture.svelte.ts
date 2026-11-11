// Whether model answers are being kept for the replay bench (Settings → Debugging). The flag
// buttons show only while they are, since there is nothing to flag otherwise.
//
// capturing() is read inside templates, so it must never write state: Svelte throws
// state_unsafe_mutation on a write during a template expression, which kills the component's
// rendering (the chat lost its messages that way). The value is loaded once, when this module
// is first imported, and the write happens later, in the promise.

import { SettingsService } from '../../bindings/ipg/internal/app';

const state = $state({ on: false });

void SettingsService.GetCapture()
  .then((s) => (state.on = s.on))
  .catch(() => {});

/** Says whether answers are being kept. Pure read: safe in templates and $derived. */
export function capturing(): boolean {
  return state.on;
}

/** Called by Settings after the toggle changes. */
export function setCapturing(on: boolean): void {
  state.on = on;
}
