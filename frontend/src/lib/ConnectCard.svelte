<script lang="ts">
  // "Connect a model": shown while no model server answers, so a new player learns that one is
  // needed and how to get it. It draws nothing until the first probe has failed, and goes away
  // by itself once a server answers.
  import { Browser } from '@wailsio/runtime';
  import { SettingsService } from '../../bindings/ipg/internal/app';
  import { connection, recheck, switchProfile } from './connection.svelte';
  import { codeOf } from './errors';
  import { t, tError } from './i18n/index.svelte';

  let { onsettings }: { onsettings?: () => void } = $props();

  const KOBOLD = 'https://github.com/LostRuins/koboldcpp/releases/latest';
  const KEYS = 'https://openrouter.ai/settings/keys';

  // '' follows the profile in use until the player picks a side.
  let picked = $state<'' | 'local' | 'online'>('');
  const side = $derived(picked || (connection.profile === 'openrouter' ? 'online' : 'local'));

  const status = $derived(connection.status);
  let apiKey = $state('');
  let model = $state('');
  let hasKey = $state(false);
  let busy = $state(false);
  let errorCode = $state('');
  let linkFailed = $state('');
  const waiting = $derived(busy || connection.checking);
  const online = $derived(connection.profile === 'openrouter');
  const models = $derived(online ? (status?.server.models ?? []) : []);
  // The key works, so what is left is the model.
  const choosing = $derived(online && status?.errorCode === 'ERR_CHOOSE_MODEL');

  $effect(() => {
    if (!online) return;
    void SettingsService.GetSettings().then((s) => {
      hasKey = s.hasApiKey;
      if (!model) model = s.chatModel;
    }).catch(() => {});
  });

  async function openLink(url: string) {
    linkFailed = '';
    try {
      await Browser.OpenURL(url);
    } catch {
      linkFailed = url;
    }
  }

  async function checkLocal() {
    if (connection.profile === 'local') await recheck();
    else await switchProfile('local');
  }

  // Saves onto what the OpenRouter profile already holds, so its other fields are kept.
  async function connectOnline(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    errorCode = '';
    try {
      if (!online) await switchProfile('openrouter');
      const s = await SettingsService.GetSettings();
      connection.status = await SettingsService.SaveConnection({
        profile: 'openrouter',
        baseUrl: s.baseUrl,
        apiKey,
        clearApiKey: false,
        chatModel: model.trim() || s.chatModel,
        embedModel: s.embedModel,
      });
      apiKey = '';
      hasKey = (await SettingsService.GetSettings()).hasApiKey;
    } catch (err) {
      errorCode = codeOf(err);
    } finally {
      busy = false;
    }
  }
</script>

{#if status && !status.connected}
  <section class="connect" aria-label={t('connect.title')}>
    <h3>{t('connect.title')}</h3>
    <p>{t('connect.intro')}</p>
    <div class="sides">
      <button type="button" class="btn ghost" aria-pressed={side === 'local'} disabled={waiting}
        onclick={() => (picked = 'local')}>{t('connect.local')}</button>
      <button type="button" class="btn ghost" aria-pressed={side === 'online'} disabled={waiting}
        onclick={() => (picked = 'online')}>{t('connect.online')}</button>
    </div>

    {#if side === 'local'}
      <p class="hint">{t('connect.local.about')}</p>
      <ol>
        <li>{t('connect.local.step1')}
          <button type="button" class="link" onclick={() => openLink(KOBOLD)}>{t('connect.local.getKobold')}</button></li>
        <li>{t('connect.local.step2')}</li>
        <li>{t('connect.local.step3')}</li>
      </ol>
      <div class="row">
        <button type="button" class="btn" disabled={waiting} onclick={checkLocal}>
          {waiting ? t('settings.checking') : t('connect.check')}
        </button>
        {#if !waiting && connection.profile === 'local'}
          <span class="hint">
            {status.errorCode === 'ERR_LLM_UNREACHABLE' ? t('connect.waiting', { url: status.baseUrl }) : tError(status.errorCode)}
          </span>
        {/if}
      </div>
    {:else}
      <p class="hint">{t('connect.online.about')}
        <button type="button" class="link" onclick={() => openLink(KEYS)}>{t('connect.online.getKey')}</button></p>
      <form onsubmit={connectOnline}>
        <label>
          <span>{t('settings.apiKey')}</span>
          <input class="input" type="password" bind:value={apiKey} disabled={waiting} autocomplete="off"
            spellcheck="false" placeholder={online && hasKey ? t('connect.online.keySaved') : ''} />
        </label>
        {#if models.length > 0}
          <label>
            <span>{t('settings.chatModel')}</span>
            <input class="input" bind:value={model} list="connect-models" disabled={waiting} autocomplete="off"
              spellcheck="false" placeholder={t('settings.model.choose')} />
          </label>
          <datalist id="connect-models">
            {#each models as m (m)}<option value={m}></option>{/each}
          </datalist>
        {/if}
        <div class="row">
          <button type="submit" class="btn"
            disabled={waiting || (!apiKey.trim() && !(online && hasKey)) || (choosing && !model.trim())}>
            {waiting ? t('settings.checking') : t('connect.online.connect')}
          </button>
          {#if !waiting && online && (hasKey || status.errorCode !== 'ERR_LLM_AUTH')}
            <span class="hint" class:bad={!choosing}>{tError(status.errorCode)}</span>
          {/if}
        </div>
      </form>
    {/if}

    {#if errorCode}<p class="bad">{tError(errorCode)}</p>{/if}
    {#if linkFailed}<p class="bad">{t('connect.linkFailed', { url: linkFailed })}</p>{/if}
    {#if onsettings}
      <button type="button" class="link" onclick={onsettings}>{t('connect.other')}</button>
    {/if}
  </section>
{/if}

<style>
  .connect {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    padding: 1rem 1.1rem;
    border: 1px solid var(--accent);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  h3 { margin: 0; font-size: 1rem; font-weight: 600; }
  p { margin: 0; line-height: 1.5; }
  .hint { color: var(--fg-muted); font-size: 0.9rem; }
  .bad { color: var(--bad); overflow-wrap: anywhere; }

  .sides, .row { display: flex; flex-wrap: wrap; align-items: center; gap: 0.6rem; }
  .sides [aria-pressed='true'] { border-color: var(--accent); font-weight: 600; }

  ol {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    margin: 0;
    padding-inline-start: 1.3rem;
    line-height: 1.5;
  }

  form { display: flex; flex-direction: column; gap: 0.75rem; }
  label { display: flex; flex-direction: column; gap: 0.3rem; font-size: 0.9rem; }

  .link {
    align-self: start;
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    font: inherit;
    font-size: 0.9rem;
    text-decoration: underline;
    cursor: pointer;
  }
</style>
