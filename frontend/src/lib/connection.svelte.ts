// Whether a model server answers, for the header's status chip. A probe is several round
// trips and an embedding call, so it runs on start and when Settings closes, never on a timer.
import { SettingsService } from '../../bindings/ipg/internal/app';
import type { ConnectionStatus } from '../../bindings/ipg/internal/app/models';

export const PROFILES = ['local', 'openrouter', 'custom'] as const;
export type Profile = (typeof PROFILES)[number];

export const connection = $state<{ status: ConnectionStatus | null; checking: boolean; profile: Profile | '' }>({
  status: null,
  checking: false,
  profile: '',
});

/** Switches the live connection to another profile (each keeps its own address, key and
 * models) and reports whether its server answers. */
export async function switchProfile(id: Profile): Promise<ConnectionStatus | null> {
  connection.checking = true;
  try {
    connection.status = await SettingsService.SwitchProfile(id);
    connection.profile = id;
  } catch {
    connection.status = null;
  } finally {
    connection.checking = false;
  }
  return connection.status;
}

export async function recheck(): Promise<void> {
  if (connection.checking) return;
  connection.checking = true;
  try {
    const [status, settings] = await Promise.all([SettingsService.CheckConnection(), SettingsService.GetSettings()]);
    connection.status = status;
    connection.profile = settings.profile as Profile;
  } catch {
    connection.status = null;
  } finally {
    connection.checking = false;
  }
}

/** The server's short name: KoboldCpp when it says so, else the host it is on. */
export function serverName(s: ConnectionStatus): string {
  if (s.server.kobold) return 'KoboldCpp';
  try {
    return new URL(s.baseUrl).host;
  } catch {
    return s.baseUrl;
  }
}
