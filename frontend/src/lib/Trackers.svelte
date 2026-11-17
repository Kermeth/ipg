<script lang="ts">
  import { Events } from '@wailsio/runtime';
  import { ChatService } from '../../bindings/ipg/internal/app';
  import type { TrackerView, TrackedCharacter, TrackerOptions } from '../../bindings/ipg/internal/app/models';
  import type { Garment, Thread } from '../../bindings/ipg/internal/store/models';
  import Avatar from './Avatar.svelte';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import { describeDelta, parseItems, wornText, offText, GARMENT_STATES } from './trackers';
  import { shortDuration } from './clock';

  // The app's own story state: what everyone wears, carries and feels, and how they regard the
  // player. The model reports changes after each reply; everything here can be edited by hand.
  // It is a tab of the chat's rail, so it never covers the transcript.
  let {
    worldId,
    busy,
    onchange,
    onview,
  }: {
    worldId: string;
    busy: boolean;
    onchange: () => void;
    onview?: (v: TrackerView) => void;
  } = $props();

  let view = $state<TrackerView | null>(null);
  let errorCode = $state('');
  let working = $state(false);
  // The character being edited, and the form.
  let editing = $state('');
  let position = $state('');
  let spot = $state('');
  let garments = $state<Garment[]>([]);
  let items = $state('');
  let mood = $state('');
  let relation = $state('');
  let closeness = $state(0);
  // Whether the older passes are listed under the latest one.
  let showHistory = $state(false);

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
    // A new scene hides the last one's positions and spots without a tracker pass.
    const offScene = Events.On('scene.started', (e: any) => {
      if (e.data?.worldId === id) void refresh(id);
    });
    const offState = Events.On('chat.state', (e: any) => {
      const d = e.data;
      if (d?.worldId === id && d.background && view) view.running = d.state !== 'idle';
    });
    return () => {
      off();
      offScene();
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
      onview?.(view);
      if (changesChat) onchange();
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      working = false;
    }
  }

  function edit(c: TrackedCharacter) {
    editing = c.id;
    position = c.state.position;
    spot = c.state.spot ?? '';
    garments = (c.state.garments ?? []).map((g) => ({ ...g }));
    items = (c.state.inventory ?? []).join('\n');
    mood = c.state.mood;
    relation = c.state.relation;
    closeness = c.state.closeness;
  }

  async function save(c: TrackedCharacter) {
    await act(() => ChatService.SaveState(worldId, c.id, {
      position, spot, outfit: '', garments: garments.filter((g) => g.item.trim() !== ''),
      inventory: parseItems(items), mood, relation, closeness: Math.round(closeness),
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
  <div class="item editing">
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
    <div class="item thread">
      <p class="thread-text">{th.text}</p>
      {#if th.note}<p class="sub">{th.note}</p>{/if}
      {#if th.locationId && placeName(th.locationId)}<span class="chip">{placeName(th.locationId)}</span>{/if}
      <div class="actions">
        <button class="link" disabled={busy || working} onclick={() => editThread(th)}>{t('chat.edit')}</button>
        <button class="link" disabled={busy || working} onclick={() => setStatus(th, 'resolved')}>{t('threads.resolve')}</button>
        <button class="link" disabled={busy || working} onclick={() => setStatus(th, 'faded')}>{t('threads.fade')}</button>
      </div>
    </div>
  {/if}
{/snippet}

{#snippet card(c: TrackedCharacter)}
  <div class="item person" class:editing={editing === c.id}>
    <header>
      <Avatar characterId={c.id} version={c.portraitVersion} name={c.name} size="sm" />
      <span class="who">
        <strong>{c.name}</strong>
        {#if editing !== c.id && c.state.mood}<span class="sub">{c.state.mood}</span>{/if}
      </span>
      {#if editing !== c.id}
        <button class="link actions" disabled={busy || working} onclick={() => edit(c)}>{t('chat.edit')}</button>
      {/if}
    </header>
    {#if editing === c.id}
      {#if c.isPlayer || c.present}
        {#if view?.spots?.length}
          <label class="field">
            <span class="label">{t('trackers.spot')}</span>
            <input class="input" bind:value={spot} maxlength="30" list="tracker-spots" placeholder={t('trackers.spotHint')} />
            <datalist id="tracker-spots">
              {#each view?.spots ?? [] as s (s)}<option value={s}></option>{/each}
            </datalist>
          </label>
        {/if}
        <label class="field">
          <span class="label">{t('trackers.position')}</span>
          <input class="input" bind:value={position} maxlength="80" placeholder={t('trackers.positionHint')} />
        </label>
      {/if}
      <label class="field">
        <span class="label">{t('trackers.mood')}</span>
        <input class="input" bind:value={mood} />
      </label>
      <div class="field">
        <span class="label">{t('trackers.garments')}</span>
        {#each garments as g, i (i)}
          <div class="garment">
            <input class="input" bind:value={g.item} maxlength="50" placeholder={t('trackers.garmentItem')} aria-label={t('trackers.garmentItem')} />
            <select class="input" bind:value={g.state} aria-label={t('trackers.garmentState')}>
              {#each GARMENT_STATES as s (s)}<option value={s}>{t(`trackers.garmentState.${s}`)}</option>{/each}
            </select>
            {#if g.state === 'off'}
              <input class="input where" bind:value={g.where} maxlength="40" placeholder={t('trackers.garmentWhereHint')} aria-label={t('trackers.garmentWhereHint')} />
            {/if}
            <button class="icon-btn" title={t('trackers.garmentRemove')} aria-label={t('trackers.garmentRemove')}
              onclick={() => (garments = garments.filter((_, j) => j !== i))}>×</button>
          </div>
        {/each}
        <button class="link" onclick={() => (garments = [...garments, { item: '', state: 'worn', where: '' }])}>{t('trackers.garmentAdd')}</button>
      </div>
      <label class="field">
        <span class="label">{t('trackers.inventory')}</span>
        <textarea class="input" rows="3" bind:value={items} placeholder={t('trackers.inventoryHint')}></textarea>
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
        {#if c.state.spot}<dt>{t('trackers.spot')}</dt><dd>{c.state.spot}</dd>{/if}
        {#if c.state.position}<dt>{t('trackers.position')}</dt><dd>{c.state.position}</dd>{/if}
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
        {#if wornText(c.state.garments ?? [], t)}<dt>{t('trackers.outfit')}</dt><dd>{wornText(c.state.garments ?? [], t)}</dd>
        {:else if c.state.outfit}<dt>{t('trackers.outfit')}</dt><dd>{c.state.outfit}</dd>{/if}
        {#if offText(c.state.garments ?? [], t)}<dt>{t('trackers.takenOff')}</dt><dd>{offText(c.state.garments ?? [], t)}</dd>{/if}
        {#if c.state.inventory?.length}
          <dt>{t('trackers.inventory')}</dt>
          <dd class="chips">{#each c.state.inventory as it}<span class="chip">{it}</span>{/each}</dd>
        {/if}
      </dl>
      {#if !c.state.spot && !c.state.position && !c.state.mood && !c.state.outfit && !c.state.garments?.length && !c.state.inventory?.length && !c.state.relation && !c.state.closeness}
        <p class="sub">{t('trackers.nothingYet')}</p>
      {/if}
    {/if}
  </div>
{/snippet}

<div class="panel">
  {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
  {#if view}
    <div class="toolbar">
      <span class="status">
        {#if view.running}
          <span class="pulse"></span> {t('trackers.running')}
        {:else if view.unread > 0}
          {t('trackers.unread', { n: view.unread })}
        {:else}
          {t('trackers.upToDate')}
        {/if}
      </span>
      <button class="icon-btn" disabled={busy || working || view.unread === 0} title={t('trackers.updateNow')}
        aria-label={t('trackers.updateNow')}
        onclick={() => act(() => ChatService.UpdateTrackers(worldId), true)}>↻</button>
      <button class="icon-btn" disabled={busy || working || !view.canUndo} title={t('trackers.undo')}
        aria-label={t('trackers.undo')}
        onclick={() => act(() => ChatService.UndoTrackers(worldId), true)}>↶</button>
    </div>

    <section>
      <h4>{t('trackers.people')}</h4>
      {#each here as c (c.id)}
        {@render card(c)}
      {/each}
      {#if others.length}
        <details>
          <summary>{t('trackers.others', { n: others.length })}</summary>
          <div class="stack">
            {#each others as c (c.id)}
              {@render card(c)}
            {/each}
          </div>
        </details>
      {/if}
    </section>

    <section>
      <h4>
        <span>{t('threads.title')}{#if openThreads.length} ({openThreads.length}){/if}</span>
        {#if editingThread !== 'new'}
          <button class="link" disabled={busy || working} onclick={() => editThread(null)}>+ {t('threads.add')}</button>
        {/if}
      </h4>
      {#if editingThread === 'new'}{@render threadForm()}{/if}
      {#each openThreads as th (th.id)}
        {@render threadCard(th)}
      {/each}
      {#if !openThreads.length && editingThread !== 'new'}
        <p class="sub">{t('threads.none')}</p>
      {/if}
      {#each seeds as th (th.id)}
        <details class="item seed">
          <summary>{t('threads.waiting')}</summary>
          <p class="sub">{t('threads.waitingHint')}</p>
          <p class="thread-text">{th.text}</p>
          {#if th.locationId && placeName(th.locationId)}<span class="chip">{placeName(th.locationId)}</span>{/if}
          <div class="row">
            <button class="link" disabled={busy || working} onclick={() => setStatus(th, 'open')}>{t('threads.heard')}</button>
            <button class="link" disabled={busy || working} onclick={() => removeThread(th)}>{t('threads.discard')}</button>
          </div>
        </details>
      {/each}
      {#if closedThreads.length}
        <details>
          <summary>{t('threads.closed', { n: closedThreads.length })}</summary>
          <div class="stack">
            {#each closedThreads as th (th.id)}
              <div class="item thread closed">
                <p class="thread-text">{th.text}
                  <span class="sub">· {t(th.status === 'faded' ? 'threads.statusFaded' : 'threads.statusResolved')}</span></p>
                {#if th.note}<p class="sub">{th.note}</p>{/if}
                <div class="actions">
                  <button class="link" disabled={busy || working} onclick={() => setStatus(th, 'open')}>{t('threads.reopen')}</button>
                  <button class="link" disabled={busy || working} onclick={() => removeThread(th)}>{t('threads.delete')}</button>
                </div>
              </div>
            {/each}
          </div>
        </details>
      {/if}
    </section>

    {#if latest.length}
      <section>
        <h4>{t('trackers.history')}</h4>
        <ol class="history">
          {#each latest as ch, i (ch.id)}
            {#if i === 0 || showHistory}
              <li class:first={i === 0}>
                {#each describeDelta(ch.delta, t, shortDuration) as line}<p>{line}</p>{/each}
              </li>
            {/if}
          {/each}
        </ol>
        {#if latest.length > 1}
          <button class="link" onclick={() => (showHistory = !showHistory)}>
            {showHistory ? t('trackers.lessHistory') : t('trackers.earlier')}
          </button>
        {/if}
      </section>
    {/if}

    <details class="options">
      <summary>{t('trackers.options')}</summary>
      <label><input type="checkbox" checked={view.options.auto}
        onchange={(e) => setOption('auto', e.currentTarget.checked)} /> {t('trackers.auto')}</label>
      <p class="sub">{t('trackers.autoHint')}</p>
      <label><input type="checkbox" checked={view.options.time}
        onchange={(e) => setOption('time', e.currentTarget.checked)} /> {t('trackers.kindTime')}</label>
      <label><input type="checkbox" checked={view.options.wardrobe}
        onchange={(e) => setOption('wardrobe', e.currentTarget.checked)} /> {t('trackers.kindWardrobe')}</label>
      <label><input type="checkbox" checked={view.options.relations}
        onchange={(e) => setOption('relations', e.currentTarget.checked)} /> {t('trackers.kindRelations')}</label>
      <label><input type="checkbox" checked={view.options.presence}
        onchange={(e) => setOption('presence', e.currentTarget.checked)} /> {t('trackers.kindPresence')}</label>
      <label><input type="checkbox" checked={view.options.positions}
        onchange={(e) => setOption('positions', e.currentTarget.checked)} /> {t('trackers.kindPositions')}</label>
      <label><input type="checkbox" checked={view.options.threads}
        onchange={(e) => setOption('threads', e.currentTarget.checked)} /> {t('trackers.kindThreads')}</label>
      <label><input type="checkbox" checked={view.options.seeds}
        onchange={(e) => setOption('seeds', e.currentTarget.checked)} /> {t('trackers.seeds')}</label>
      <p class="sub">{t('trackers.seedsHint')}</p>
    </details>
  {/if}
</div>

<style>
  .panel {
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }

  .toolbar {
    display: flex;
    align-items: center;
    gap: 0.25rem;
  }

  .status {
    flex: 1;
    display: flex;
    align-items: center;
    gap: 0.4rem;
    color: var(--fg-muted);
    font-size: 0.8rem;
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

  section,
  .stack {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
  }

  .stack {
    margin-block-start: 0.4rem;
  }

  h4 {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin: 0;
    padding-block-end: 0.3rem;
    border-block-end: 1px solid var(--border);
    color: var(--fg-faint);
    font-size: 0.7rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
  }

  h4 .link {
    text-transform: none;
    letter-spacing: 0;
  }

  .item {
    position: relative;
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    padding: 0.5rem 0.65rem;
    border-radius: 8px;
    background: var(--bg-raised);
    font-size: 0.85rem;
  }

  .item.editing {
    border: 1px solid var(--accent);
  }

  .item .field {
    align-self: stretch;
  }

  /* Actions show on hover or keyboard focus, so a quiet panel stays quiet. */
  .actions {
    display: flex;
    gap: 0.75rem;
    opacity: 0;
    transition: opacity 0.12s;
  }

  .item:hover .actions,
  .item:focus-within .actions {
    opacity: 1;
  }

  @media (hover: none) {
    .actions {
      opacity: 1;
    }
  }

  .thread {
    border-inline-start: 3px solid var(--accent);
  }

  .thread.closed {
    border-inline-start-color: var(--border);
    color: var(--fg-muted);
  }

  .thread-text,
  .sub {
    margin: 0;
  }

  .sub {
    color: var(--fg-muted);
    font-size: 0.8rem;
  }

  .seed {
    border: 1px dashed var(--border);
    background: transparent;
  }

  .seed summary {
    color: var(--fg-muted);
  }

  .person header {
    display: flex;
    align-items: center;
    gap: 0.55rem;
  }

  .who {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-inline-size: 0;
    line-height: 1.25;
  }

  .row {
    display: flex;
    align-items: center;
    gap: 0.75rem;
  }

  .garment {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.3rem;
  }

  .garment input {
    flex: 1 1 7rem;
    min-inline-size: 0;
  }

  .garment select {
    flex: none;
    inline-size: auto;
  }

  .garment .where {
    flex-basis: 100%;
  }

  .link {
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    font: inherit;
    font-size: 0.78rem;
    cursor: pointer;
  }

  .link:disabled {
    color: var(--fg-faint);
    cursor: default;
  }

  details summary {
    cursor: pointer;
    color: var(--fg-muted);
    font-size: 0.8rem;
  }

  dl {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 0.25rem 0.7rem;
    margin: 0;
    font-size: 0.82rem;
  }

  dl:empty {
    display: none;
  }

  dt {
    color: var(--fg-faint);
    font-size: 0.75rem;
    padding-block-start: 0.1rem;
  }

  dd {
    margin: 0;
    min-inline-size: 0;
    overflow-wrap: anywhere;
  }

  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 0.25rem;
  }

  .chip {
    align-self: flex-start;
    padding: 0 0.45rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    font-size: 0.75rem;
  }

  .meter {
    position: relative;
    display: block;
    block-size: 0.25rem;
    margin-block-start: 0.3rem;
    border-radius: 999px;
    background: var(--bg);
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

  .history {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    margin: 0;
    padding: 0 0 0 0.75rem;
    border-inline-start: 1px solid var(--border);
    list-style: none;
    font-size: 0.82rem;
    color: var(--fg-muted);
  }

  .history li {
    position: relative;
  }

  .history li::before {
    content: '';
    position: absolute;
    inset-block-start: 0.4rem;
    inset-inline-start: calc(-0.75rem - 3px);
    inline-size: 5px;
    block-size: 5px;
    border-radius: 50%;
    background: var(--border);
  }

  .history li.first {
    color: var(--fg);
  }

  .history li.first::before {
    background: var(--accent);
  }

  .history p {
    margin: 0 0 0.1rem;
  }

  .options {
    font-size: 0.85rem;
  }

  .options label {
    display: block;
    margin-block-start: 0.45rem;
  }

  .options .sub {
    margin-inline-start: 1.4rem;
  }
</style>
