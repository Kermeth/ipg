<script lang="ts">
  import { ask } from './asking.svelte';
  import { WorldService } from '../../bindings/ipg/internal/app';
  import type { World } from '../../bindings/ipg/internal/store/models';
  import Chat from './Chat.svelte';
  import Cast from './Cast.svelte';
  import MapView from './Map.svelte';
  import Memory from './Memory.svelte';
  import Lore from './Lore.svelte';
  import Presets from './Presets.svelte';
  import ModelChip from './ModelChip.svelte';
  import WorldEditor from './WorldEditor.svelte';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import { hasUnsaved, markUnsaved } from './unsaved.svelte';

  let { worldId, onBack, onSettings }: { worldId: string; onBack: () => void; onSettings: () => void } = $props();

  type Tab = 'chat' | 'map' | 'cast' | 'memory' | 'lore' | 'preset';
  let tab = $state<Tab>('chat');
  let world = $state<World | null>(null);
  let errorCode = $state('');
  let editing = $state(false);

  $effect(() => {
    const id = worldId;
    void (async () => {
      try {
        world = await WorldService.Get(id);
      } catch (e) {
        errorCode = codeOf(e);
      }
    })();
  });

  async function go(next: Tab) {
    if (next === tab) return;
    if (hasUnsaved() && !(await ask(t('nav.discard'), { ok: t('confirm.discard'), danger: true }))) return;
    markUnsaved(false);
    tab = next;
  }
</script>

<section class="home">
  <!-- One row for everything above the story: the app's name, the way back, the world and its
       tabs, Settings. It is also the window's drag handle, as the app header is elsewhere. -->
  <div class="bar">
    <span class="brand">{t('app.name')}</span>
    <button class="back" onclick={onBack}>{t('nav.back')}</button>
    <h2>{world?.name ?? ''}</h2>
    {#if world}
      <button class="icon-btn" onclick={() => (editing = true)} title={t('worldEdit.open')}
        aria-label={t('worldEdit.open')}>✎</button>
    {/if}
    <nav class="tabs">
      <button class:active={tab === 'chat'} onclick={() => go('chat')}>{t('nav.chat')}</button>
      <button class:active={tab === 'map'} onclick={() => go('map')}>{t('nav.map')}</button>
      <button class:active={tab === 'cast'} onclick={() => go('cast')}>{t('nav.cast')}</button>
      <button class:active={tab === 'memory'} onclick={() => go('memory')}>{t('nav.memory')}</button>
      <button class:active={tab === 'lore'} onclick={() => go('lore')}>{t('nav.lore')}</button>
      <button class:active={tab === 'preset'} onclick={() => go('preset')}>{t('nav.preset')}</button>
      <span class="sep" aria-hidden="true"></span>
      <ModelChip onopen={onSettings} />
      <button onclick={onSettings}>{t('nav.settings')}</button>
    </nav>
  </div>
  {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
  {#if tab === 'chat'}
    <Chat {worldId} />
  {:else if tab === 'map'}
    <MapView {worldId} onplay={() => go('chat')} />
  {:else if tab === 'cast'}
    <Cast {worldId} />
  {:else if tab === 'memory'}
    <Memory {worldId} />
  {:else if tab === 'lore'}
    <Lore {worldId} />
  {:else}
    <Presets />
  {/if}
  {#if editing && world}
    <WorldEditor {world} onsaved={(w) => (world = w)} onclose={() => (editing = false)} />
  {/if}
</section>

<style>
  .home {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    min-block-size: 0;
  }

  .bar {
    display: flex;
    align-items: center;
    gap: 0.9rem;
    --wails-draggable: drag;
  }

  .bar button {
    --wails-draggable: no-drag;
  }

  .brand {
    font-size: 1.05rem;
    font-weight: 700;
    letter-spacing: 0.02em;
  }

  .sep {
    inline-size: 1px;
    align-self: stretch;
    margin-inline: 0.3rem;
    background: var(--border);
  }

  h2 {
    margin: 0;
    font-size: 1.15rem;
    font-weight: 600;
  }

  .tabs {
    display: flex;
    align-items: center;
    gap: 0.25rem;
    margin-inline-start: auto;
  }

  .tabs button,
  .back {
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

  .back {
    border-color: var(--border);
    color: var(--fg-faint);
  }
</style>
