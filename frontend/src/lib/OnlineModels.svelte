<script lang="ts">
  // The suggested OpenRouter models: one click puts the model's name in the field beside it.
  import { Browser } from '@wailsio/runtime';
  import { t } from './i18n/index.svelte';
  import { offered } from './models';

  // `listed` is what the server serves, empty while unknown.
  let { model = $bindable(), listed = [], disabled = false }: {
    model: string; listed?: string[]; disabled?: boolean;
  } = $props();

  const shown = $derived(offered(listed));
  let linkFailed = $state('');

  async function prices() {
    linkFailed = '';
    const url = 'https://openrouter.ai/' + (model.trim() || 'models');
    try {
      await Browser.OpenURL(url);
    } catch {
      linkFailed = url;
    }
  }
</script>

{#if shown.length > 0}
  <div class="online" role="group" aria-label={t('online.title')}>
    <span class="hint">{t('online.title')}</span>
    {#each shown as m (m.id)}
      <button type="button" class="pick" aria-pressed={model.trim() === m.id} {disabled} onclick={() => (model = m.id)}>
        <strong>{m.name}</strong>
        <span class="hint">{t(m.about)} · {t('online.cost', { usd: m.usd })}</span>
      </button>
    {/each}
    <span class="hint">{t('online.costHint')}
      <button type="button" class="link" onclick={prices}>{t('online.prices')}</button></span>
    {#if linkFailed}<span class="bad">{t('connect.linkFailed', { url: linkFailed })}</span>{/if}
  </div>
{/if}

<style>
  .online { display: flex; flex-direction: column; gap: 0.4rem; }
  .hint { color: var(--fg-muted); font-size: 0.9rem; }
  .bad { color: var(--bad); font-size: 0.9rem; overflow-wrap: anywhere; }

  .pick {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 0.15rem 0.6rem;
    padding: 0.5rem 0.7rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: none;
    color: inherit;
    font: inherit;
    text-align: start;
    cursor: pointer;
  }
  .pick[aria-pressed='true'] { border-color: var(--accent); }
  .pick:disabled { opacity: 0.6; cursor: default; }

  .link {
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    font: inherit;
    text-decoration: underline;
    cursor: pointer;
  }
</style>
