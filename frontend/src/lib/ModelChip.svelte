<script lang="ts">
  // The model connection at a glance, in the header: a click opens Settings.
  import { connection, serverName } from './connection.svelte';
  import { t } from './i18n/index.svelte';

  let { onopen }: { onopen: () => void } = $props();

  const s = $derived(connection.status);
  const kind = $derived(connection.checking && !s ? 'checking' : s?.connected ? 'ok' : 'bad');
  const label = $derived(
    kind === 'checking'
      ? t('chip.checking')
      : kind === 'ok' && s
        ? t('chip.connected', { name: serverName(s) })
        : t('chip.none'),
  );
</script>

<button class="chip {kind}" onclick={onopen} title={t('chip.open')}>
  <span class="dot" aria-hidden="true"></span>{label}
</button>

<style>
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    padding: 0.2rem 0.65rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    background: transparent;
    color: var(--fg-muted);
    font: inherit;
    font-size: 0.8rem;
    white-space: nowrap;
    cursor: pointer;
    --wails-draggable: no-drag;
  }

  .chip:hover {
    color: var(--fg);
    border-color: var(--fg-faint);
  }

  .dot {
    inline-size: 0.5rem;
    block-size: 0.5rem;
    border-radius: 50%;
    background: var(--fg-faint);
  }

  .ok .dot {
    background: var(--ok);
  }

  .bad {
    border-color: color-mix(in srgb, var(--bad) 45%, var(--border));
  }

  .bad .dot {
    background: var(--bad);
  }
</style>
