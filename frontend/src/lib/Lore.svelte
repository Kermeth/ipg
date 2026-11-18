<script lang="ts">
  import { onDestroy } from 'svelte';
  import { Events } from '@wailsio/runtime';
  import { ask } from './asking.svelte';
  import { ChatService, LoreService } from '../../bindings/ipg/internal/app';
  import type { LoreView, LoreTest, LoreReadStatus } from '../../bindings/ipg/internal/app/models';
  import type { LoreEntry, Lorebook } from '../../bindings/ipg/internal/store/models';
  import type { Warning } from '../../bindings/ipg/internal/lore/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import { markUnsaved } from './unsaved.svelte';
  import LoreCharacter from './LoreCharacter.svelte';

  // A world's lorebooks: entries that enter the prompt when the story mentions them, by key
  // or, for semantic entries, by meaning.
  let { worldId }: { worldId: string } = $props();

  let view = $state<LoreView | null>(null);
  let bookId = $state('');
  let entries = $state<LoreEntry[]>([]);
  let errorCode = $state('');
  let warnings = $state<Warning[]>([]);
  let newBook = $state('');
  // The book settings being edited, and the entry ('new' for a new one).
  let book = $state<Lorebook | null>(null);
  let editing = $state('');
  let form = $state<LoreEntry | null>(null);
  let keysText = $state('');
  let secondaryText = $state('');
  let testText = $state('');
  let test = $state<LoreTest | null>(null);
  let fileInput: HTMLInputElement | undefined = $state();
  // Who holds each entry (the character made from it), and the entry being made a character.
  let holders = $state<Record<string, string | undefined>>({});
  let making = $state<LoreEntry | null>(null);
  // The entry a character was just made from, to say so under it.
  let madeId = $state('');
  // How much lore the background passes have yet to read, and "Read the lorebooks now" running.
  let readStatus = $state<LoreReadStatus | null>(null);
  let reading = $state(false);
  let readingPhase = $state('');
  let readingLeft = $state(0);
  const offReading = Events.On('lore.reading', (e: any) => {
    const d = e.data;
    if (d?.worldId !== worldId) return;
    readingPhase = d.phase ?? '';
    readingLeft = d.left ?? 0;
  });
  onDestroy(() => offReading());

  const books = $derived(view?.books ?? []);
  const current = $derived(books.find((b) => b.id === bookId));

  $effect(() => {
    void refresh(worldId);
  });

  $effect(() => {
    markUnsaved(editing !== '');
  });

  async function loadReadStatus() {
    try {
      readStatus = await LoreService.ReadStatus(worldId);
    } catch {
      readStatus = null;
    }
  }

  async function readAll() {
    reading = true;
    readingPhase = '';
    errorCode = '';
    try {
      readStatus = await LoreService.ReadAll(worldId);
    } catch (e) {
      const code = codeOf(e);
      if (code !== 'ERR_LLM_ABORTED') errorCode = code;
      void loadReadStatus();
    } finally {
      reading = false;
    }
  }

  async function refresh(id = worldId) {
    void loadReadStatus();
    try {
      view = await LoreService.List(id);
      if (!books.some((b) => b.id === bookId)) await open(books[0]?.id ?? '');
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function open(id: string) {
    if (editing && !(await ask(t('nav.discard'), { ok: t('confirm.discard'), danger: true }))) return;
    editing = '';
    bookId = id;
    const b = books.find((x) => x.id === id);
    book = b ? { id: b.id, worldId: b.worldId, name: b.name, enabled: b.enabled, scanDepth: b.scanDepth, budget: b.budget, threshold: b.threshold } : null;
    entries = id ? ((await LoreService.Entries(worldId, id)) ?? []) : [];
    void loadHolders();
  }

  async function loadHolders() {
    try {
      holders = (await LoreService.LoreHolders(worldId)) ?? {};
    } catch {
      holders = {};
    }
  }

  function entryName(e: LoreEntry): string {
    return e.title.trim() || (e.keys ?? [])[0] || '';
  }

  function made() {
    madeId = making?.id ?? '';
    making = null;
    void loadHolders();
  }

  async function run<T>(call: () => Promise<T>): Promise<T | null> {
    errorCode = '';
    try {
      return await call();
    } catch (e) {
      errorCode = codeOf(e);
      return null;
    }
  }

  async function createBook() {
    const v = await run(() => LoreService.CreateBook(worldId, newBook));
    if (!v) return;
    const before = new Set(books.map((b) => b.id));
    view = v;
    newBook = '';
    const made = books.find((b) => !before.has(b.id));
    if (made) await open(made.id);
  }

  async function saveBook() {
    if (!book) return;
    const v = await run(() => LoreService.UpdateBook(worldId, book!));
    if (v) view = v;
  }

  async function deleteBook() {
    if (!current || !(await ask(t('lore.confirmDeleteBook', { name: current.name }), { ok: t('confirm.delete'), danger: true }))) return;
    const v = await run(() => LoreService.DeleteBook(worldId, current.id));
    if (v) {
      view = v;
      await open(books[0]?.id ?? '');
    }
  }

  async function importFile(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    const res = await run(async () => LoreService.Import(worldId, await file.text(), file.name));
    if (!res) return;
    view = res.view;
    warnings = res.warnings ?? [];
    void loadReadStatus();
    await open(res.bookId);
  }

  function edit(e: LoreEntry | null) {
    editing = e?.id ?? 'new';
    form = e
      ? { ...e }
      : {
          id: '', lorebookId: bookId, title: '', keys: [], secondaryKeys: [], logic: 'and_any', content: '',
          constant: false, enabled: true, position: 'before', order: 100, caseSensitive: false, wholeWords: true, semantic: false,
          place: '', placeName: '',
        };
    keysText = (form.keys ?? []).join(', ');
    secondaryText = (form.secondaryKeys ?? []).join(', ');
  }

  function split(s: string): string[] {
    return s.split(',').map((x) => x.trim()).filter(Boolean);
  }

  async function saveEntry() {
    if (!form) return;
    const list = await run(() => LoreService.SaveEntry(worldId, { ...form!, keys: split(keysText), secondaryKeys: split(secondaryText) }));
    if (!list) return;
    entries = list;
    editing = '';
    await refresh();
  }

  async function removeEntry(e: LoreEntry) {
    if (!(await ask(t('lore.confirmDeleteEntry'), { ok: t('confirm.delete'), danger: true }))) return;
    const list = await run(() => LoreService.DeleteEntry(worldId, e.id));
    if (list) {
      entries = list;
      await refresh();
    }
  }

  async function runTest() {
    test = await run(() => LoreService.Test(worldId, testText));
  }
</script>

<div class="lore">
  <aside class="books">
    {#each books as b (b.id)}
      <button class="book" class:selected={b.id === bookId} class:off={!b.enabled} onclick={() => open(b.id)}>
        <span>{b.name}</span>
        <span class="hint">{t('lore.entryCount', { n: b.entries })}</span>
      </button>
    {/each}
    <form class="row" onsubmit={(e) => { e.preventDefault(); void createBook(); }}>
      <input class="input" bind:value={newBook} placeholder={t('lore.newBook')} />
      <button class="btn small" disabled={!newBook.trim()}>{t('lore.add')}</button>
    </form>
    <button class="btn small ghost" onclick={() => fileInput?.click()}>{t('lore.import')}</button>
    <input type="file" accept=".json,application/json" hidden bind:this={fileInput} onchange={importFile} />
    <p class="hint">{t('lore.importHint')}</p>

    {#if readStatus && (books.length || reading)}
      <h3>{t('lore.readTitle')}</h3>
      {#if reading}
        <p class="hint" role="status" aria-live="polite">
          {readingPhase ? t(`lore.reading.${readingPhase}`, { n: readingLeft }) : t('activity.working')}
        </p>
        <button class="btn small danger" onclick={() => ChatService.Abort()}>{t('chat.stop')}</button>
      {:else}
        <p class="hint">
          {readStatus.places || readStatus.people
            ? t('lore.unread', { places: readStatus.places, people: readStatus.people })
            : t('lore.allRead')}
          {#if readStatus.found}{' '}{t('lore.peopleFound', { n: readStatus.found })}{/if}
        </p>
        {#if readStatus.places || readStatus.people}
          <button class="btn small ghost" title={t('lore.readAllHint')} onclick={readAll}>{t('lore.readAll')}</button>
        {/if}
      {/if}
    {/if}

    <h3>{t('lore.test')}</h3>
    <textarea class="input" rows="2" bind:value={testText} placeholder={t('lore.testHint')}></textarea>
    <button class="btn small ghost" onclick={runTest}>{t('memory.runDebug')}</button>
    {#if test}
      <ul class="hits">
        {#each test.hits ?? [] as h (h.book + h.id)}
          <li class:dropped={h.dropped}>
            <strong>{h.title || '—'}</strong> <span class="hint">{h.book}</span>
            <span class="tag">{t(`lore.reason.${h.reason}`)}{h.key ? `: ${h.key}` : ''}</span>
            {#if h.dropped}<span class="tag">{t('lore.overBudget')}</span>{/if}
          </li>
        {:else}
          <li class="hint">{t('lore.nothing')}</li>
        {/each}
      </ul>
    {/if}
  </aside>

  <div class="main">
    {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
    {#if warnings.length}
      <div class="warn">
        {#each warnings as w (w.code)}<p>{t('loreWarn.' + w.code, { n: w.count })}</p>{/each}
        <button class="icon-btn" onclick={() => (warnings = [])}>×</button>
      </div>
    {/if}

    {#if book && current}
      <div class="settings">
        <input class="input name" bind:value={book.name} />
        <label><input type="checkbox" bind:checked={book.enabled} /> {t('lore.enabled')}</label>
        <label class="num">{t('lore.scanDepth')} <input class="input" type="number" min="1" max="50" bind:value={book.scanDepth} /></label>
        <label class="num">{t('lore.budget')} <input class="input" type="number" min="0" max="4000" step="50" bind:value={book.budget} /></label>
        <label class="num" title={t('lore.thresholdHint')}>{t('lore.threshold')}
          <input class="input" type="number" min="0.1" max="0.99" step="0.05" bind:value={book.threshold} /></label>
        <button class="btn small" onclick={saveBook}>{t('map.save')}</button>
        <button class="btn small danger" onclick={deleteBook}>{t('lore.deleteBook')}</button>
      </div>
      {#if !view?.embeddings}<p class="hint">{t('lore.noEmbeddings')}</p>{/if}

      <div class="row">
        <button class="btn small ghost" disabled={editing !== ''} onclick={() => edit(null)}>{t('lore.addEntry')}</button>
      </div>

      {#snippet entryForm()}
        {#if form}
          <div class="edit">
            <div class="row">
              <input class="input grow" bind:value={form.title} placeholder={t('lore.title')} />
              <label class="num">{t('lore.order')} <input class="input" type="number" bind:value={form.order} /></label>
            </div>
            <input class="input" bind:value={keysText} placeholder={t('lore.keysHint')} />
            <div class="row">
              <select class="input" bind:value={form.logic}>
                <option value="and_any">{t('lore.logic.and_any')}</option>
                <option value="and_all">{t('lore.logic.and_all')}</option>
                <option value="not_any">{t('lore.logic.not_any')}</option>
                <option value="not_all">{t('lore.logic.not_all')}</option>
              </select>
              <input class="input grow" bind:value={secondaryText} placeholder={t('lore.secondaryHint')} />
            </div>
            <textarea class="input" rows="5" bind:value={form.content} placeholder={t('lore.contentHint')}></textarea>
            <div class="row wrap">
              <select class="input" bind:value={form.position}>
                <option value="before">{t('lore.before')}</option>
                <option value="after">{t('lore.after')}</option>
              </select>
              <label><input type="checkbox" bind:checked={form.enabled} /> {t('lore.enabled')}</label>
              <label><input type="checkbox" bind:checked={form.constant} /> {t('lore.constant')}</label>
              <label><input type="checkbox" bind:checked={form.wholeWords} /> {t('lore.wholeWords')}</label>
              <label><input type="checkbox" bind:checked={form.caseSensitive} /> {t('lore.caseSensitive')}</label>
              <label title={t('lore.semanticHint')}><input type="checkbox" bind:checked={form.semantic} /> {t('lore.semantic')}</label>
            </div>
            <div class="row">
              <button class="btn small" disabled={!form.content.trim()} onclick={saveEntry}>{t('map.save')}</button>
              <button class="btn small ghost" onclick={() => (editing = '')}>{t('chat.cancel')}</button>
            </div>
          </div>
        {/if}
      {/snippet}

      <div class="list">
        {#if editing === 'new'}{@render entryForm()}{/if}
        {#each entries as e (e.id)}
          {#if making?.id === e.id}
            <LoreCharacter {worldId} entryId={e.id} name={entryName(e)} onadopted={made} onclose={() => (making = null)} />
          {:else if editing === e.id}
            {@render entryForm()}
          {:else}
            <article class="entry" class:off={!e.enabled}>
              <header>
                <strong>{e.title || (e.keys ?? []).join(', ') || '—'}</strong>
                <span class="grow"></span>
                {#if e.constant}<span class="tag strong">{t('lore.constant')}</span>{/if}
                {#if e.semantic}<span class="tag strong">{t('lore.semantic')}</span>{/if}
                <span class="tag">{e.position === 'after' ? t('lore.after') : t('lore.before')} · {e.order}</span>
                {#if holders[e.id]}
                  <span class="tag" title={t('lore.heldByHint')}>{t('lore.heldBy', { name: holders[e.id] ?? '' })}</span>
                {:else}
                  <button
                    class="icon-btn"
                    disabled={!!making || !e.content.trim()}
                    title={t('lore.makeCharacterHint')}
                    onclick={() => {
                      madeId = '';
                      making = e;
                    }}>{t('lore.makeCharacter')}</button>
                {/if}
                <button class="icon-btn" disabled={editing !== ''} onclick={() => edit(e)}>{t('chat.edit')}</button>
                <button class="icon-btn" onclick={() => removeEntry(e)}>{t('chat.delete')}</button>
              </header>
              {#if (e.keys ?? []).length}<p class="keys">{(e.keys ?? []).join(', ')}{(e.secondaryKeys ?? []).length ? ` · ${t(`lore.logic.${e.logic}`)}: ${(e.secondaryKeys ?? []).join(', ')}` : ''}</p>{/if}
              <p class="content">{e.content}</p>
              {#if madeId === e.id}
                <div class="made"><p class="hint">{t('lore.madeCharacter', { name: holders[e.id] ?? entryName(e) })}</p><button class="icon-btn" onclick={() => (madeId = '')}>×</button></div>
              {/if}
            </article>
          {/if}
        {:else}
          <p class="empty">{t('lore.noEntries')}</p>
        {/each}
      </div>
    {:else}
      <p class="empty">{t('lore.empty')}</p>
    {/if}
  </div>
</div>

<style>
  .lore {
    flex: 1;
    display: grid;
    grid-template-columns: 17rem 1fr;
    gap: 1.25rem;
    min-block-size: 0;
  }

  .books,
  .main {
    display: flex;
    flex-direction: column;
    gap: 0.55rem;
    min-block-size: 0;
    overflow-y: auto;
  }

  .book {
    display: flex;
    justify-content: space-between;
    gap: 0.5rem;
    padding: 0.45rem 0.6rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: transparent;
    color: var(--fg);
    font: inherit;
    font-size: 0.9rem;
    text-align: start;
    cursor: pointer;
  }

  .book.selected {
    border-color: var(--accent);
    background: var(--bg-raised);
  }

  .off {
    opacity: 0.55;
  }

  .row,
  .settings,
  .made {
    display: flex;
    align-items: center;
    gap: 0.4rem;
  }

  .entry .made .icon-btn {
    opacity: 1;
  }

  .entry header {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }

  .row.wrap,
  .settings {
    flex-wrap: wrap;
    font-size: 0.88rem;
  }

  .settings .name {
    flex: 1;
    min-inline-size: 10rem;
  }

  .grow {
    flex: 1;
    min-inline-size: 0;
  }

  .num {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    font-size: 0.85rem;
  }

  .num .input {
    inline-size: 5.5rem;
  }

  .list {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .entry,
  .edit {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    padding: 0.6rem 0.75rem;
    border: 1px solid var(--border);
    border-radius: 10px;
  }

  .edit {
    border-color: var(--accent);
  }

  .entry .icon-btn {
    opacity: 0;
  }

  .entry:hover .icon-btn {
    opacity: 1;
  }

  .keys {
    margin: 0;
    font-size: 0.8rem;
    color: var(--fg-muted);
  }

  .content {
    margin: 0;
    font-size: 0.9rem;
    white-space: pre-wrap;
    line-height: 1.45;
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

  h3 {
    margin: 0.8rem 0 0;
    font-size: 0.75rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--fg-faint);
  }

  .hits {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: 0.84rem;
  }

  .hits .dropped {
    opacity: 0.55;
  }

  .warn {
    display: flex;
    align-items: flex-start;
    gap: 0.5rem;
    padding: 0.5rem 0.7rem;
    border-radius: 8px;
    background: var(--bg-raised);
    font-size: 0.85rem;
  }

  .warn p {
    margin: 0;
  }
</style>
