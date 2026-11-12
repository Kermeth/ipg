<script lang="ts">
  import { ChatService } from '../../bindings/ipg/internal/app';
  import type { SceneEntry } from '../../bindings/ipg/internal/app/models';
  import { t, locale } from './i18n/index.svelte';
  import { sceneName, sceneWhen } from './scenes';

  // The story's past scenes as a trail above the chat: the latest few as chips, the rest in a
  // list behind "…", then the scene being played. Clicking a past one opens it to read. It
  // reloads whenever `version` changes (a scene began, memory wrote a summary).
  let {
    worldId,
    sceneId,
    version,
    reading,
    onopen,
    onback,
  }: {
    worldId: string;
    sceneId: string;
    version: number;
    reading: string;
    onopen: (s: SceneEntry) => void;
    onback: () => void;
  } = $props();

  // How many past scenes show as chips; the rest are behind "…".
  const SHOWN = 3;

  let scenes = $state<SceneEntry[]>([]);
  let listing = $state(false);

  $effect(() => {
    const id = worldId;
    void version;
    void sceneId;
    ChatService.Scenes(id)
      .then((s) => {
        if (id === worldId) scenes = s ?? [];
      })
      .catch(() => {
        // The trail is a convenience; the chat goes on without it.
      });
  });

  const past = $derived(scenes.filter((s) => s.id !== sceneId));
  const hidden = $derived(past.slice(0, Math.max(0, past.length - SHOWN)));
  const shown = $derived(past.slice(Math.max(0, past.length - SHOWN)));
  function open(s: SceneEntry) {
    listing = false;
    onopen(s);
  }

  function hint(s: SceneEntry): string {
    const when = sceneWhen(s, locale(), t);
    const lines = t('trail.lines', { n: s.story });
    return [when, lines, t(`trail.state.${s.summaryState}`)].filter(Boolean).join(' · ');
  }
</script>

{#if past.length > 0}
  <nav class="trail" aria-label={t('trail.label')}>
    {#if hidden.length > 0}
      <div class="more">
        <button class="crumb" class:on={listing} onclick={() => (listing = !listing)}
          title={t('trail.earlier', { n: hidden.length })} aria-expanded={listing}>…</button>
        {#if listing}
          <ul class="list">
            {#each hidden as s (s.id)}
              <li>
                <button class:on={reading === s.id} onclick={() => open(s)}>
                  <span class="name">{sceneName(s, t)}</span>
                  <span class="hint">{hint(s)}</span>
                </button>
              </li>
            {/each}
          </ul>
        {/if}
      </div>
      <span class="sep" aria-hidden="true">›</span>
    {/if}
    {#each shown as s (s.id)}
      <button class="crumb" class:on={reading === s.id} title={hint(s)} onclick={() => open(s)}>
        {#if s.summaryState === 'ready'}<span class="dot" aria-hidden="true"></span>{/if}
        {sceneName(s, t)}
      </button>
      <span class="sep" aria-hidden="true">›</span>
    {/each}
    <button class="crumb now" class:on={reading === ''} onclick={onback} disabled={reading === ''}>
      {t('trail.now')}
    </button>
  </nav>
{/if}

<style>
  .trail {
    display: flex;
    align-items: center;
    gap: 0.3rem;
    min-inline-size: 0;
    overflow-x: auto;
    scrollbar-width: thin;
    font-size: 0.8rem;
  }

  .crumb {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    flex: 0 1 auto;
    min-inline-size: 0;
    max-inline-size: 14rem;
    padding: 0.15rem 0.6rem;
    border: 1px solid transparent;
    border-radius: 999px;
    background: transparent;
    color: var(--fg-muted);
    font: inherit;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    cursor: pointer;
  }

  .crumb:hover {
    border-color: var(--border);
    color: var(--fg);
  }

  .crumb.on {
    border-color: var(--accent);
    color: var(--fg);
  }

  .crumb.now {
    flex-shrink: 0;
  }

  .crumb.now:disabled {
    cursor: default;
    color: var(--fg);
    font-weight: 600;
  }

  .crumb.now:disabled:hover {
    border-color: var(--accent);
  }

  .dot {
    flex-shrink: 0;
    inline-size: 0.4rem;
    block-size: 0.4rem;
    border-radius: 50%;
    background: var(--accent);
  }

  .sep {
    flex-shrink: 0;
    color: var(--fg-faint);
  }

  .more {
    position: relative;
    flex-shrink: 0;
  }

  .list {
    position: fixed;
    z-index: 20;
    margin: 0.3rem 0 0;
    padding: 0.3rem;
    list-style: none;
    max-block-size: 50vh;
    min-inline-size: 16rem;
    overflow-y: auto;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-raised);
    box-shadow: 0 6px 20px rgb(0 0 0 / 0.35);
  }

  .list button {
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
    inline-size: 100%;
    padding: 0.35rem 0.55rem;
    border: 1px solid transparent;
    border-radius: 6px;
    background: transparent;
    color: var(--fg);
    font: inherit;
    text-align: start;
    cursor: pointer;
  }

  .list button:hover,
  .list button.on {
    border-color: var(--border);
  }

  .hint {
    color: var(--fg-faint);
    font-size: 0.75rem;
  }
</style>
