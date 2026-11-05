<script lang="ts">
  import { CharacterService, ChatService } from '../../bindings/ipg/internal/app';
  import type { Character } from '../../bindings/ipg/internal/store/models';
  import Avatar from './Avatar.svelte';
  import CharacterEditor from './CharacterEditor.svelte';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import { hasUnsaved, markUnsaved } from './unsaved.svelte';

  let { worldId }: { worldId: string } = $props();

  let cast = $state<Character[]>([]);
  let selected = $state('');
  let errorCode = $state('');
  let busy = $state(false);
  // What the import is doing now, or what became of the tidy once it is done.
  let note = $state('');
  let fileInput: HTMLInputElement | undefined = $state();

  const current = $derived(cast.find((c) => c.id === selected));

  $effect(() => {
    void refresh(worldId);
  });

  async function refresh(id = worldId) {
    try {
      cast = (await CharacterService.List(id)) ?? [];
      if (!cast.some((c) => c.id === selected)) selected = cast[0]?.id ?? '';
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  function choose(id: string) {
    if (id === selected) return;
    if (hasUnsaved() && !confirm(t('nav.discard'))) return;
    markUnsaved(false);
    selected = id;
  }

  async function create() {
    errorCode = '';
    try {
      const c = await CharacterService.Create(worldId, {
        name: t('cast.newName'),
        description: '', personality: '', core: '', scenario: '', firstMes: '',
        alternateGreetings: [], mesExample: '', systemPrompt: '', postHistory: '',
        honourCardPrompts: false,
        strengths: [], weaknesses: [],
      });
      await refresh();
      selected = c.id;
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
    let why = '';
    for (const f of files) {
      let c;
      try {
        c = await CharacterService.Import(worldId, await read(f));
        last = c.id;
      } catch (err) {
        errorCode = codeOf(err);
        continue;
      }
      // One model call sorts the card into the app's fields; the original text is kept.
      note = t('cast.tidying', { name: c.name });
      try {
        const res = await ChatService.TidyCard(worldId, c.id);
        if (res.lore > 0) lore.push(t('cast.loreAdded', { name: c.name, n: res.lore, book: res.loreBook }));
      } catch (err) {
        untidy.push(c.name);
        why = codeOf(err);
      }
    }
    const notes = [...lore];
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
      <button class="btn small" onclick={create}>{t('cast.new')}</button>
      <button class="btn small ghost" onclick={() => fileInput?.click()} disabled={busy}>{t('cast.import')}</button>
      <input bind:this={fileInput} type="file" accept=".png,.json,image/png,application/json" multiple hidden onchange={importCards} />
    </div>
    {#each cast as c (c.id)}
      <button class="row" class:selected={c.id === selected} onclick={() => choose(c.id)}>
        <Avatar characterId={c.id} version={c.portraitVersion} name={c.name} size="sm" />
        <span class="name">{c.name}</span>
        {#if c.isPlayer}<span class="tag">{t('cast.player')}</span>{/if}
      </button>
    {/each}
    <p class="hint">{t('cast.importHint')}</p>
    {#if note}<p class="hint note">{note}</p>{/if}
    {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
  </aside>

  <div class="detail">
    {#if current}
      <CharacterEditor character={current} {worldId} onsaved={saved} ondeleted={() => refresh()} />
    {:else}
      <p class="empty">{t('cast.empty')}</p>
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

  .name {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .tag {
    font-size: 0.7rem;
    color: var(--fg-faint);
  }

  .note {
    color: var(--fg);
  }

  .detail {
    overflow-y: auto;
    min-block-size: 0;
  }
</style>
