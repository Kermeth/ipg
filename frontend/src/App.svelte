<script lang="ts">
  import { untrack } from 'svelte';
  import { ask } from './lib/asking.svelte';
  import { shortcutOf } from './lib/shortcuts';
  import Settings from './lib/Settings.svelte';
  import Confirm from './lib/Confirm.svelte';
  import ModelChip from './lib/ModelChip.svelte';
  import { recheck } from './lib/connection.svelte';
  import { asking } from './lib/asking.svelte';
  import Worlds from './lib/Worlds.svelte';
  import WorldHome from './lib/WorldHome.svelte';
  import { t } from './lib/i18n/index.svelte';
  import { load as loadTheme } from './lib/theme.svelte';
  import { hasUnsaved } from './lib/unsaved.svelte';

  // Settings opens as a panel over whatever is on screen, so a world stays open behind it.
  let settingsOpen = $state(false);
  // Non-empty means a world is open and its screens replace the list.
  let openWorld = $state('');
  // Bumped when Settings brings a deleted world back, so the list reloads.
  let worldsVersion = $state(0);

  // The transcript's colours are a document-level concern, loaded once here.
  $effect(() => {
    void loadTheme();
  });

  /** Leaving a screen throws away whatever its editor has not saved, so ask first. */
  async function leave(go: () => void) {
    if (hasUnsaved() && !(await ask(t('nav.discard'), { ok: t('confirm.discard'), danger: true }))) return;
    go();
  }

  // Once on start. recheck reads connection.checking, so a tracked call would re-run this
  // effect every time a probe finished: an endless probe (and test embedding) loop.
  $effect(() => {
    untrack(() => void recheck());
  });

  /** Settings is a detour from wherever you are, so one button toggles it. */
  function toggleSettings() {
    leave(() => {
      settingsOpen = !settingsOpen;
      // What was changed there may have been the connection.
      if (!settingsOpen) void recheck();
    });
  }

  $effect(() => {
    window.addEventListener('keydown', keydown, true);
    return () => window.removeEventListener('keydown', keydown, true);
  });

  // While Settings is open it owns the keyboard: Esc closes it, and the screen behind it
  // takes no shortcuts.
  function keydown(e: KeyboardEvent) {
    if (!settingsOpen || asking.current) return;
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      toggleSettings();
    } else if (e.altKey || shortcutOf(e)) {
      e.stopPropagation();
    }
  }
</script>

<div class="app">
  <!-- In a world, its own bar carries the name and Settings, so the story gets the height. -->
  {#if !openWorld}
  <header>
    <div class="brand">
      <h1>{t('app.name')}</h1>
      <p>{t('app.tagline')}</p>
    </div>
    <nav>
      <ModelChip onopen={toggleSettings} />
      <button class:active={settingsOpen} onclick={toggleSettings}>{t('nav.settings')}</button>
    </nav>
  </header>
  {/if}

  <main class:tight={!!openWorld}>
    {#if openWorld}
      <WorldHome worldId={openWorld} onBack={() => leave(() => (openWorld = ''))} onSettings={toggleSettings} />
    {:else}
      {#key worldsVersion}
        <Worlds onOpen={(id) => (openWorld = id)} onSettings={toggleSettings} />
      {/key}
    {/if}
  </main>

  {#if settingsOpen}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="scrim" onclick={toggleSettings}></div>
    <div class="sheet" role="dialog" aria-modal="true" aria-label={t('nav.settings')}>
      <button class="icon-btn close" onclick={toggleSettings} aria-label={t('nav.closeSettings')}
        title={t('nav.closeSettings')}>×</button>
      <Settings onbroughtback={() => worldsVersion++} />
    </div>
  {/if}
  <Confirm />
</div>

<style>
  .app {
    display: flex;
    flex-direction: column;
    block-size: 100vh;
  }

  header {
    display: flex;
    align-items: flex-end;
    justify-content: space-between;
    gap: 2rem;
    padding-block: 1.25rem;
    padding-inline: 2rem;
    border-block-end: 1px solid var(--border);
    /* The header is the drag handle. The template dragged from the whole body, which
       would fight text selection once the transcript exists. */
    --wails-draggable: drag;
  }

  .brand h1 {
    margin: 0;
    font-size: 1.35rem;
    font-weight: 700;
    letter-spacing: 0.02em;
  }

  .brand p {
    margin: 0.15rem 0 0;
    font-size: 0.85rem;
    color: var(--fg-faint);
  }

  nav {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    --wails-draggable: no-drag;
  }

  nav button {
    padding-block: 0.4rem;
    padding-inline: 0.9rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: transparent;
    color: var(--fg-muted);
    font: inherit;
    cursor: pointer;
  }

  nav button:hover {
    color: var(--fg);
  }

  nav button.active {
    background: var(--bg-raised);
    border-color: var(--border);
    color: var(--fg);
  }

  main {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-block-size: 0;
    overflow-y: auto;
    padding-block: 1.5rem;
    padding-inline: 2rem;
  }

  /* Settings slides over the screen from the right; the screen stays as it was behind it. */
  .scrim {
    position: fixed;
    inset: 0;
    z-index: 800;
    background: rgb(0 0 0 / 0.45);
  }

  .sheet {
    position: fixed;
    z-index: 801;
    inset-block: 0;
    inset-inline-end: 0;
    inline-size: min(48rem, 100vw);
    overflow-y: auto;
    padding: 1.25rem 2rem 2rem;
    border-inline-start: 1px solid var(--border);
    background: var(--bg);
    box-shadow: -12px 0 40px rgb(0 0 0 / 0.4);
    animation: slide 0.18s ease-out;
  }

  .close {
    position: sticky;
    inset-block-start: 0;
    float: inline-end;
    z-index: 1;
    font-size: 1.3rem;
  }

  @keyframes slide {
    from {
      transform: translateX(2rem);
      opacity: 0;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .sheet {
      animation: none;
    }
  }

  main.tight {
    padding-block: 0.6rem 0.75rem;
    padding-inline: 1.25rem;
  }
</style>
