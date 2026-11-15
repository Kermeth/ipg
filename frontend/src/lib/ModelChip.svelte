<script lang="ts">
  // The model connection at a glance, in the header: a click opens Settings, and the select
  // beside it switches profile (local, OpenRouter, custom) without opening anything.
  import { connection, PROFILES, serverName, switchProfile, type Profile } from './connection.svelte';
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

<span class="wrap">
  <button class="chip {kind}" onclick={onopen} title={t('chip.open')}>
    <span class="dot" aria-hidden="true"></span>{label}
  </button>
  {#if connection.profile}
    <select
      class="switch"
      value={connection.profile}
      disabled={connection.checking}
      title={t('chip.switch')}
      aria-label={t('chip.switch')}
      onchange={(e) => void switchProfile(e.currentTarget.value as Profile)}
    >
      {#each PROFILES as p (p)}
        <option value={p}>{t(`settings.profile.${p}`)}</option>
      {/each}
    </select>
  {/if}
</span>

<style>
  .wrap {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
  }

  .switch {
    padding: 0.15rem 0.4rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    background: var(--bg-input);
    color: var(--fg-muted);
    font: inherit;
    font-size: 0.8rem;
    cursor: pointer;
    --wails-draggable: no-drag;
  }

  .switch:hover {
    color: var(--fg);
  }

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
