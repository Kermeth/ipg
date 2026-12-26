<script lang="ts">
  import { tick } from 'svelte';
  import { ask } from './asking.svelte';
  import { CharacterService, ChatService } from '../../bindings/ipg/internal/app';
  import type { Character } from '../../bindings/ipg/internal/store/models';
  import Avatar from './Avatar.svelte';
  import CharacterEditor from './CharacterEditor.svelte';
  import NewCharacter from './NewCharacter.svelte';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import { colourOf } from './colours.svelte';
  import { hasUnsaved, markUnsaved } from './unsaved.svelte';
  // hasUnsaved also lights the dot on the selected row while its editor holds edits.

  let { worldId }: { worldId: string } = $props();

  let cast = $state<Character[]>([]);
  let selected = $state('');
  let errorCode = $state('');
  let busy = $state(false);
  // What became of the tidy once the import is done.
  let note = $state('');
  // The card being tidied, while the model works on it. The tidy is one unstreamed call, so
  // there is no real progress to show: a sweeping bar, which card, and the seconds it has taken.
  let working = $state<{ name: string; i: number; n: number; since: number } | null>(null);
  let elapsed = $state(0);

  $effect(() => {
    if (!working) return;
    const since = working.since;
    elapsed = 0;
    const tick = setInterval(() => (elapsed = Math.floor((Date.now() - since) / 1000)), 1000);
    return () => clearInterval(tick);
  });
  let fileInput: HTMLInputElement | undefined = $state();

  const current = $derived(cast.find((c) => c.id === selected));
  // The "from an idea" panel holds the detail pane while it is open.
  let conceiving = $state(false);

  async function startIdea() {
    if (hasUnsaved() && !(await ask(t('nav.discard'), { ok: t('confirm.discard'), danger: true }))) return;
    markUnsaved(false);
    conceiving = true;
  }

  async function adopted(id: string) {
    conceiving = false;
    await refresh();
    if (id) selected = id;
  }

  $effect(() => {
    void refresh(worldId);
  });

  async function refresh(id = worldId) {
    try {
      cast = (await CharacterService.List(id)) ?? [];
      // With nobody but the player, the pane offers ways to add people, not the player's sheet.
      if (!cast.some((c) => c.id === selected)) selected = cast.some((c) => !c.isPlayer) ? cast[0].id : '';
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function choose(id: string) {
    if (conceiving) conceiving = false;
    else if (id === selected) return;
    if (hasUnsaved() && !(await ask(t('nav.discard'), { ok: t('confirm.discard'), danger: true }))) return;
    markUnsaved(false);
    selected = id;
    await toTop();
  }

  // A character opens at the top of their card, not where the last one was left; a new one
  // also puts the cursor in the name, selected, so typing replaces the placeholder.
  let detail: HTMLDivElement | undefined = $state();
  async function toTop(focusName = false) {
    await tick();
    detail?.scrollTo({ top: 0 });
    if (!focusName) return;
    const name = detail?.querySelector<HTMLInputElement>('input.name');
    name?.focus();
    name?.select();
  }

  async function create() {
    errorCode = '';
    try {
      const c = await CharacterService.Create(worldId, {
        name: t('cast.newName'),
        description: '', personality: '', core: '', role: '', appearance: '', scenario: '', firstMes: '',
        alternateGreetings: [], mesExample: '', systemPrompt: '', postHistory: '',
        honourCardPrompts: false,
        strengths: [], weaknesses: [], bonds: [],
      });
      await refresh();
      selected = c.id;
      conceiving = false;
      await toTop(true);
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  function read(file: File): Promise<string> {
    return new Promise((resolve, reject) => {
      const r = new FileReader();
      r.onload = () => resolve(String(r.result));
      r.onerror = () => reject(r.error);
      r.readAsDataURL(file);
    });
  }

  async function importCards(e: Event) {
    const files = [...((e.currentTarget as HTMLInputElement).files ?? [])];
    (e.currentTarget as HTMLInputElement).value = '';
    if (files.length === 0) return;
    busy = true;
    errorCode = '';
    note = '';
    let last = '';
    const untidy: string[] = [];
    const lore: string[] = [];
    const split: string[] = [];
    let why = '';
    for (const [i, f] of files.entries()) {
      let c;
      try {
        c = await CharacterService.Import(worldId, await read(f));
        last = c.id;
      } catch (err) {
        errorCode = codeOf(err);
        continue;
      }
      // One model call sorts the card into the app's fields; the original text is kept.
      working = { name: c.name, i: i + 1, n: files.length, since: Date.now() };
      try {
        const res = await ChatService.TidyCard(worldId, c.id);
        const members = res.split ?? [];
        if (members.length > 1) {
          split.push(t('cast.split', { card: c.name, n: members.length, names: members.join(', ') }));
        }
        if (res.untidied?.length) {
          untidy.push(...res.untidied);
          why ||= 'ERR_LLM_BAD_RESPONSE';
        }
        if (res.lore > 0) lore.push(t('cast.loreAdded', { name: c.name, n: res.lore, book: res.loreBook }));
      } catch (err) {
        untidy.push(c.name);
        why = codeOf(err);
      }
    }
    working = null;
    const notes = [...split, ...lore];
    if (untidy.length) notes.push(t('cast.untidy', { names: untidy.join(', '), why: tError(why) }));
    note = notes.join(' ');
    await refresh();
    if (last) selected = last;
    busy = false;
  }

  function saved(c: Character) {
    // Becoming the player changes everyone else's flag too, so reload rather than patch.
    if (c.isPlayer && !cast.find((x) => x.id === c.id)?.isPlayer) {
      void refresh();
      return;
    }
    cast = cast.map((x) => (x.id === c.id ? { ...x, ...c } : x));
  }
</script>

<div class="cast">
  <aside class="list">
    <div class="list-actions">
      <button class="btn small" onclick={startIdea} disabled={busy}>✨ {t('cast.fromIdea')}</button>
      <button class="btn small ghost" onclick={create}>{t('cast.new')}</button>
      <button class="btn small ghost" onclick={() => fileInput?.click()} disabled={busy}>{t('cast.import')}</button>
      <input bind:this={fileInput} type="file" accept=".png,.json,.charx,image/png,application/json" multiple hidden onchange={importCards} />
    </div>
    {#if working}
      <div class="working" role="status" aria-live="polite">
        <span class="working-text">{t('cast.tidying', { name: working.name })}</span>
        <div class="bar" aria-hidden="true"><span></span></div>
        <span class="hint working-meta">
          {#if working.n > 1}{t('cast.importCount', { i: working.i, n: working.n })} · {/if}{t('cast.elapsed', { s: elapsed })}
        </span>
      </div>
    {/if}
    {#each cast as c (c.id)}
      <button class="row" class:selected={c.id === selected} onclick={() => choose(c.id)}>
        <Avatar characterId={c.id} version={c.portraitVersion} name={c.name} size="sm" />
        <span class="who">
          <span class="name" style:color={colourOf(c) || undefined}>
            {c.name}
            {#if c.id === selected && hasUnsaved()}<span class="dot" title={t('cast.unsaved')}></span>{/if}
          </span>
          {#if c.core}<span class="core">{c.core}</span>{/if}
        </span>
        {#if c.isPlayer}<span class="tag">{t('cast.player')}</span>{/if}
      </button>
    {/each}
    <div class="foot">
      {#if note}
        <div class="notice">
          <p>{note}</p>
          <button class="icon-btn" aria-label={t('cast.dismiss')} onclick={() => (note = '')}>×</button>
        </div>
      {/if}
      {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
      <p class="hint">{t('cast.importHint')}</p>
    </div>
  </aside>

  <div class="detail" bind:this={detail}>
    {#if conceiving}
      <NewCharacter {worldId} {cast} onadopted={adopted} onclose={() => (conceiving = false)} />
    {:else if current}
      <CharacterEditor
        character={current}
        {worldId}
        others={cast.filter((x) => x.id !== current.id && !x.isPlayer).map((x) => x.name)}
        playerName={cast.find((x) => x.isPlayer)?.name ?? ''}
        onsaved={saved}
        ondeleted={() => refresh()}
      />
    {:else}
      <section class="start">
        <h3>{t('cast.start.title')}</h3>
        <button type="button" class="way" onclick={startIdea} disabled={busy}>
          <strong>✨ {t('cast.fromIdea')}</strong><span class="hint">{t('cast.start.idea')}</span>
        </button>
        <button type="button" class="way" onclick={() => fileInput?.click()} disabled={busy}>
          <strong>{t('cast.import')}</strong><span class="hint">{t('cast.start.import')}</span>
        </button>
        <button type="button" class="way" onclick={create} disabled={busy}>
          <strong>{t('cast.start.write')}</strong><span class="hint">{t('cast.start.writeHint')}</span>
        </button>
        <p class="hint">{t('cast.start.later')}</p>
      </section>
    {/if}
  </div>
</div>

<style>
  .cast {
    flex: 1;
    display: grid;
    grid-template-columns: 15rem 1fr;
    gap: 1.5rem;
    min-block-size: 0;
  }

  .list {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    overflow-y: auto;
  }

  .list-actions {
    display: flex;
    gap: 0.35rem;
    margin-block-end: 0.5rem;
  }

  .row {
    display: flex;
    align-items: center;
    gap: 0.55rem;
    padding: 0.35rem 0.5rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: transparent;
    color: var(--fg);
    font: inherit;
    font-size: 0.9rem;
    text-align: start;
    cursor: pointer;
  }

  .row:hover {
    background: var(--bg-raised);
  }

  .row.selected {
    border-color: var(--border);
    background: var(--bg-raised);
  }

  .who {
    flex: 1;
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
  }

  .name,
  .core {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .name {
    display: flex;
    align-items: center;
    gap: 0.4rem;
  }

  .core {
    font-size: 0.75rem;
    color: var(--fg-faint);
  }

  .dot {
    flex: none;
    inline-size: 0.45rem;
    block-size: 0.45rem;
    border-radius: 50%;
    background: var(--accent);
  }

  .tag {
    flex: none;
    padding: 0.05rem 0.45rem;
    border-radius: 999px;
    border: 1px solid color-mix(in srgb, var(--accent) 45%, transparent);
    background: color-mix(in srgb, var(--accent) 18%, transparent);
    color: var(--fg);
    font-size: 0.7rem;
  }

  .working {
    display: flex;
    flex-direction: column;
    gap: 0.45rem;
    margin-block-end: 0.5rem;
    padding: 0.65rem 0.75rem;
    border: 1px solid color-mix(in srgb, var(--accent) 45%, var(--border));
    border-radius: 8px;
    background: color-mix(in srgb, var(--accent) 10%, transparent);
  }

  .working-text {
    min-inline-size: 0;
    overflow-wrap: anywhere;
    font-size: 0.85rem;
  }

  .working-meta {
    font-variant-numeric: tabular-nums;
  }

  /* Indeterminate: a segment sweeping across, since the model gives no progress to measure. */
  .bar {
    position: relative;
    block-size: 3px;
    overflow: hidden;
    border-radius: 999px;
    background: color-mix(in srgb, var(--accent) 18%, transparent);
  }

  .bar span {
    position: absolute;
    inset-block: 0;
    inline-size: 35%;
    border-radius: inherit;
    background: var(--accent);
    animation: sweep 1.4s ease-in-out infinite;
  }

  @keyframes sweep {
    from {
      inset-inline-start: -35%;
    }
    to {
      inset-inline-start: 100%;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .bar span {
      animation-duration: 3s;
    }
  }

  .foot {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    margin-block-start: 0.75rem;
    padding-block-start: 0.75rem;
    border-block-start: 1px solid var(--border);
  }

  .notice {
    display: flex;
    align-items: flex-start;
    gap: 0.4rem;
    padding: 0.55rem 0.4rem 0.55rem 0.7rem;
    border: 1px solid color-mix(in srgb, var(--accent) 40%, var(--border));
    border-radius: 8px;
    background: color-mix(in srgb, var(--accent) 10%, transparent);
  }

  .notice p {
    flex: 1;
    margin: 0;
    font-size: 0.8rem;
    line-height: 1.45;
  }

  .start {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    max-inline-size: 34rem;
  }

  .start h3,
  .start p {
    margin: 0;
  }

  .way {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    padding: 0.75rem 0.9rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-raised);
    color: var(--fg);
    font: inherit;
    text-align: start;
    cursor: pointer;
  }

  .way:hover:not(:disabled) {
    border-color: var(--accent);
  }

  .way:disabled {
    opacity: 0.6;
    cursor: default;
  }

  .detail {
    overflow-y: auto;
    min-block-size: 0;
  }
</style>
