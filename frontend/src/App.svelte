<script lang="ts">
  import Settings from './lib/Settings.svelte';
  import Worlds from './lib/Worlds.svelte';
  import WorldHome from './lib/WorldHome.svelte';
  import { t } from './lib/i18n/index.svelte';
  import { load as loadTheme } from './lib/theme.svelte';
  import { hasUnsaved } from './lib/unsaved.svelte';

  type View = 'worlds' | 'settings';

  let view = $state<View>('worlds');
  // Non-empty means a world is open and its screens replace the list.
  let openWorld = $state('');

  // The transcript's colours are a document-level concern, loaded once here.
  $effect(() => {
    void loadTheme();
  });

  /** Leaving a screen throws away whatever its editor has not saved, so ask first. */
  function leave(go: () => void) {
    if (hasUnsaved() && !confirm(t('nav.discard'))) return;
    go();
  }

  /** Settings is a detour from wherever you are, so one button toggles it. */
  function toggleSettings() {
    leave(() => (view = view === 'settings' ? 'worlds' : 'settings'));
  }
</script>

<div class="app">
  <!-- In a world, its own bar carries the name and Settings, so the story gets the height. -->
  {#if !(openWorld && view !== 'settings')}
  <header>
    <div class="brand">
      <h1>{t('app.name')}</h1>
      <p>{t('app.tagline')}</p>
    </div>
    <nav>
      <button class:active={view === 'settings'} onclick={toggleSettings}>
        {view === 'settings' ? t('nav.leaveSettings') : t('nav.settings')}
      </button>
    </nav>
  </header>
  {/if}

  <main class:tight={openWorld && view !== 'settings'}>
    {#if view === 'settings'}
      <Settings />
    {:else if openWorld}
      <WorldHome worldId={openWorld} onBack={() => leave(() => (openWorld = ''))} onSettings={toggleSettings} />
    {:else}
      <Worlds onOpen={(id) => (openWorld = id)} />
    {/if}
  </main>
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
    gap: 0.25rem;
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

  main.tight {
    padding-block: 0.6rem 0.75rem;
    padding-inline: 1.25rem;
  }
</style>
