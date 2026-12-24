<script lang="ts">
  import { ask } from './asking.svelte';
  import { BackupService, WorldService } from '../../bindings/ipg/internal/app';
  import type { World } from '../../bindings/ipg/internal/store/models';
  import type { ExampleWorld } from '../../bindings/ipg/internal/app/models';
  import ConnectCard from './ConnectCard.svelte';
  import UpdateNotice from './UpdateNotice.svelte';
  import WorldEditor from './WorldEditor.svelte';
  import { saveDraft } from './drafts';
  import { locale, t, tError } from './i18n/index.svelte';
  import { inLanguageFirst } from './i18n/system';
  import { codeOf } from './errors';

  let { onOpen, onSettings }: { onOpen: (id: string) => void; onSettings: () => void } = $props();

  let worlds = $state<World[]>([]);
  let examples = $state<ExampleWorld[]>([]);
  let loaded = $state(false);
  const readyMade = $derived(inLanguageFirst(examples, locale()));
  // Nothing here yet: the ready-made worlds are the quickest way in, so they come first.
  const fresh = $derived(loaded && worlds.length === 0);
  let name = $state('');
  let description = $state('');
  let errorCode = $state('');
  let busy = $state(false);
  let editing = $state<World | null>(null);
  // The world just deleted, while the list offers to bring it back.
  let gone = $state<{ file: string; name: string } | null>(null);

  $effect(() => {
    void refresh();
  });

  async function refresh() {
    try {
      worlds = (await WorldService.List()) ?? [];
      examples = (await WorldService.Examples()) ?? [];
      loaded = true;
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function create(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    errorCode = '';
    try {
      const w = await WorldService.Create(name, description);
      name = '';
      description = '';
      await refresh();
      onOpen(w.id);
    } catch (err) {
      errorCode = codeOf(err);
    } finally {
      busy = false;
    }
  }

  let notice = $state('');
  let fileInput: HTMLInputElement | undefined = $state();

  async function exportWorld(w: World) {
    errorCode = '';
    notice = '';
    try {
      const path = await WorldService.Export(w.id);
      if (path) notice = t('worlds.exported', { path });
    } catch (err) {
      errorCode = codeOf(err);
    }
  }

  async function importWorld(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    errorCode = '';
    notice = '';
    busy = true;
    try {
      const w = await WorldService.Import(await file.text());
      await refresh();
      notice = t('worlds.imported', { name: w.name });
    } catch (err) {
      errorCode = codeOf(err);
    } finally {
      busy = false;
    }
  }

  // A ready-made world is built as a new world of the user's, and opened.
  async function addExample(ex: ExampleWorld) {
    errorCode = '';
    notice = '';
    busy = true;
    try {
      const w = await WorldService.AddExample(ex.id);
      await refresh();
      onOpen(w.id);
    } catch (err) {
      errorCode = codeOf(err);
    } finally {
      busy = false;
    }
  }

  async function bringBack() {
    if (!gone) return;
    errorCode = '';
    try {
      await BackupService.BringBack(gone.file);
      gone = null;
      await refresh();
    } catch (err) {
      errorCode = codeOf(err);
    }
  }

  async function remove(w: World) {
    if (!(await ask(t('worlds.confirmDelete', { name: w.name }), { ok: t('confirm.delete'), danger: true }))) return;
    try {
      gone = { file: await WorldService.Delete(w.id), name: w.name };
      saveDraft(w.id, '');
      await refresh();
    } catch (err) {
      errorCode = codeOf(err);
    }
  }
</script>

<section class="panel">
  <h2>{t('worlds.title')}</h2>
  {#if gone?.file}
    <p class="gone" role="status">
      {t('worlds.deleted', { name: gone.name })}
      <button class="btn small ghost" onclick={bringBack}>{t('backup.bringBack')}</button>
    </p>
  {/if}

  <UpdateNotice askNow={worlds.length > 0} />

  <ConnectCard onsettings={onSettings} />

  {#if fresh}
    {@render ready()}
    <p class="empty">{t('worlds.empty')}</p>
  {:else if worlds.length > 0}
    <ul class="list">
      {#each worlds as w (w.id)}
        <li>
          <button class="open" onclick={() => onOpen(w.id)}>
            <span class="name">{w.name}</span>
            {#if w.description}<span class="desc">{w.description}</span>{/if}
          </button>
          <button class="ghost" onclick={() => (editing = w)} title={t('worldEdit.open')}>{t('worldEdit.edit')}</button>
          <button class="ghost" onclick={() => exportWorld(w)} title={t('worlds.exportHint')}>
            {t('worlds.export')}
          </button>
          <button class="ghost" onclick={() => remove(w)} aria-label={t('worlds.delete')}>
            {t('worlds.delete')}
          </button>
        </li>
      {/each}
    </ul>
  {/if}

  <div class="import">
    <button class="ghost" disabled={busy} onclick={() => fileInput?.click()}>{t('worlds.import')}</button>
    <input type="file" accept=".json,application/json" hidden bind:this={fileInput} onchange={importWorld} />
    {#if notice}<span class="notice">{notice}</span>{/if}
  </div>

  {#if loaded && !fresh}{@render ready()}{/if}

  {#snippet ready()}
  {#if examples.length > 0}
    <div class="examples">
      <h3>{t(fresh ? 'worlds.start' : 'worlds.examples')}</h3>
      <ul class="list">
        {#each readyMade as ex, i (ex.id)}
          <li>
            <div class="example" class:first={fresh && i === 0}>
              <span class="name">{ex.name} <span class="lang">{t(`worlds.lang.${ex.language}`)}</span></span>
              <span class="desc">{ex.blurb}</span>
            </div>
            <button class:ghost={!fresh || i > 0} class="add" disabled={busy} onclick={() => addExample(ex)} title={t('worlds.addExampleHint')}>
              {t(fresh ? 'worlds.playNow' : 'worlds.addExample')}
            </button>
          </li>
        {/each}
      </ul>
    </div>
  {/if}
  {/snippet}

  <form class="create" onsubmit={create}>
    <h3>{t('worlds.new')}</h3>
    <input bind:value={name} placeholder={t('worlds.name')} required />
    <textarea bind:value={description} rows="3" placeholder={t('worlds.description')}></textarea>
    <button type="submit" disabled={busy || !name.trim()}>{t('worlds.create')}</button>
  </form>

  {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
</section>

{#if editing}
  <WorldEditor world={editing} onsaved={() => void refresh()} onclose={() => (editing = null)} />
{/if}

<style>
  .gone { display: flex; align-items: center; gap: 0.75rem; margin: 0; color: var(--fg-muted); }

  .panel {
    display: flex;
    flex-direction: column;
    gap: 1.5rem;
    max-inline-size: 44rem;
  }

  h2 { margin: 0; font-size: 1.25rem; font-weight: 600; }
  h3 { margin: 0; font-size: 1rem; font-weight: 600; }

  .empty { color: var(--fg-faint); margin: 0; }

  .list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .list li { display: flex; gap: 0.5rem; }

  .open {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.2rem;
    padding: 0.8rem 1rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
    color: var(--fg);
    font: inherit;
    text-align: start;
    cursor: pointer;
  }

  .open:hover { border-color: var(--accent); }
  .name { font-weight: 600; }
  .desc { color: var(--fg-muted); font-size: 0.9rem; }

  .create { display: flex; flex-direction: column; gap: 0.6rem; }

  .examples { display: flex; flex-direction: column; gap: 0.6rem; }

  .example {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    padding: 0.8rem 1rem;
    border: 1px dashed var(--border);
    border-radius: 10px;
  }

  .example.first { border-color: var(--accent); border-style: solid; }
  button.add { align-self: stretch; white-space: nowrap; }

  .lang {
    margin-inline-start: 0.4rem;
    padding: 0.05rem 0.45rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    color: var(--fg-muted);
    font-size: 0.75rem;
    font-weight: 400;
  }

  input,
  textarea {
    padding-block: 0.55rem;
    padding-inline: 0.7rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
    resize: vertical;
  }

  button {
    padding-block: 0.55rem;
    padding-inline: 1rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: var(--accent);
    color: var(--accent-fg);
    font: inherit;
    font-weight: 600;
    cursor: pointer;
    align-self: start;
  }

  button:disabled { opacity: 0.55; cursor: default; }

  button.ghost {
    background: transparent;
    border-color: var(--border);
    color: var(--fg-muted);
    font-weight: 400;
    align-self: stretch;
  }

  .error { color: var(--bad); margin: 0; }

  .import { display: flex; align-items: center; gap: 0.75rem; }
  .import button.ghost { align-self: auto; }
  .notice { color: var(--fg-muted); font-size: 0.9rem; word-break: break-all; }
</style>
