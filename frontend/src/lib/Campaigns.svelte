<script lang="ts">
  import { CampaignService } from '../../bindings/ipg';
  import type { Campaign, NewCampaign } from '../../bindings/ipg/internal/store/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  let { onOpen }: { onOpen: (id: string) => void } = $props();

  let campaigns = $state<Campaign[]>([]);
  let languages = $state<string[]>(['en']);
  let creating = $state(false);
  let busy = $state(false);
  let errorCode = $state('');

  let draft = $state<NewCampaign>(blank());

  function blank(): NewCampaign {
    return {
      name: '',
      brief: '',
      narrativeLang: 'en',
      characterName: '',
      persona: '',
    } as NewCampaign;
  }

  $effect(() => {
    void (async () => {
      // Go slices arrive as T[] | null: a nil slice crosses the boundary as null.
      languages = (await CampaignService.Languages()) ?? ['en'];
      await refresh();
    })();
  });

  async function refresh() {
    try {
      campaigns = (await CampaignService.List()) ?? [];
      errorCode = '';
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function create(event: Event) {
    event.preventDefault();
    busy = true;
    try {
      const sheet = await CampaignService.Create(draft);
      draft = blank();
      creating = false;
      await refresh();
      onOpen(sheet.campaign.id);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  async function remove(id: string) {
    if (!confirm(t('campaigns.confirmDelete'))) return;
    busy = true;
    try {
      await CampaignService.Delete(id);
      await refresh();
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }
</script>

<section class="panel">
  <header class="head">
    <h2>{t('campaigns.title')}</h2>
    {#if !creating}
      <button onclick={() => (creating = true)}>{t('campaigns.new')}</button>
    {/if}
  </header>

  {#if errorCode}
    <p class="error">{tError(errorCode)}</p>
  {/if}

  {#if creating}
    <form class="form" onsubmit={create}>
      <label class="field">
        <span class="label">{t('campaigns.name')}</span>
        <input bind:value={draft.name} placeholder={t('campaigns.namePlaceholder')} required />
      </label>

      <label class="field">
        <span class="label">{t('campaigns.brief')}</span>
        <textarea bind:value={draft.brief} rows="3" placeholder={t('campaigns.briefPlaceholder')}
        ></textarea>
        <span class="hint">{t('campaigns.briefHint')}</span>
      </label>

      <label class="field">
        <span class="label">{t('campaigns.narrativeLang')}</span>
        <select bind:value={draft.narrativeLang}>
          {#each languages as code (code)}
            <option value={code}>{t(`lang.${code}`)}</option>
          {/each}
        </select>
        <span class="hint">{t('campaigns.narrativeLangHint')}</span>
      </label>

      <hr />

      <label class="field">
        <span class="label">{t('campaigns.characterName')}</span>
        <input bind:value={draft.characterName}
               placeholder={t('campaigns.characterNamePlaceholder')} required />
      </label>

      <label class="field">
        <span class="label">{t('campaigns.persona')}</span>
        <textarea bind:value={draft.persona} rows="2"
                  placeholder={t('campaigns.personaPlaceholder')}></textarea>
      </label>

      <div class="actions">
        <button type="submit" disabled={busy}>{t('campaigns.create')}</button>
        <button type="button" class="ghost" onclick={() => { creating = false; draft = blank(); }}>
          {t('campaigns.cancel')}
        </button>
      </div>
    </form>
  {:else if campaigns.length === 0}
    <p class="empty">{t('campaigns.empty')}</p>
  {:else}
    <ul class="list">
      {#each campaigns as c (c.id)}
        <li>
          <div class="meta">
            <strong>{c.name}</strong>
            {#if c.brief}<p class="brief">{c.brief}</p>{/if}
            <p class="sub">
              <span class="badge">{t(`lang.${c.narrativeLang}`)}</span>
              <span>{t('campaigns.turns', { n: c.turnCounter })}</span>
            </p>
          </div>
          <div class="row">
            <button onclick={() => onOpen(c.id)}>{t('campaigns.open')}</button>
            <button class="ghost danger" onclick={() => remove(c.id)} disabled={busy}>
              {t('campaigns.delete')}
            </button>
          </div>
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  .panel {
    display: flex;
    flex-direction: column;
    gap: 1.25rem;
    max-inline-size: 48rem;
  }

  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
  }

  h2 { margin: 0; font-size: 1.25rem; font-weight: 600; }

  .form {
    display: flex;
    flex-direction: column;
    gap: 1rem;
    padding: 1.25rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  hr { inline-size: 100%; border: 0; border-block-start: 1px solid var(--border); margin: 0; }

  .field { display: flex; flex-direction: column; gap: 0.4rem; }
  .label { font-size: 0.85rem; font-weight: 600; color: var(--fg-muted); }
  .hint { font-size: 0.8rem; color: var(--fg-faint); line-height: 1.45; }

  input, textarea, select {
    inline-size: 100%;
    padding-block: 0.55rem;
    padding-inline: 0.7rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
    resize: vertical;
  }

  .actions, .row { display: flex; gap: 0.5rem; }

  button {
    padding-block: 0.5rem;
    padding-inline: 0.9rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: var(--accent);
    color: var(--accent-fg);
    font: inherit;
    font-weight: 600;
    cursor: pointer;
  }

  button:disabled { opacity: 0.55; cursor: default; }

  button.ghost {
    background: transparent;
    border-color: var(--border);
    color: var(--fg);
  }

  button.ghost.danger:hover:not(:disabled) {
    border-color: var(--bad);
    color: var(--bad);
  }

  .list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.6rem; }

  .list li {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 1rem;
    padding: 0.9rem 1rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .meta { display: flex; flex-direction: column; gap: 0.3rem; min-inline-size: 0; }
  .brief { margin: 0; font-size: 0.88rem; color: var(--fg-muted); }
  .sub { margin: 0; display: flex; gap: 0.6rem; align-items: center; font-size: 0.8rem; color: var(--fg-faint); }

  .badge {
    padding-block: 0.1rem;
    padding-inline: 0.4rem;
    border: 1px solid var(--border);
    border-radius: 5px;
  }

  .empty { color: var(--fg-muted); margin: 0; }
  .error { margin: 0; color: var(--bad); font-size: 0.9rem; }
</style>
