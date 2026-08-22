<script lang="ts">
  import { ObjectiveService } from '../../bindings/ipg';
  import type { ObjectiveView, ObjectiveEntry } from '../../bindings/ipg/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  let { campaignId }: { campaignId: string } = $props();

  let view = $state<ObjectiveView | null>(null);
  let errorCode = $state('');

  let adding = $state(false);
  let editing = $state('');
  let title = $state('');
  let detail = $state('');
  let nextStep = $state('');
  let placeId = $state('');

  let showLog = $state(false);

  const all = $derived(view?.objectives ?? []);
  const open = $derived(all.filter((o) => o.status === 'active' || o.status === 'blocked'));
  const closed = $derived(all.filter((o) => o.status === 'achieved' || o.status === 'abandoned'));
  const places = $derived(view?.places ?? []);
  const movements = $derived(view?.movements ?? []);
  const maxProgress = $derived(view?.maxProgress ?? 3);

  $effect(() => {
    const id = campaignId;
    void refresh(id);
  });

  async function refresh(id = campaignId) {
    try {
      view = await ObjectiveService.View(id);
      errorCode = '';
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  function reset() {
    title = '';
    detail = '';
    nextStep = '';
    placeId = '';
  }

  function startEditing(o: ObjectiveEntry) {
    editing = o.id;
    adding = false;
    title = o.title;
    detail = o.detail;
    nextStep = o.nextStep;
    placeId = o.placeId;
  }

  async function save(o?: ObjectiveEntry) {
    if (!title.trim()) return;
    errorCode = '';
    try {
      await ObjectiveService.Save({
        campaignId,
        id: o?.id ?? '',
        title,
        detail,
        nextStep,
        placeId,
        status: o?.status ?? '',
        progress: o?.progress ?? 0,
      });
      adding = false;
      editing = '';
      reset();
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
  }

  async function advance(o: ObjectiveEntry, delta: number) {
    errorCode = '';
    try {
      await ObjectiveService.Advance(campaignId, o.id, delta);
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
  }

  async function close(o: ObjectiveEntry, status: string) {
    errorCode = '';
    try {
      await ObjectiveService.Close(campaignId, o.id, status);
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
  }

  async function reopen(o: ObjectiveEntry) {
    errorCode = '';
    try {
      await ObjectiveService.Reopen(campaignId, o.id);
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
  }

  async function block(o: ObjectiveEntry) {
    errorCode = '';
    try {
      await ObjectiveService.Save({
        campaignId,
        id: o.id,
        title: o.title,
        detail: o.detail,
        nextStep: o.nextStep,
        placeId: o.placeId,
        status: o.status === 'blocked' ? 'active' : 'blocked',
        progress: o.progress,
      });
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
  }

  async function drop(o: ObjectiveEntry) {
    if (!confirm(t('objectives.confirmDrop', { title: o.title }))) return;
    errorCode = '';
    try {
      await ObjectiveService.Drop(campaignId, o.id);
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
  }
</script>

{#snippet editor(o: ObjectiveEntry | undefined)}
  <form class="editor" onsubmit={(e) => { e.preventDefault(); save(o); }}>
    <label>
      {t('objectives.title')}
      <input bind:value={title} placeholder={t('objectives.titlePlaceholder')} />
    </label>
    <label>
      {t('objectives.detail')}
      <textarea bind:value={detail} rows="2" placeholder={t('objectives.detailPlaceholder')}></textarea>
    </label>
    <div class="fields">
      <label>
        {t('objectives.nextStep')}
        <input bind:value={nextStep} placeholder={t('objectives.nextStepPlaceholder')} />
      </label>
      {#if places.length > 0}
        <label>
          {t('objectives.place')}
          <select bind:value={placeId}>
            <option value="">{t('objectives.nowhere')}</option>
            {#each places as p (p.id)}
              <option value={p.id}>{p.name}</option>
            {/each}
          </select>
        </label>
      {/if}
    </div>
    <div class="actions">
      <button type="submit" disabled={!title.trim()}>{t('objectives.save')}</button>
      <button
        type="button"
        class="link"
        onclick={() => { adding = false; editing = ''; reset(); }}
      >
        {t('cast.cancel')}
      </button>
    </div>
  </form>
{/snippet}

<section class="objectives">
  <header>
    <div>
      <h3>{t('objectives.heading')}</h3>
      <p class="hint">{t('objectives.hint')}</p>
    </div>
    {#if !adding}
      <button onclick={() => { adding = true; editing = ''; reset(); }}>{t('objectives.new')}</button>
    {/if}
  </header>

  {#if errorCode}
    <p class="error">{tError(errorCode)}</p>
  {/if}

  {#if adding}
    {@render editor(undefined)}
  {/if}

  {#if open.length === 0 && !adding}
    <p class="empty">{t('objectives.empty')}</p>
  {/if}

  <ul class="list">
    {#each open as o (o.id)}
      <li class:blocked={o.status === 'blocked'}>
        {#if editing === o.id}
          {@render editor(o)}
        {:else}
          <div class="row">
            <span class="what">{o.title}</span>
            <!-- The same word the Narrator is given, so the panel and the prompt cannot
                 describe one objective two different ways. -->
            <span class="progress">{t(`progress.${o.progress}`)}</span>
            {#if o.status === 'blocked'}
              <span class="badge">{t('objectives.stuck')}</span>
            {/if}
            {#if o.placeName}
              <span class="where">{o.placeName}</span>
            {/if}
          </div>
          {#if o.detail}
            <p class="detail">{o.detail}</p>
          {/if}
          {#if o.nextStep}
            <p class="step">{t('objectives.next', { step: o.nextStep })}</p>
          {/if}
          <div class="tools">
            <button class="link" onclick={() => advance(o, -1)} disabled={o.progress === 0}>
              {t('objectives.back')}
            </button>
            <button class="link" onclick={() => advance(o, 1)} disabled={o.progress >= maxProgress}>
              {t('objectives.on')}
            </button>
            <button class="link" onclick={() => block(o)}>
              {o.status === 'blocked' ? t('objectives.unblock') : t('objectives.block')}
            </button>
            <button class="link" onclick={() => close(o, 'achieved')}>{t('objectives.done')}</button>
            <button class="link" onclick={() => close(o, 'abandoned')}>{t('objectives.giveUp')}</button>
            <button class="link" onclick={() => startEditing(o)}>{t('cast.edit')}</button>
          </div>
        {/if}
      </li>
    {/each}
  </ul>

  {#if closed.length > 0}
    <h4>{t('objectives.settled')}</h4>
    <ul class="list closed">
      {#each closed as o (o.id)}
        <li>
          <div class="row">
            <span class="what">{o.title}</span>
            <span class="progress">{t(`objectiveStatus.${o.status}`)}</span>
            <div class="tools">
              <button class="link" onclick={() => reopen(o)}>{t('objectives.reopen')}</button>
              <button class="link" onclick={() => drop(o)}>{t('cast.delete')}</button>
            </div>
          </div>
        </li>
      {/each}
    </ul>
  {/if}

  {#if movements.length > 0}
    <button class="link" onclick={() => (showLog = !showLog)}>
      {showLog ? t('objectives.hideLog') : t('objectives.showLog')}
    </button>
    {#if showLog}
      <!-- What was proposed beside what landed. The same argument as the chronicle log: a
           quest that quietly advanced is invisible, and by the time it matters the scene that
           moved it is twenty turns back. -->
      <ul class="log">
        {#each movements as m, i (i)}
          <li>
            <span class="turn">{t('rail.turn', { n: m.atTurn })}</span>
            <span class="source">{t(`objectiveSource.${m.source}`)}</span>
            <code>{m.proposed} → {m.applied}</code>
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</section>

<style>
  .objectives { display: flex; flex-direction: column; gap: 0.7rem; }

  header { display: flex; align-items: start; justify-content: space-between; gap: 1rem; }
  h3 { margin: 0; font-size: 1rem; }
  h4 {
    margin: 0.4rem 0 0;
    font-size: 0.7rem;
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .hint { margin: 0.15rem 0 0; font-size: 0.78rem; color: var(--fg-faint); }
  .error { margin: 0; color: var(--bad); font-size: 0.88rem; }
  .empty { margin: 0; color: var(--fg-muted); font-size: 0.9rem; }

  .list { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 0.55rem; }

  .list > li {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
    padding: 0.55rem 0.75rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
  }
  .list > li.blocked { border-color: color-mix(in srgb, var(--bad) 35%, var(--border)); }
  .list.closed > li { opacity: 0.65; }

  .row { display: flex; align-items: baseline; gap: 0.5rem; flex-wrap: wrap; }
  .what { font-weight: 600; font-size: 0.94rem; }

  .progress, .where {
    font-size: 0.72rem;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .badge {
    padding: 0.05rem 0.4rem;
    border-radius: 999px;
    background: color-mix(in srgb, var(--bad) 20%, transparent);
    font-size: 0.66rem;
    font-weight: 700;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    color: var(--bad);
  }

  .detail { margin: 0; font-size: 0.86rem; color: var(--fg-muted); line-height: 1.5; }
  .step { margin: 0; font-size: 0.8rem; color: var(--fg-faint); font-style: italic; }

  .tools { display: flex; gap: 0.6rem; flex-wrap: wrap; margin-block-start: 0.2rem; }
  .row .tools { margin-inline-start: auto; margin-block-start: 0; }

  .log { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 0.2rem; }
  .log li { display: flex; gap: 0.5rem; align-items: baseline; font-size: 0.76rem; color: var(--fg-faint); }
  .log .turn { min-inline-size: 4.5rem; }
  .log .source { min-inline-size: 5rem; }
  .log code { font-family: ui-monospace, 'Cascadia Code', Consolas, monospace; }

  .editor { display: flex; flex-direction: column; gap: 0.5rem; }
  .fields { display: flex; gap: 0.7rem; flex-wrap: wrap; }
  .fields label { flex: 1; min-inline-size: 10rem; }

  label { display: flex; flex-direction: column; gap: 0.2rem; font-size: 0.78rem; color: var(--fg-muted); }
  .actions { display: flex; align-items: center; gap: 0.6rem; }

  input, textarea, select {
    inline-size: 100%;
    padding-block: 0.35rem;
    padding-inline: 0.55rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
    font-size: 0.88rem;
  }

  button {
    padding-block: 0.4rem;
    padding-inline: 0.9rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: var(--accent);
    color: var(--accent-fg);
    font: inherit;
    font-size: 0.86rem;
    font-weight: 600;
    cursor: pointer;
  }
  button:disabled { opacity: 0.45; cursor: default; }

  button.link {
    align-self: flex-start;
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg-muted);
    font-weight: 400;
    font-size: 0.76rem;
    text-decoration: underline;
  }
</style>
