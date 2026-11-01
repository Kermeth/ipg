<script lang="ts">
  import { WorldService } from '../../bindings/ipg/internal/app';
  import type { World } from '../../bindings/ipg/internal/store/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  // The world's own screens arrive milestone by milestone: chat in M2, map in M4, memory in M5.
  let { worldId, onBack }: { worldId: string; onBack: () => void } = $props();

  let world = $state<World | null>(null);
  let errorCode = $state('');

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
</script>

<section class="home">
  <button class="back" onclick={onBack}>{t('nav.back')}</button>
  {#if world}
    <h2>{world.name}</h2>
    {#if world.description}<p>{world.description}</p>{/if}
  {/if}
  {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
</section>

<style>
  .home { display: flex; flex-direction: column; gap: 1rem; max-inline-size: 44rem; }
  h2 { margin: 0; font-size: 1.25rem; font-weight: 600; }
  p { margin: 0; color: var(--fg-muted); line-height: 1.5; }
  .error { color: var(--bad); }
  .back {
    align-self: start;
    padding-block: 0.35rem;
    padding-inline: 0.8rem;
    border: 1px solid var(--border);
    border-radius: 7px;
    background: transparent;
    color: var(--fg-faint);
    font: inherit;
    cursor: pointer;
  }
</style>
