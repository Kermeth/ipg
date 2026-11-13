<script lang="ts">
  // Matching the map's places with the lore entries that describe them: the model proposes,
  // the user keeps what is right, and the kept links give each place its entry's text (when
  // it has none) and the lore's spelling of its name.
  import { Events } from '@wailsio/runtime';
  import { ChatService, MapImportService } from '../../bindings/ipg/internal/app';
  import type { MapLoreMatch } from '../../bindings/ipg/internal/app/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  let { worldId, onclose }: { worldId: string; onclose: (applied: boolean) => void } = $props();

  let matches = $state<MapLoreMatch[] | null>(null);
  let keep = $state<boolean[]>([]);
  let busy = $state(true);
  let progress = $state({ done: 0, total: 0 });
  let errorCode = $state('');
  const kept = $derived(keep.filter(Boolean).length);

  $effect(() => {
    const id = worldId;
    const off = Events.On('lorematch.progress', (e: any) => {
      if (e.data?.worldId === id) progress = { done: e.data.done, total: e.data.total };
    });
    void (async () => {
      try {
        const found = (await MapImportService.MatchMapLore(id)) ?? [];
        matches = found;
        keep = found.map(() => true);
      } catch (e) {
        errorCode = codeOf(e);
        matches = [];
      } finally {
        busy = false;
      }
    })();
    return () => off();
  });

  async function apply() {
    if (!matches) return;
    busy = true;
    errorCode = '';
    try {
      await MapImportService.ApplyLoreMatches(
        worldId,
        matches.filter((_, i) => keep[i]).map((m) => ({ locationId: m.locationId, entryId: m.entryId, name: m.name })),
      );
      onclose(true);
    } catch (e) {
      errorCode = codeOf(e);
      busy = false;
    }
  }
</script>

<div class="overlay" role="presentation">
  <div class="sheet" role="dialog" aria-modal="true" aria-label={t('lorematch.title')} tabindex="-1"
    onkeydown={(e) => e.key === 'Escape' && !busy && onclose(false)}>
    <header>
      <strong>{t('lorematch.title')}</strong>
      <span class="grow"></span>
      {#if !busy}<button class="icon-btn" onclick={() => onclose(false)} aria-label={t('chat.cancel')}>×</button>{/if}
    </header>
    {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
    {#if matches === null}
      <div class="row">
        <span class="hint">{t('mapimport.lore.running', progress)}</span>
        <button class="btn small danger" onclick={() => ChatService.Abort()}>{t('chat.stop')}</button>
      </div>
    {:else if matches.length === 0}
      <p class="hint">{t('lorematch.none')}</p>
    {:else}
      <p class="hint">{t('lorematch.intro')}</p>
      <ul class="list">
        {#each matches as m, i (m.locationId)}
          <li>
            <label class="match">
              <input type="checkbox" bind:checked={keep[i]} />
              <span class="what">
                <strong>{m.current}</strong>
                {#if m.name !== m.current}<span class="rename">→ {m.name}</span>{/if}
                <span class="hint">{t('mapimport.lore.from', { title: m.title })}{m.exact ? '' : ` · ${t('lorematch.judged')}`}</span>
                {#if m.gist}<span class="hint gist">{m.gist}</span>{/if}
              </span>
            </label>
          </li>
        {/each}
      </ul>
    {/if}
    <footer>
      <span class="grow"></span>
      <button class="btn small ghost" disabled={busy} onclick={() => onclose(false)}>{t('chat.cancel')}</button>
      {#if matches && matches.length}
        <button class="btn small" disabled={busy || kept === 0} onclick={apply}>{t('lorematch.apply', { n: kept })}</button>
      {/if}
    </footer>
  </div>
</div>

<style>
  .overlay {
    position: fixed;
    inset: 0;
    z-index: 50;
    display: grid;
    place-items: center;
    background: color-mix(in srgb, var(--bg) 60%, transparent);
  }

  .sheet {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    inline-size: min(44rem, 94vw);
    max-block-size: 88vh;
    padding: 0.9rem 1rem;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--bg);
  }

  header,
  footer,
  .row {
    display: flex;
    align-items: center;
    gap: 0.6rem;
  }

  .grow {
    flex: 1;
  }

  .list {
    list-style: none;
    margin: 0;
    padding: 0;
    overflow-y: auto;
  }

  .match {
    display: flex;
    gap: 0.6rem;
    padding: 0.45rem 0.3rem;
    border-block-end: 1px solid var(--border);
    cursor: pointer;
  }

  .what {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
  }

  .rename {
    color: var(--accent);
  }

  .gist {
    font-style: italic;
  }
</style>
