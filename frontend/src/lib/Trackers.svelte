<script lang="ts">
  import { Events } from '@wailsio/runtime';
  import { ChatService } from '../../bindings/ipg/internal/app';
  import type { TrackerView, TrackedCharacter, TrackerOptions } from '../../bindings/ipg/internal/app/models';
  import type { Thread } from '../../bindings/ipg/internal/store/models';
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

  // Open threads: the story's loose ends. A thread being edited ('new' for one being added).
  const threads = $derived(view?.threads ?? []);
  const openThreads = $derived(threads.filter((th) => th.status === 'open'));
  const seeds = $derived(threads.filter((th) => th.status === 'seed'));
  const closedThreads = $derived(threads.filter((th) => th.status === 'resolved' || th.status === 'faded'));
  const places = $derived(view?.places ?? []);
  let editingThread = $state('');
  let threadText = $state('');
  let threadNote = $state('');
  let threadPlace = $state('');

  function placeName(id: string): string {
    return places.find((p) => p.id === id)?.name ?? '';
  }

  function editThread(th: Thread | null) {
    editingThread = th?.id ?? 'new';
    threadText = th?.text ?? '';
    threadNote = th?.note ?? '';
    threadPlace = th?.locationId ?? '';
  }

  async function saveThread() {
    const input = { text: threadText, note: threadNote, locationId: threadPlace };
    const id = editingThread;
    await act(() => id === 'new'
      ? ChatService.AddThread(worldId, input)
      : ChatService.SaveThread(worldId, id, input));
    if (!errorCode) editingThread = '';
  }

  function setStatus(th: Thread, status: string) {
    return act(() => ChatService.SetThreadStatus(worldId, th.id, status));
  }

  function removeThread(th: Thread) {
    return act(() => ChatService.DeleteThread(worldId, th.id));
  }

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

{#snippet threadForm()}
  <div class="thread">
    <label class="field">
      <span class="label">{t('threads.text')}</span>
      <input class="input" bind:value={threadText} placeholder={t('threads.textHint')} maxlength="140" />
    </label>
    <label class="field">
      <span class="label">{t('threads.note')}</span>
      <input class="input" bind:value={threadNote} maxlength="140" />
    </label>
    {#if places.length}
      <label class="field">
        <span class="label">{t('threads.place')}</span>
        <select class="input" bind:value={threadPlace}>
          <option value="">{t('threads.noPlace')}</option>
          {#each places as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
        </select>
      </label>
    {/if}
    <div class="row">
      <button class="btn small" disabled={working || !threadText.trim()} onclick={saveThread}>{t('map.save')}</button>
      <button class="btn small ghost" onclick={() => (editingThread = '')}>{t('chat.cancel')}</button>
    </div>
  </div>
{/snippet}

{#snippet threadCard(th: Thread)}
  {#if editingThread === th.id}
    {@render threadForm()}
  {:else}
    <div class="thread">
      <p class="thread-text">{th.text}</p>
      {#if th.note}<p class="thread-note">{th.note}</p>{/if}
      {#if th.locationId && placeName(th.locationId)}<span class="chip">{placeName(th.locationId)}</span>{/if}
      <div class="row">
        <button class="icon-btn" disabled={busy || working} onclick={() => editThread(th)}>{t('chat.edit')}</button>
        <button class="icon-btn" disabled={busy || working} onclick={() => setStatus(th, 'resolved')}>{t('threads.resolve')}</button>
        <button class="icon-btn" disabled={busy || working} onclick={() => setStatus(th, 'faded')}>{t('threads.fade')}</button>
      </div>
    </div>
  {/if}
{/snippet}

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

    <section class="threads">
      <div class="row">
        <span class="label grow">{t('threads.title')}</span>
        {#if editingThread !== 'new'}
          <button class="btn small ghost" disabled={busy || working} onclick={() => editThread(null)}>{t('threads.add')}</button>
        {/if}
      </div>
      {#if editingThread === 'new'}{@render threadForm()}{/if}
      {#each openThreads as th (th.id)}
        {@render threadCard(th)}
      {/each}
      {#if !openThreads.length && editingThread !== 'new'}
        <p class="hint">{t('threads.none')}</p>
      {/if}
      {#each seeds as th (th.id)}
        <details class="seed">
          <summary>{t('threads.waiting')}</summary>
          <p class="hint">{t('threads.waitingHint')}</p>
          <p class="thread-text">{th.text}</p>
          {#if th.locationId && placeName(th.locationId)}<span class="chip">{placeName(th.locationId)}</span>{/if}
          <div class="row">
            <button class="icon-btn" disabled={busy || working} onclick={() => setStatus(th, 'open')}>{t('threads.heard')}</button>
            <button class="icon-btn" disabled={busy || working} onclick={() => removeThread(th)}>{t('threads.discard')}</button>
          </div>
        </details>
      {/each}
      {#if closedThreads.length}
        <details>
          <summary>{t('threads.closed', { n: closedThreads.length })}</summary>
          {#each closedThreads as th (th.id)}
            <div class="thread closed">
              <p class="thread-text">{th.text}
                <span class="hint">· {t(th.status === 'faded' ? 'threads.statusFaded' : 'threads.statusResolved')}</span></p>
              {#if th.note}<p class="thread-note">{th.note}</p>{/if}
              <div class="row">
                <button class="icon-btn" disabled={busy || working} onclick={() => setStatus(th, 'open')}>{t('threads.reopen')}</button>
                <button class="icon-btn" disabled={busy || working} onclick={() => removeThread(th)}>{t('threads.delete')}</button>
              </div>
            </div>
          {/each}
        </details>
      {/if}
    </section>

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
      <label><input type="checkbox" checked={view.options.threads}
        onchange={(e) => setOption('threads', e.currentTarget.checked)} /> {t('trackers.kindThreads')}</label>
      <label><input type="checkbox" checked={view.options.seeds}
        onchange={(e) => setOption('seeds', e.currentTarget.checked)} /> {t('trackers.seeds')}</label>
      <p class="hint">{t('trackers.seedsHint')}</p>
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
  .threads summary,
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

  .threads {
    display: flex;
    flex-direction: column;
    gap: 0.45rem;
  }

  .thread {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.3rem;
    padding: 0.5rem 0.7rem;
    border-inline-start: 3px solid var(--accent);
    border-radius: 6px;
    background: var(--bg-raised);
    font-size: 0.87rem;
  }

  .thread .field {
    align-self: stretch;
  }

  .thread.closed {
    margin-block-start: 0.4rem;
    border-inline-start-color: var(--border);
    color: var(--fg-muted);
  }

  .thread-text,
  .thread-note {
    margin: 0;
  }

  .thread-note {
    color: var(--fg-muted);
    font-size: 0.82rem;
  }

  .seed {
    padding: 0.45rem 0.7rem;
    border: 1px dashed var(--border);
    border-radius: 6px;
    font-size: 0.87rem;
  }

  .seed p {
    margin: 0.35rem 0;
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
