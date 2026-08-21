<script lang="ts">
  import { SettingsService } from '../../bindings/ipg';
  import type { ConnectionStatus } from '../../bindings/ipg/models';
  import { LOCALES, t, tError, locale, setLocale, isLocale } from './i18n/index.svelte';
  import Palettes from './Palettes.svelte';

  let endpoint = $state('');
  let status = $state<ConnectionStatus | null>(null);
  let checking = $state(false);

  // Load persisted settings, then probe once so the screen opens with a real state
  // rather than an optimistic one.
  $effect(() => {
    void (async () => {
      const s = await SettingsService.GetSettings();
      endpoint = s.endpoint;
      setLocale(s.uiLang);
      await check();
    })();
  });

  async function check() {
    checking = true;
    try {
      status = await SettingsService.CheckConnection();
    } finally {
      checking = false;
    }
  }

  async function save() {
    checking = true;
    try {
      status = await SettingsService.SetEndpoint(endpoint);
    } finally {
      checking = false;
    }
  }

  async function changeLanguage(e: Event) {
    const next = (e.currentTarget as HTMLSelectElement).value;
    if (!isLocale(next)) return;
    setLocale(next);
    await SettingsService.SetUILanguage(next);
  }
</script>

<section class="panel">
  <h2>{t('settings.title')}</h2>

  <label class="field">
    <span class="label">{t('settings.language')}</span>
    <select value={locale()} onchange={changeLanguage}>
      {#each Object.entries(LOCALES) as [code, name] (code)}
        <option value={code}>{name}</option>
      {/each}
    </select>
    <span class="hint">{t('settings.language.hint')}</span>
  </label>

  <Palettes />

  <label class="field">
    <span class="label">{t('settings.endpoint')}</span>
    <div class="row">
      <input
        type="url"
        bind:value={endpoint}
        placeholder="http://localhost:5001"
        spellcheck="false"
        autocomplete="off"
      />
      <button onclick={save} disabled={checking}>{t('settings.save')}</button>
    </div>
    <span class="hint">{t('settings.endpoint.hint')}</span>
  </label>

  <div class="status" class:ok={status?.connected} class:bad={status && !status.connected}>
    {#if checking}
      <span class="dot pending"></span>
      <span>{t('settings.checking')}</span>
    {:else if status?.connected}
      <span class="dot ok"></span>
      <div class="status-body">
        <strong>{t('status.connected')}</strong>
        <dl>
          <dt>{t('status.model')}</dt>
          <dd>{status.model}</dd>
          <dt>{t('status.context')}</dt>
          <dd>{t('status.tokens', { n: status.maxContext })}</dd>
          {#if status.version}
            <dt>{t('status.version')}</dt>
            <dd>{status.version}</dd>
          {/if}
        </dl>
        <p class="embeddings">
          {status.embeddings ? t('status.embeddings.on') : t('status.embeddings.off')}
        </p>
      </div>
    {:else if status}
      <span class="dot bad"></span>
      <div class="status-body">
        <strong>{t('status.disconnected')}</strong>
        <p>{tError(status.errorCode)}</p>
        <button class="ghost" onclick={check}>{t('settings.recheck')}</button>
      </div>
    {/if}
  </div>
</section>

<style>
  .panel {
    display: flex;
    flex-direction: column;
    gap: 1.5rem;
    max-inline-size: 44rem;
  }

  h2 {
    margin: 0;
    font-size: 1.25rem;
    font-weight: 600;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
  }

  .label {
    font-size: 0.85rem;
    font-weight: 600;
    color: var(--fg-muted);
  }

  .hint {
    font-size: 0.8rem;
    color: var(--fg-faint);
    line-height: 1.45;
  }

  .row {
    display: flex;
    gap: 0.5rem;
  }

  input,
  select {
    flex: 1;
    padding-block: 0.55rem;
    padding-inline: 0.7rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
  }

  input:focus-visible,
  select:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }

  button {
    padding-block: 0.55rem;
    padding-inline: 1rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: var(--accent);
    color: var(--accent-fg);
    font: inherit;
    font-weight: 600;
    cursor: pointer;
  }

  button:disabled {
    opacity: 0.55;
    cursor: default;
  }

  button.ghost {
    background: transparent;
    border-color: var(--border);
    color: var(--fg);
    align-self: start;
  }

  .status {
    display: flex;
    gap: 0.7rem;
    padding: 0.9rem 1rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .status.ok {
    border-color: color-mix(in srgb, var(--ok) 45%, var(--border));
  }

  .status.bad {
    border-color: color-mix(in srgb, var(--bad) 45%, var(--border));
  }

  .status-body {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .dot {
    inline-size: 0.6rem;
    block-size: 0.6rem;
    border-radius: 50%;
    margin-block-start: 0.35rem;
    flex: none;
  }
  .dot.ok { background: var(--ok); }
  .dot.bad { background: var(--bad); }
  .dot.pending { background: var(--fg-faint); }

  dl {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 0.15rem 0.8rem;
    margin: 0;
    font-size: 0.9rem;
  }

  dt { color: var(--fg-muted); }
  dd { margin: 0; font-variant-numeric: tabular-nums; }

  p { margin: 0; font-size: 0.9rem; line-height: 1.5; }
  .embeddings { color: var(--fg-faint); font-size: 0.82rem; }
</style>
