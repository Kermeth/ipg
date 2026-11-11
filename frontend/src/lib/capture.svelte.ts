// Whether model answers are being kept for the replay bench (Settings → Debugging). The flag
// buttons show only while they are, since there is nothing to flag otherwise.

import { SettingsService } from '../../bindings/ipg/internal/app';

const state = $state({ on: false, loaded: false });

/** Says whether answers are being kept; loads it once on first read. */
export function capturing(): boolean {
  if (!state.loaded) {
    state.loaded = true;
    void SettingsService.GetCapture()
      .then((s) => (state.on = s.on))
      .catch(() => {});
  }
  return state.on;
}

/** Called by Settings after the toggle changes. */
export function setCapturing(on: boolean): void {
  state.loaded = true;
  state.on = on;
}
