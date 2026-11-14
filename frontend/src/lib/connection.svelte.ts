// Whether a model server answers, for the header's status chip. A probe is several round
// trips and an embedding call, so it runs on start and when Settings closes, never on a timer.
import { SettingsService } from '../../bindings/ipg/internal/app';
import type { ConnectionStatus } from '../../bindings/ipg/internal/app/models';

export const connection = $state<{ status: ConnectionStatus | null; checking: boolean }>({
  status: null,
  checking: false,
});

export async function recheck(): Promise<void> {
  if (connection.checking) return;
  connection.checking = true;
  try {
    connection.status = await SettingsService.CheckConnection();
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
