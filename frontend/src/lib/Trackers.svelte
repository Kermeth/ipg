<script lang="ts">
  import { Events } from '@wailsio/runtime';
  import { ChatService } from '../../bindings/ipg/internal/app';
  import type { TrackerView, TrackedCharacter, TrackerOptions } from '../../bindings/ipg/internal/app/models';
  import Avatar from './Avatar.svelte';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import { describeDelta, parseItems } from './trackers';
  import { shortDuration } from './clock';

  // The app's own story state: what everyone wears, carries and feels, and how they regard the
  // player. The model reports changes after each reply; everything here can be edited by hand.
  let {
    worldId,
    busy,
    onclose,
    onchange,
  }: { worldId: string; busy: boolean; onclose: () => void; onchange: () => void } = $props();

  let view = $state<TrackerView | null>(null);
  let errorCode = $state('');
  let working = $state(false);
  // The character being edited, and the form.
  let editing = $state('');
  let outfit = $state('');
  let items = $state('');
  let mood = $state('');
  let relation = $state('');
  let closeness = $state(0);

  const people = $derived(view?.characters ?? []);
  const here = $derived(people.filter((c) => c.isPlayer || c.present));
  const others = $derived(people.filter((c) => !c.isPlayer && !c.present));
  const latest = $derived(view?.changes ?? []);

  $effect(() => {
    const id = worldId;
    void refresh(id);
    const off = Events.On('trackers.updated', (e: any) => {
      if (e.data?.worldId === id) void refresh(id);
    });
    const offState = Events.On('chat.state', (e: any) => {
      const d = e.data;
      if (d?.worldId === id && d.background && view) view.running = d.state !== 'idle';
    });
    return () => {
      off();
      offState();
    };
  });

  async function refresh(id = worldId) {
    try {
      view = await ChatService.Trackers(id);
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function act(call: () => Promise<TrackerView>, changesChat = false) {
    errorCode = '';
    working = true;
    try {
      view = await call();
      if (changesChat) onchange();
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      working = false;
    }
  }

  function edit(c: TrackedCharacter) {
    editing = c.id;
    outfit = c.state.outfit;
    items = (c.state.inventory ?? []).join('\n');
    mood = c.state.mood;
    relation = c.state.relation;
    closeness = c.state.closeness;
  }

  async function save(c: TrackedCharacter) {
    await act(() => ChatService.SaveState(worldId, c.id, {
      outfit, inventory: parseItems(items), mood, relation, closeness: Math.round(closeness),
    }));
    if (!errorCode) editing = '';
  }

  async function setOption(key: keyof TrackerOptions, value: boolean) {
    if (!view) return;
    await act(() => ChatService.SetTrackerOptions(worldId, { ...view!.options, [key]: value }));
  }

  function closenessLabel(n: number): string {
    return n > 0 ? `+${n}` : String(n);
  }
</script>

{#snippet card(c: TrackedCharacter)}
  <div class="card">
    <header>
      <Avatar characterId={c.id} version={c.portraitVersion} name={c.name} size="sm" />
      <strong class="grow">{c.name}</strong>
      {#if editing !== c.id}
        <button class="icon-btn" disabled={busy || working} onclick={() => edit(c)}>{t('chat.edit')}</button>
      {/if}
    </header>
    {#if editing === c.id}
      <label class="field">
        <span class="label">{t('trackers.outfit')}</span>
        <input class="input" bind:value={outfit} />
      </label>
      <label class="field">
        <span class="label">{t('trackers.inventory')}</span>
        <textarea class="input" rows="3" bind:value={items} placeholder={t('trackers.inventoryHint')}></textarea>
      </label>
      <label class="field">
        <span class="label">{t('trackers.mood')}</span>
        <input class="input" bind:value={mood} />
      </label>
      {#if !c.isPlayer}
        <label class="field">
          <span class="label">{t('trackers.relation')}</span>
          <input class="input" bind:value={relation} />
        </label>
        <label class="field">
          <span class="label">{t('trackers.closeness')} ({closenessLabel(closeness)})</span>
          <input type="range" min="-10" max="10" step="1" bind:value={closeness} />
        </label>
      {/if}
      <div class="row">
        <button class="btn small" disabled={working} onclick={() => save(c)}>{t('map.save')}</button>
        <button class="btn small ghost" onclick={() => (editing = '')}>{t('chat.cancel')}</button>
      </div>
    {:else}
      <dl>
        {#if c.state.mood}<dt>{t('trackers.mood')}</dt><dd>{c.state.mood}</dd>{/if}
        {#if !c.isPlayer && (c.state.relation || c.state.closeness)}
          <dt>{t('trackers.relation')}</dt>
          <dd>
            {c.state.relation || '—'}
            <span class="meter" title={closenessLabel(c.state.closeness)}>
              <span class="fill" class:neg={c.state.closeness < 0}
                style="inline-size: {Math.abs(c.state.closeness) * 5}%; {c.state.closeness < 0 ? 'inset-inline-end: 50%' : 'inset-inline-start: 50%'}"></span>
            </span>
          </dd>
        {/if}
        {#if c.state.outfit}<dt>{t('trackers.outfit')}</dt><dd>{c.state.outfit}</dd>{/if}
        {#if c.state.inventory?.length}
          <dt>{t('trackers.inventory')}</dt>
          <dd class="chips">{#each c.state.inventory as it}<span class="chip">{it}</span>{/each}</dd>
        {/if}
      </dl>
      {#if !c.state.mood && !c.state.outfit && !c.state.inventory?.length && !c.state.relation && !c.state.closeness}
        <p class="hint">{t('trackers.nothingYet')}</p>
      {/if}
    {/if}
  </div>
{/snippet}

<aside class="drawer">
  <header class="top">
    <strong>{t('trackers.title')}</strong>
    <button class="icon-btn" onclick={onclose} aria-label={t('chat.cancel')}>×</button>
  </header>
  {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
  {#if view}
    <div class="status">
      {#if view.running}
        <span class="hint"><span class="pulse"></span> {t('trackers.running')}</span>
      {:else if view.unread > 0}
        <span class="hint">{t('trackers.unread', { n: view.unread })}</span>
      {:else}
        <span class="hint">{t('trackers.upToDate')}</span>
      {/if}
      <span class="grow"></span>
      <button class="btn small ghost" disabled={busy || working || view.unread === 0}
        onclick={() => act(() => ChatService.UpdateTrackers(worldId), true)}>{t('trackers.updateNow')}</button>
      <button class="btn small ghost" disabled={busy || working || !view.canUndo}
        onclick={() => act(() => ChatService.UndoTrackers(worldId), true)}>{t('trackers.undo')}</button>
    </div>

    {#if latest.length}
      <div class="changes">
        <span class="label">{t('trackers.lastChange')}</span>
        {#each describeDelta(latest[0].delta, t, shortDuration) as line}
          <p>{line}</p>
        {/each}
        {#if latest.length > 1}
          <details>
            <summary>{t('trackers.earlier')}</summary>
            {#each latest.slice(1) as ch (ch.id)}
              <div class="older">
                {#each describeDelta(ch.delta, t, shortDuration) as line}<p>{line}</p>{/each}
              </div>
            {/each}
          </details>
        {/if}
      </div>
    {/if}

    <div class="list">
      {#each here as c (c.id)}
        {@render card(c)}
      {/each}
      {#if others.length}
        <details>
          <summary>{t('trackers.others', { n: others.length })}</summary>
          {#each others as c (c.id)}
            {@render card(c)}
          {/each}
        </details>
      {/if}
    </div>

    <details class="options">
      <summary>{t('trackers.options')}</summary>
      <label><input type="checkbox" checked={view.options.auto}
        onchange={(e) => setOption('auto', e.currentTarget.checked)} /> {t('trackers.auto')}</label>
      <p class="hint">{t('trackers.autoHint')}</p>
      <label><input type="checkbox" checked={view.options.time}
        onchange={(e) => setOption('time', e.currentTarget.checked)} /> {t('trackers.kindTime')}</label>
      <label><input type="checkbox" checked={view.options.wardrobe}
        onchange={(e) => setOption('wardrobe', e.currentTarget.checked)} /> {t('trackers.kindWardrobe')}</label>
      <label><input type="checkbox" checked={view.options.relations}
        onchange={(e) => setOption('relations', e.currentTarget.checked)} /> {t('trackers.kindRelations')}</label>
      <label><input type="checkbox" checked={view.options.presence}
        onchange={(e) => setOption('presence', e.currentTarget.checked)} /> {t('trackers.kindPresence')}</label>
    </details>
  {/if}
</aside>

<style>
  .drawer {
    position: fixed;
    inset-block: 0;
    inset-inline-end: 0;
    z-index: 15;
    display: flex;
    flex-direction: column;
    gap: 0.7rem;
    inline-size: min(24rem, 92vw);
    padding: 1rem 1.1rem;
    overflow-y: auto;
    border-inline-start: 1px solid var(--border);
    background: var(--bg);
    box-shadow: -8px 0 24px rgb(0 0 0 / 25%);
  }

  .top,
  .status,
  .row,
  .card header {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }

  .top {
    justify-content: space-between;
  }

  .grow {
    flex: 1;
    min-inline-size: 0;
  }

  .pulse {
    display: inline-block;
    inline-size: 0.45rem;
    block-size: 0.45rem;
    border-radius: 50%;
    background: var(--accent);
    animation: pulse 1s ease-in-out infinite alternate;
  }

  @keyframes pulse {
    from { opacity: 0.3; }
    to { opacity: 1; }
  }

  .changes {
    padding: 0.55rem 0.7rem;
    border-radius: 8px;
    background: var(--bg-raised);
    font-size: 0.85rem;
  }

  .changes p {
    margin: 0.2rem 0 0;
  }

  .changes summary,
  .list summary,
  .options summary {
    cursor: pointer;
    font-size: 0.85rem;
    color: var(--fg-muted);
  }

  .older {
    margin-block-start: 0.4rem;
    padding-block-start: 0.3rem;
    border-block-start: 1px solid var(--border);
    color: var(--fg-muted);
  }

  .list {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }

  .card {
    display: flex;
    flex-direction: column;
    gap: 0.45rem;
    padding: 0.6rem 0.7rem;
    border: 1px solid var(--border);
    border-radius: 10px;
  }

  details .card {
    margin-block-start: 0.5rem;
  }

  dl {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 0.25rem 0.7rem;
    margin: 0;
    font-size: 0.87rem;
  }

  dt {
    color: var(--fg-faint);
    font-size: 0.78rem;
    padding-block-start: 0.1rem;
  }

  dd {
    margin: 0;
    min-inline-size: 0;
  }

  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 0.25rem;
  }

  .chip {
    padding: 0.05rem 0.45rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    font-size: 0.8rem;
  }

  .meter {
    position: relative;
    display: block;
    block-size: 0.3rem;
    margin-block-start: 0.3rem;
    border-radius: 999px;
    background: var(--bg-raised);
  }

  .meter::after {
    content: '';
    position: absolute;
    inset-block: -2px;
    inset-inline-start: 50%;
    inline-size: 1px;
    background: var(--fg-faint);
  }

  .fill {
    position: absolute;
    inset-block: 0;
    border-radius: 999px;
    background: var(--ok);
  }

  .fill.neg {
    background: var(--bad);
  }

  .label {
    font-size: 0.7rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--fg-faint);
  }

  .options {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    font-size: 0.88rem;
  }

  .options label {
    display: block;
    margin-block-start: 0.35rem;
  }
</style>
