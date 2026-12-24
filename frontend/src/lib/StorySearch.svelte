<script lang="ts">
  // Finds a line anywhere in the story, and saves the whole story as text. Ctrl+F opens it.
  import { ChatService, WorldService } from '../../bindings/ipg/internal/app';
  import type { SceneEntry, SearchHit } from '../../bindings/ipg/internal/app/models';
  import { codeOf } from './errors';
  import { locale, t, tError } from './i18n/index.svelte';
  import { sceneName, sceneWhen } from './scenes';
  import { storyText, type StoryScene } from './storytext';

  let {
    worldId,
    query = $bindable(''),
    ongo,
    onclose,
  }: {
    worldId: string;
    /** Kept by the chat, so the search is still there when it is opened again. */
    query?: string;
    ongo: (hit: SearchHit, scene: SceneEntry) => void;
    onclose: () => void;
  } = $props();

  const PAGE = 200;

  let scenes = $state<SceneEntry[]>([]);
  let hits = $state<SearchHit[]>([]);
  let more = $state(false);
  // What the hits shown are for, so "nothing found" never shows for a search still running.
  let done = $state('');
  let saving = $state(false);
  let saved = $state('');
  let errorCode = $state('');
  let field = $state<HTMLInputElement>();

  const byId = $derived(new Map(scenes.map((s) => [s.id, s])));

  $effect(() => field?.select());

  $effect(() => {
    ChatService.Scenes(worldId).then((s) => (scenes = s ?? []), (e) => (errorCode = codeOf(e)));
  });

  $effect(() => {
    const q = query.trim();
    if (q.length < 2) {
      hits = [];
      done = '';
      more = false;
      return;
    }
    const timer = setTimeout(async () => {
      try {
        const r = await ChatService.Search(worldId, q);
        if (q !== query.trim()) return;
        hits = r.hits ?? [];
        more = r.more;
        done = q;
        errorCode = '';
      } catch (e) {
        errorCode = codeOf(e);
      }
    }, 200);
    return () => clearTimeout(timer);
  });

  async function save() {
    saving = true;
    saved = '';
    errorCode = '';
    try {
      const world = await WorldService.Get(worldId);
      const all: StoryScene[] = [];
      for (const s of (await ChatService.Scenes(worldId)) ?? []) {
        const lines: StoryScene['lines'] = [];
        let before = Number.MAX_SAFE_INTEGER;
        for (let next = true; next; ) {
          const page = await ChatService.Older(worldId, s.id, before, PAGE);
          const got = page.messages ?? [];
          lines.unshift(...got);
          next = page.hasOlder && got.length > 0;
          if (got.length) before = got[0].idx;
        }
        const place = s.title.trim() ? s.place : '';
        all.push({ name: sceneName(s, t), when: [place, sceneWhen(s, locale(), t)].filter(Boolean).join(' · '), lines });
      }
      saved = await ChatService.SaveStory(worldId, storyText(world.name, all));
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      saving = false;
    }
  }
</script>

<div class="overlay" role="presentation" onclick={(e) => e.target === e.currentTarget && onclose()}>
  <div class="panel" role="dialog" aria-modal="true" aria-label={t('search.title')} tabindex="-1"
    onkeydown={(e) => {
      // The chat's shortcuts stay out of the dialog.
      e.stopPropagation();
      if (e.key === 'Escape') onclose();
    }}>
    <header>
      <strong>{t('search.title')}</strong>
      <button class="icon-btn" onclick={onclose} aria-label={t('chat.cancel')}>×</button>
    </header>
    <input class="input" type="search" bind:this={field} bind:value={query} placeholder={t('search.placeholder')}
      aria-label={t('search.placeholder')} />
    <div class="results" aria-live="polite">
      {#if done && hits.length === 0}
        <p class="hint">{t('search.none')}</p>
      {/if}
      {#each hits as h (h.messageId)}
        {@const scene = byId.get(h.sceneId)}
        <button class="hit" disabled={!scene} onclick={() => scene && ongo(h, scene)}>
          <span class="hint">{[h.role === 'narrator' ? t('portrait.narrator') : h.speaker, scene ? sceneName(scene, t) : ''].filter(Boolean).join(' · ')}</span>
          <span>{h.before}<mark>{h.match}</mark>{h.after}</span>
        </button>
      {/each}
      {#if more}<p class="hint">{t('search.more', { n: hits.length })}</p>{/if}
    </div>
    <footer>
      <button class="btn small ghost" disabled={saving || scenes.length === 0} onclick={save}>{t('search.save')}</button>
      {#if saved}<span class="hint" role="status">{t('worlds.exported', { path: saved })}</span>{/if}
      {#if errorCode}<span class="error" role="alert">{tError(errorCode)}</span>{/if}
    </footer>
  </div>
</div>

<style>
  .overlay {
    position: fixed;
    inset: 0;
    z-index: 30;
    display: grid;
    place-items: start center;
    padding-block-start: 8vh;
    background: rgb(0 0 0 / 55%);
    --wails-draggable: no-drag;
  }

  .panel {
    display: flex;
    flex-direction: column;
    gap: 0.8rem;
    inline-size: min(44rem, calc(100vw - 2rem));
    max-block-size: 80vh;
    padding: 1rem 1.2rem;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--bg);
  }

  header { display: flex; align-items: center; justify-content: space-between; }
  .results { display: flex; flex-direction: column; gap: 0.3rem; min-block-size: 0; overflow-y: auto; }
  .hit { display: flex; flex-direction: column; gap: 0.15rem; padding: 0.5rem 0.6rem; border: 1px solid transparent; border-radius: 8px; background: var(--bg-raised); color: var(--fg); font: inherit; font-size: 0.9rem; line-height: 1.45; text-align: start; cursor: pointer; overflow-wrap: anywhere; }
  .hit:hover, .hit:focus-visible { border-color: var(--accent); }
  mark { background: color-mix(in srgb, var(--accent) 45%, transparent); color: inherit; border-radius: 3px; }
  .hint { color: var(--fg-muted); font-size: 0.82rem; }
  p { margin: 0; }
  .error { color: var(--bad); font-size: 0.85rem; }
  footer { display: flex; align-items: center; gap: 0.75rem; flex-wrap: wrap; }
</style>
