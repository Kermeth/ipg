<script lang="ts">
  import Settings from './lib/Settings.svelte';
  import Campaigns from './lib/Campaigns.svelte';
  import CharacterSheet from './lib/CharacterSheet.svelte';
  import World from './lib/World.svelte';
  import Factions from './lib/Factions.svelte';
  import Play from './lib/Play.svelte';
  import Cast from './lib/Cast.svelte';
  import Places from './lib/Places.svelte';
  import Journal from './lib/Journal.svelte';
  import { t } from './lib/i18n/index.svelte';
  import { load as loadTheme } from './lib/theme.svelte';

  type View = 'campaigns' | 'settings';
  // Within an open campaign: its character sheet, or its authored world.
  type CampaignTab = 'play' | 'journal' | 'sheet' | 'cast' | 'places' | 'world' | 'factions';

  let view = $state<View>('campaigns');
  // Non-empty means the campaign screen is showing that campaign's sheet rather than the
  // list. Play itself arrives in M4.
  let openCampaign = $state('');
  let campaignTab = $state<CampaignTab>('play');

  // The transcript's colours are a document-level concern, so they are loaded once here
  // rather than by whichever screen happens to open first.
  $effect(() => {
    void loadTheme();
  });
</script>

<div class="app">
  <header>
    <div class="brand">
      <h1>{t('app.name')}</h1>
      <p>{t('app.tagline')}</p>
    </div>
    <nav>
      <button class:active={view === 'campaigns'} onclick={() => (view = 'campaigns')}>
        {t('nav.campaigns')}
      </button>
      <button class:active={view === 'settings'} onclick={() => (view = 'settings')}>
        {t('nav.settings')}
      </button>
    </nav>
  </header>

  <main>
    {#if view === 'settings'}
      <Settings />
    {:else if openCampaign}
      <div class="tabs">
        <button class="back" onclick={() => (openCampaign = '')}>{t('nav.back')}</button>
        <button class:active={campaignTab === 'play'} onclick={() => (campaignTab = 'play')}>
          {t('nav.playTab')}
        </button>
        <button class:active={campaignTab === 'journal'} onclick={() => (campaignTab = 'journal')}>
          {t('nav.journal')}
        </button>
        <button class:active={campaignTab === 'sheet'} onclick={() => (campaignTab = 'sheet')}>
          {t('sheet.title')}
        </button>
        <button class:active={campaignTab === 'cast'} onclick={() => (campaignTab = 'cast')}>
          {t('nav.cast')}
        </button>
        <button class:active={campaignTab === 'places'} onclick={() => (campaignTab = 'places')}>
          {t('nav.places')}
        </button>
        <button class:active={campaignTab === 'world'} onclick={() => (campaignTab = 'world')}>
          {t('nav.world')}
        </button>
        <button class:active={campaignTab === 'factions'} onclick={() => (campaignTab = 'factions')}>
          {t('nav.factions')}
        </button>
      </div>
      {#if campaignTab === 'play'}
        <Play campaignId={openCampaign} onOpenWorld={() => (campaignTab = 'world')} />
      {:else if campaignTab === 'journal'}
        <Journal campaignId={openCampaign} />
      {:else if campaignTab === 'sheet'}
        <CharacterSheet campaignId={openCampaign} />
      {:else if campaignTab === 'cast'}
        <Cast campaignId={openCampaign} />
      {:else if campaignTab === 'places'}
        <Places campaignId={openCampaign} />
      {:else if campaignTab === 'factions'}
        <Factions campaignId={openCampaign} />
      {:else}
        <World campaignId={openCampaign} />
      {/if}
    {:else}
      <Campaigns onOpen={(id) => { openCampaign = id; campaignTab = 'play'; }} />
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

  .tabs {
    display: flex;
    gap: 0.25rem;
    margin-block-end: 1.25rem;
  }

  .tabs button {
    padding-block: 0.35rem;
    padding-inline: 0.8rem;
    border: 1px solid transparent;
    border-radius: 7px;
    background: transparent;
    color: var(--fg-muted);
    font: inherit;
    font-size: 0.9rem;
    cursor: pointer;
  }

  .tabs button.active {
    background: var(--bg-raised);
    border-color: var(--border);
    color: var(--fg);
  }

  .tabs button.back {
    margin-inline-end: 0.5rem;
    color: var(--fg-faint);
  }
</style>
