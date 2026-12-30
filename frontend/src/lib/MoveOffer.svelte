<script lang="ts">
  // The player's words lead to a place: offer to go, with whom they choose. One the map does not
  // have can be renamed and put on another map first. Nothing is added or moves until they say
  // so, and sending the message as it is remains one key away.
  import type { CastEntry, MapLevel, NewPlace } from '../../bindings/ipg/internal/app/models';
  import Companions from './Companions.svelte';
  import { levelFor } from './moveoffer';
  import { t } from './i18n/index.svelte';

  let { name, levels, indoors, present, ongo, ondismiss }: {
    name: string;
    /** The maps a new place could go on, or null when the place is on the map already. */
    levels: MapLevel[] | null;
    indoors: boolean;
    present: CastEntry[];
    ongo: (companions: string[], fresh: NewPlace | null) => void;
    ondismiss: () => void;
  } = $props();

  let going = $state<string[]>([]);
  // What the user changed; until then both follow the words as they are typed.
  let renamed = $state<string | null>(null);
  let chosen = $state<string | null>(null);
  const called = $derived(renamed ?? name);
  const on = $derived(chosen ?? levelFor(called, levels ?? [], indoors));

  function go() {
    if (levels && !called.trim()) return;
    ongo(going, levels ? { name: called.trim(), parentId: on } : null);
  }
</script>

<div class="offer" role="group" aria-label={t(levels ? 'offer.add' : 'offer.go', { name: called })}>
  <button type="button" class="btn small" disabled={!!levels && !called.trim()} onclick={go}>
    {t(levels ? 'offer.add' : 'offer.go', { name: called })}
  </button>
  {#if levels}
    <input type="text" class="input" value={called} maxlength="60" aria-label={t('offer.name')} title={t('offer.name')}
      oninput={(e) => (renamed = e.currentTarget.value)}
      onkeydown={(e) => { if (e.key === 'Enter' && !e.isComposing) { e.preventDefault(); go(); } }} />
    <select class="input" value={on} aria-label={t('offer.on')} title={t('offer.on')} onchange={(e) => (chosen = e.currentTarget.value)}>
      {#each levels as l (l.id)}
        <option value={l.id}>{l.id ? t('offer.inside', { name: l.name }) : t('map.world')}</option>
      {/each}
    </select>
  {/if}
  <Companions {present} bind:going />
  <span class="grow"></span>
  <button type="button" class="icon-btn" onclick={ondismiss} title={t('offer.stay')} aria-label={t('offer.stay')}>×</button>
</div>

<style>
  .offer {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem 0.9rem;
    padding: 0.45rem 0.7rem;
    border: 1px solid color-mix(in srgb, var(--accent) 45%, var(--border));
    border-radius: 8px;
    background: color-mix(in srgb, var(--accent) 10%, transparent);
  }

  .offer .input {
    inline-size: 12rem;
    padding-block: 0.25rem;
    font-size: 0.88rem;
  }

  .grow {
    flex: 1;
  }
</style>
