<script lang="ts">
  import { WorldService } from '../../bindings/ipg/internal/app';
  import type { World } from '../../bindings/ipg/internal/store/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  let { onOpen }: { onOpen: (id: string) => void } = $props();

  let worlds = $state<World[]>([]);
  let name = $state('');
  let description = $state('');
  let errorCode = $state('');
  let busy = $state(false);

  $effect(() => {
    void refresh();
  });

  async function refresh() {
    try {
      worlds = (await WorldService.List()) ?? [];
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

  async function remove(w: World) {
    if (!confirm(t('worlds.confirmDelete', { name: w.name }))) return;
    try {
      await WorldService.Delete(w.id);
      await refresh();
    } catch (err) {
      errorCode = codeOf(err);
    }
  }
</script>

<section class="panel">
  <h2>{t('worlds.title')}</h2>

  {#if worlds.length === 0}
    <p class="empty">{t('worlds.empty')}</p>
  {:else}
    <ul class="list">
      {#each worlds as w (w.id)}
        <li>
          <button class="open" onclick={() => onOpen(w.id)}>
            <span class="name">{w.name}</span>
            {#if w.description}<span class="desc">{w.description}</span>{/if}
          </button>
          <button class="ghost" onclick={() => remove(w)} aria-label={t('worlds.delete')}>
            {t('worlds.delete')}
          </button>
        </li>
      {/each}
    </ul>
  {/if}

  <form class="create" onsubmit={create}>
    <h3>{t('worlds.new')}</h3>
    <input bind:value={name} placeholder={t('worlds.name')} required />
    <textarea bind:value={description} rows="3" placeholder={t('worlds.description')}></textarea>
    <button type="submit" disabled={busy || !name.trim()}>{t('worlds.create')}</button>
  </form>

  {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
</section>

<style>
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
</style>
