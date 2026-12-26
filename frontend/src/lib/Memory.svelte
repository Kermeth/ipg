<script lang="ts">
  import { ask } from './asking.svelte';
  import { Events } from '@wailsio/runtime';
  import { ArcService, ChatService, MemoryService } from '../../bindings/ipg/internal/app';
  import type { MemoryView, EventView, DebugQuery, MemoryOptions, GrowthOptions } from '../../bindings/ipg/internal/app/models';
  import type { Suggestion } from '../../bindings/ipg/internal/store/models';
  import DraftCast from './DraftCast.svelte';
  import { personLabel } from './people';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  // The world's memory: every event with who witnessed it, editable; how recall ranks for any
  // speaker; and the people and places the story mentioned that the app does not know yet.
  let { worldId }: { worldId: string } = $props();

  const KINDS = ['action', 'dialogue', 'revelation', 'decision', 'relationship', 'conflict', 'discovery', 'other'];
  const NARRATOR = 'narrator';

  let view = $state<MemoryView | null>(null);
  let errorCode = $state('');
  let working = $state(false);
  // Filters.
  let search = $state('');
  let byWitness = $state('');
  let byKind = $state('');
  // The event being edited ('new' for a new one), and the form.
  let editing = $state('');
  let text = $state('');
  let kind = $state('other');
  let importance = $state(5);
  let persist = $state(false);
  let pinned = $state(false);
  let witnesses = $state<Record<string, boolean>>({});
  // Debug query.
  let debugSpeaker = $state(NARRATOR);
  let debugQuery = $state('');
  let debug = $state<DebugQuery | null>(null);
  // A person suggestion being drafted into the cast.
  let drafting = $state<Suggestion | null>(null);
  // Progress of "embed now", while it runs.
  let progress = $state<{ done: number; total: number } | null>(null);
  const missingEmbeddings = $derived(
    view ? view.status.events - view.status.embedded + view.status.loreSemantic - view.status.loreEmbedded : 0,
  );

  async function embed(all: boolean) {
    if (all && !(await ask(t('memory.reembedConfirm')))) return;
    progress = { done: 0, total: 0 };
    await act(() => MemoryService.Embed(worldId, all));
    progress = null;
  }

  // The kind filter's extra choice: scene summaries, which are told apart by origin.
  const SUMMARIES = '__summaries';

  const events = $derived(view?.events ?? []);
  const cast = $derived(view?.characters ?? []);
  const shown = $derived(
    events.filter((e) => {
      if (byWitness && !(e.witnesses ?? []).includes(byWitness)) return false;
      if (byKind === SUMMARIES ? !e.origin.startsWith('summary') : byKind && e.kind !== byKind) return false;
      if (search && !e.text.toLowerCase().includes(search.toLowerCase())) return false;
      return true;
    }),
  );

  $effect(() => {
    const id = worldId;
    void refresh(id);
    const off = Events.On('memory.updated', (e: any) => {
      if (e.data?.worldId === id && !working) void refresh(id);
    });
    const offState = Events.On('chat.state', (e: any) => {
      const d = e.data;
      if (d?.worldId === id && d.background && view) view.status.running = d.state !== 'idle';
    });
    const offEmbed = Events.On('embed.progress', (e: any) => {
      const d = e.data;
      if (d?.worldId === id) progress = { done: d.done, total: d.total };
    });
    return () => {
      off();
      offState();
      offEmbed();
    };
  });

  async function refresh(id = worldId) {
    try {
      view = await MemoryService.View(id);
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function act(call: () => Promise<MemoryView>): Promise<boolean> {
    errorCode = '';
    working = true;
    try {
      view = await call();
      return true;
    } catch (e) {
      errorCode = codeOf(e);
      return false;
    } finally {
      working = false;
    }
  }

  function startEdit(e: EventView | null) {
    editing = e?.id ?? 'new';
    text = e?.text ?? '';
    kind = e?.kind ?? 'other';
    importance = e?.importance ?? 5;
    persist = e?.persist ?? false;
    pinned = e?.pinned ?? false;
    const ids = e?.witnesses ?? cast.filter((c) => c.isPlayer || c.present).map((c) => c.id);
    witnesses = Object.fromEntries(cast.map((c) => [c.id, ids.includes(c.id)]));
  }

  async function saveEdit() {
    const input = {
      text, kind, importance: Math.round(importance), persist, pinned,
      witnesses: Object.entries(witnesses).filter(([, on]) => on).map(([id]) => id),
    };
    const ok = await act(() => editing === 'new'
      ? MemoryService.AddEvent(worldId, input)
      : MemoryService.UpdateEvent(worldId, editing, input));
    if (ok) editing = '';
  }

  async function remove(e: EventView) {
    if (!(await ask(t('memory.confirmDelete'), { ok: t('confirm.delete'), danger: true }))) return;
    await act(() => MemoryService.DeleteEvent(worldId, e.id));
  }

  async function runDebug() {
    errorCode = '';
    try {
      debug = await MemoryService.Debug(worldId, debugSpeaker, debugQuery);
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function setOption<K extends keyof MemoryOptions>(key: K, value: MemoryOptions[K]) {
    if (!view) return;
    await act(() => MemoryService.SaveOptions(worldId, { ...view!.options, [key]: value }));
  }

  function numberOption(key: 'keepRecent' | 'recallBudget' | 'recentBudget' | 'chapterBudget' | 'topK' | 'bridgeLines', raw: string) {
    const n = parseInt(raw, 10);
    if (!Number.isNaN(n)) void setOption(key, n);
  }

  // Character growth (the arc pass): app-wide options, and reading earlier scenes on demand.
  let growth = $state<GrowthOptions | null>(null);
  let arcsRead = $state<number | null>(null);
  $effect(() => {
    void ArcService.Options().then((o) => (growth = o));
  });

  async function setGrowth<K extends keyof GrowthOptions>(key: K, value: GrowthOptions[K]) {
    if (!growth) return;
    try {
      growth = await ArcService.SaveOptions({ ...growth, [key]: value });
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function readArcs() {
    errorCode = '';
    working = true;
    arcsRead = null;
    try {
      arcsRead = await ArcService.ReadNow(worldId);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      working = false;
    }
  }

  function score(n: number): string {
    return n ? n.toFixed(3) : '—';
  }
</script>

<div class="memory">
  <div class="main">
    <div class="toolbar">
      {#if view}
        <span class="hint">
          {t('memory.count', { n: view.status.events })}
          · {view.status.unread ? t('memory.unread', { n: view.status.unread }) : t('memory.upToDate')}
          · {view.status.embeddings
            ? t('memory.embedded', { n: view.status.embedded, total: view.status.events, model: view.status.embedModel })
            : t('memory.noEmbeddings')}
          {#if view.status.embeddings && view.status.loreSemantic > 0}
            · {t('memory.loreEmbedded', { n: view.status.loreEmbedded, total: view.status.loreSemantic })}
          {/if}
          {#if progress}· {t('memory.embedding', { done: progress.done, total: progress.total })}{/if}
          {#if view.status.running}· {t('memory.running')}{/if}
        </span>
      {/if}
      <span class="grow"></span>
      <button class="btn small ghost" disabled={working} onclick={() => startEdit(null)}>{t('memory.add')}</button>
      {#if working}
        <button class="btn small danger" onclick={() => ChatService.Abort()}>{t('chat.stop')}</button>
      {:else}
        {#if view?.status.embeddings}
          {#if missingEmbeddings > 0}
            <button class="btn small ghost" onclick={() => embed(false)}>{t('memory.embedNow')}</button>
          {/if}
          <button class="btn small ghost" onclick={() => embed(true)}>{t('memory.reembed')}</button>
        {/if}
        {#if view && view.options.chapterBudget > 0}
          <button class="btn small ghost" title={t('memory.summariseNowHint')}
            onclick={() => act(() => MemoryService.SummariseNow(worldId))}>{t('memory.summariseNow')}</button>
        {/if}
        <!-- The main action only while there is something left to remember. -->
        <button class="btn small" class:ghost={!view?.status.unread}
          onclick={() => act(() => MemoryService.ExtractNow(worldId))}>{t('memory.extractNow')}</button>
      {/if}
    </div>
    {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}

    <div class="filters">
      <input class="input" placeholder={t('memory.search')} bind:value={search} />
      <select class="input" bind:value={byWitness}>
        <option value="">{t('memory.anyWitness')}</option>
        {#each cast as c (c.id)}<option value={c.id}>{c.name}</option>{/each}
      </select>
      <select class="input" bind:value={byKind}>
        <option value="">{t('memory.anyKind')}</option>
        {#each KINDS as k}<option value={k}>{t(`memory.kind.${k}`)}</option>{/each}
        <option value={SUMMARIES}>{t('memory.summaries')}</option>
      </select>
    </div>

    {#snippet form()}
      <div class="edit">
        <textarea class="input" rows="3" bind:value={text} placeholder={t('memory.textHint')}></textarea>
        <div class="row">
          <select class="input" bind:value={kind}>
            {#each KINDS as k}<option value={k}>{t(`memory.kind.${k}`)}</option>{/each}
          </select>
          <label class="imp">{t('memory.importance')} {importance}
            <input type="range" min="1" max="10" bind:value={importance} /></label>
          <label><input type="checkbox" bind:checked={persist} /> {t('memory.persist')}</label>
          <label><input type="checkbox" bind:checked={pinned} /> {t('memory.pinned')}</label>
        </div>
        <div class="row wrap">
          <span class="label">{t('memory.witnesses')}</span>
          {#each cast as c (c.id)}
            <label class="witness"><input type="checkbox" bind:checked={witnesses[c.id]} /> {c.name}</label>
          {/each}
        </div>
        <div class="row">
          <button class="btn small" disabled={working || !text.trim()} onclick={saveEdit}>{t('map.save')}</button>
          <button class="btn small ghost" onclick={() => (editing = '')}>{t('chat.cancel')}</button>
        </div>
      </div>
    {/snippet}

    <div class="list">
      {#if editing === 'new'}{@render form()}{/if}
      {#each shown as e (e.id)}
        {#if editing === e.id}
          {@render form()}
        {:else}
          <article class="event" class:dim={e.importance <= 3}>
            <p class="text">{e.text}</p>
            <div class="meta">
              <span class="tag">{t(`memory.kind.${e.kind}`)}</span>
              <span class="tag" title={t('memory.importance')}>★ {e.importance}</span>
              {#if e.persist}<span class="tag strong">{t('memory.persist')}</span>{/if}
              {#if e.pinned}<span class="tag strong">{t('memory.pinned')}</span>{/if}
              {#if e.origin !== 'chat'}<span class="tag">{t(`memory.origin.${e.origin}`)}</span>{/if}
              {#if e.when}<span>{e.when}</span>{/if}
              {#if e.locationName}<span>· {e.locationName}</span>{/if}
              <span class="who">{t('memory.seenBy', { names: (e.witnessNames ?? []).join(', ') || '—' })}</span>
              <span class="grow"></span>
              <button class="icon-btn" disabled={working} onclick={() => startEdit(e)}>{t('chat.edit')}</button>
              <button class="icon-btn" disabled={working} onclick={() => remove(e)}>{t('chat.delete')}</button>
            </div>
          </article>
        {/if}
      {:else}
        <!-- Before the view arrives the list is unknown, not empty: a load that waits on background
             work once read as "Nothing remembered yet" with events stored. -->
        {#if view}
          <p class="empty">{events.length ? t('memory.noMatch') : t('memory.empty')}</p>
        {:else if !errorCode}
          <p class="empty">{t('memory.loading')}</p>
        {/if}
      {/each}
    </div>
  </div>

  <aside class="side">
    {#if view?.suggestions?.length}
      <section>
        <h3>{t('memory.suggestions')}</h3>
        {#each view.suggestions as g (g.id)}
          <div class="suggestion">
            <div class="grow">
              <strong>{personLabel(g)}</strong>
              <span class="tag">{t(`memory.${g.kind}`)}</span>
              {#if g.kind !== 'place' && g.scenes > 1}<span class="hint">{t('memory.scenes', { n: g.scenes })}</span>{/if}
              {#if g.note}<p class="hint">{g.note}</p>{/if}
              {#if view.samePlaces?.[g.id]}
                <p class="same">
                  {t('memory.samePlace', { name: view.samePlaces[g.id] ?? '' })}
                  <button class="btn small ghost" title={t('memory.samePlace.hint')}
                    onclick={() => act(() => MemoryService.DismissSuggestion(worldId, g.id))}>{t('memory.samePlace.yes')}</button>
                </p>
              {/if}
            </div>
            {#if g.kind === 'person'}
              <button class="btn small ghost" onclick={() => (drafting = g)}>{t('memory.toCast')}</button>
            {:else if g.kind === 'group' || g.kind === 'creature'}
              <button class="btn small ghost" title={t('memory.toLore.hint')}
                onclick={() => act(() => MemoryService.AddSuggestedLore(worldId, g.id, t('memory.storyBook')))}>{t('memory.toLore')}</button>
            {:else}
              <button class="btn small ghost" onclick={() => act(() => MemoryService.AddSuggestedPlace(worldId, g.id))}>{t('memory.toMap')}</button>
            {/if}
            <button class="icon-btn" title={t('memory.dismiss')}
              onclick={() => act(() => MemoryService.DismissSuggestion(worldId, g.id))}>×</button>
          </div>
        {/each}
      </section>
    {/if}

    <section>
      <h3>{t('memory.debug')}</h3>
      <p class="hint">{t('memory.debugHint')}</p>
      <select class="input" bind:value={debugSpeaker}>
        <option value={NARRATOR}>{t('portrait.narrator')}</option>
        {#each cast as c (c.id)}<option value={c.id}>{c.name}</option>{/each}
      </select>
      <textarea class="input" rows="2" bind:value={debugQuery} placeholder={t('memory.debugQuery')}></textarea>
      <button class="btn small ghost" onclick={runDebug}>{t('memory.runDebug')}</button>
      {#if debug}
        <p class="hint">{debug.dense ? t('memory.hybrid') : t('memory.keywordOnly')}</p>
        <ol class="hits">
          {#each debug.hits ?? [] as h (h.id)}
            <li class="hit {h.section}">
              <span class="tag">{t(`memory.section.${h.section}`)}</span>
              <span class="hit-text">{h.event.text}</span>
              {#if h.section === 'recall' || h.section === 'unused'}
                <span class="scores">
                  {t('memory.scoreLine', { score: score(h.score), dense: h.denseRank || '—', sparse: h.sparseRank || '—', recency: score(h.recency) })}
                </span>
              {/if}
            </li>
          {:else}
            <li class="hint">{t('memory.noHits')}</li>
          {/each}
        </ol>
        {#if debug.recent || debug.recall}
          <details>
            <summary>{t('memory.blocks')}</summary>
            <pre>{debug.recent}{debug.recent && debug.recall ? '\n\n' : ''}{debug.recall}</pre>
          </details>
        {/if}
      {/if}
    </section>

    {#if view}
      <section class="options">
        <h3>{t('trackers.options')}</h3>
        <label><input type="checkbox" checked={view.options.auto}
          onchange={(e) => setOption('auto', e.currentTarget.checked)} /> {t('memory.auto')}</label>
        <label><input type="checkbox" checked={view.options.meanwhile} disabled={!view.options.auto}
          onchange={(e) => setOption('meanwhile', e.currentTarget.checked)} /> {t('memory.meanwhile')}</label>
        <p class="hint">{t('memory.meanwhileHint')}</p>
        <label class="num">{t('memory.keepRecent')}
          <input class="input" type="number" min="4" max="200" value={view.options.keepRecent}
            onchange={(e) => numberOption('keepRecent', e.currentTarget.value)} /></label>
        <p class="hint">{t('memory.keepRecentHint')}</p>
        <label><input type="checkbox" checked={view.options.freshScenes}
          onchange={(e) => setOption('freshScenes', e.currentTarget.checked)} /> {t('memory.freshScenes')}</label>
        <p class="hint">{t('memory.freshScenesHint')}</p>
        {#if view.options.freshScenes}
          <label class="num">{t('memory.bridgeLines')}
            <input class="input" type="number" min="0" max="12" value={view.options.bridgeLines}
              onchange={(e) => numberOption('bridgeLines', e.currentTarget.value)} /></label>
          <p class="hint">{t('memory.bridgeLinesHint')}</p>
        {/if}
        <label class="num">{t('memory.recallBudget')}
          <input class="input" type="number" min="0" max="4000" step="100" value={view.options.recallBudget}
            onchange={(e) => numberOption('recallBudget', e.currentTarget.value)} /></label>
        <label class="num">{t('memory.recentBudget')}
          <input class="input" type="number" min="0" max="4000" step="100" value={view.options.recentBudget}
            onchange={(e) => numberOption('recentBudget', e.currentTarget.value)} /></label>
        <label class="num">{t('memory.chapterBudget')}
          <input class="input" type="number" min="0" max="1500" step="50" value={view.options.chapterBudget}
            onchange={(e) => numberOption('chapterBudget', e.currentTarget.value)} /></label>
        <p class="hint">{t('memory.chapterBudgetHint')}</p>
        <label class="num">{t('memory.topK')}
          <input class="input" type="number" min="1" max="30" value={view.options.topK}
            onchange={(e) => numberOption('topK', e.currentTarget.value)} /></label>
      </section>
    {/if}

    {#if growth}
      <section class="options">
        <h3>{t('arc.growth')}</h3>
        <label><input type="checkbox" checked={growth.on}
          onchange={(e) => setGrowth('on', e.currentTarget.checked)} /> {t('arc.on')}</label>
        <p class="hint">{t('arc.onHint')}</p>
        <label><input type="checkbox" checked={growth.opinions} disabled={!growth.on}
          onchange={(e) => setGrowth('opinions', e.currentTarget.checked)} /> {t('arc.opinions')}</label>
        <label><input type="checkbox" checked={growth.wants} disabled={!growth.on}
          onchange={(e) => setGrowth('wants', e.currentTarget.checked)} /> {t('arc.wants')}</label>
        <label><input type="checkbox" checked={growth.tags} disabled={!growth.on}
          onchange={(e) => setGrowth('tags', e.currentTarget.checked)} /> {t('arc.tags')}</label>
        <label><input type="checkbox" checked={growth.playerTags} disabled={!growth.on || !growth.tags}
          onchange={(e) => setGrowth('playerTags', e.currentTarget.checked)} /> {t('arc.playerTags')}</label>
        <p class="hint">{t('arc.tagsHint')}</p>
        <div>
          <button class="btn small ghost" disabled={working || !growth.on} title={t('arc.readNowHint')} onclick={readArcs}>{t('arc.readNow')}</button>
          {#if arcsRead !== null}<span class="hint">{t('arc.readDone', { n: arcsRead })}</span>{/if}
        </div>
      </section>
    {/if}
  </aside>
</div>

{#if drafting}
  <div class="overlay">
    <DraftCast {worldId} messageId={drafting.messageId} initialWho={personLabel(drafting)} bringIn={false}
      suggestionId={drafting.id} roleOnly={!drafting.name}
      onclose={() => (drafting = null)}
      ondone={async () => {
        drafting = null;
        await act(() => MemoryService.View(worldId));
      }} />
  </div>
{/if}

<style>
  .memory {
    flex: 1;
    display: grid;
    grid-template-columns: 1fr 21rem;
    gap: 1.25rem;
    min-block-size: 0;
  }

  .main,
  .side {
    display: flex;
    flex-direction: column;
    gap: 0.7rem;
    min-block-size: 0;
  }

  .side {
    overflow-y: auto;
  }

  .toolbar,
  .filters,
  .row,
  .meta,
  .suggestion {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }

  .row.wrap,
  .meta {
    flex-wrap: wrap;
  }

  .toolbar {
    flex-wrap: wrap;
  }

  .toolbar .btn {
    white-space: nowrap;
  }

  /* The selects size to their words; the search takes the rest. */
  .filters .input {
    flex: none;
    inline-size: auto;
    max-inline-size: 14rem;
  }

  .filters .input:first-child {
    flex: 1;
    min-inline-size: 10rem;
    max-inline-size: none;
  }

  .grow {
    flex: 1;
    min-inline-size: 0;
  }

  .list {
    flex: 1;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    padding-inline-end: 0.25rem;
  }

  .event,
  .edit {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    padding: 0.6rem 0.75rem;
    border: 1px solid var(--border);
    border-radius: 10px;
  }

  .edit {
    border-color: var(--accent);
  }

  .event.dim {
    opacity: 0.75;
  }

  .text {
    margin: 0;
    line-height: 1.45;
  }

  .meta {
    font-size: 0.8rem;
    color: var(--fg-faint);
  }

  .meta .icon-btn {
    opacity: 0;
  }

  .event:hover .icon-btn {
    opacity: 1;
  }

  .tag {
    padding: 0.02rem 0.4rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    font-size: 0.74rem;
    color: var(--fg-muted);
  }

  .tag.strong {
    border-color: var(--accent);
    color: var(--fg);
  }

  .imp {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    font-size: 0.85rem;
  }

  .witness {
    font-size: 0.85rem;
  }

  .label {
    font-size: 0.7rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--fg-faint);
  }

  section {
    display: flex;
    flex-direction: column;
    gap: 0.45rem;
  }

  h3 {
    margin: 0.3rem 0 0;
    font-size: 0.75rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--fg-faint);
  }

  .suggestion {
    align-items: flex-start;
    font-size: 0.88rem;
  }

  .suggestion p {
    margin-block-start: 0.15rem;
  }

  .hits {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    margin: 0;
    padding-inline-start: 1.1rem;
    font-size: 0.84rem;
  }

  .hit.unused {
    opacity: 0.55;
  }

  .hit-text {
    margin-inline-start: 0.3rem;
  }

  .scores {
    display: block;
    color: var(--fg-faint);
    font-size: 0.76rem;
    font-variant-numeric: tabular-nums;
  }

  pre {
    margin: 0.3rem 0 0;
    white-space: pre-wrap;
    font-family: ui-monospace, 'Cascadia Mono', Consolas, monospace;
    font-size: 0.78rem;
  }

  .options label {
    font-size: 0.88rem;
  }

  .num {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
  }

  .num .input {
    inline-size: 6rem;
  }

  .overlay {
    position: fixed;
    inset: 0;
    z-index: 20;
    display: grid;
    place-items: center;
    background: rgb(0 0 0 / 55%);
  }

  .overlay :global(.draft) {
    inline-size: min(36rem, 92vw);
    max-block-size: 88vh;
    overflow-y: auto;
    background: var(--bg);
  }
</style>
