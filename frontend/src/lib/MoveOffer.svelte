<script lang="ts">
  // The player's words lead to a place: offer to go, with whom they choose. One the map does not
  // have can be renamed and put on another map first. Nothing is added or moves until they say
  // so. It is a question when the message waits to be sent, and an offer once it has been.
  import { onMount } from 'svelte';
  import type { CastEntry, MapLevel, NewPlace } from '../../bindings/ipg/internal/app/models';
  import Companions from './Companions.svelte';
  import { levelFor } from './moveoffer';
  import { t } from './i18n/index.svelte';

  let { name, levels, indoors, present, ongo, onstay, ondismiss }: {
    name: string;
    /** The maps a new place could go on, or null when the place is on the map already. */
    levels: MapLevel[] | null;
    indoors: boolean;
    present: CastEntry[];
    ongo: (companions: string[], fresh: NewPlace | null) => void;
    /** Sends the waiting message without going; only when there is one. */
    onstay?: () => void;
    ondismiss: () => void;
  } = $props();

  let going = $state<string[]>([]);
  // What the user changed; until then both follow the words as they are typed.
  let renamed = $state<string | null>(null);
  let chosen = $state<string | null>(null);
  const called = $derived(renamed ?? name);
  const label = $derived(t(levels ? 'offer.add' : 'offer.go', { name: called }));
  const unnamed = $derived(!!levels && !called.trim());
  const on = $derived(chosen ?? levelFor(called, levels ?? [], indoors));

  let goButton: HTMLButtonElement;
  export function focus() {
    goButton.focus();
  }
  onMount(() => {
    if (onstay) focus();
  });
  const back = $derived(t(onstay ? 'offer.back' : 'offer.stay'));

  // The Enter that sent the message, still held down, is no answer.
  function held(e: KeyboardEvent) {
    if (e.repeat && e.key === 'Enter') e.preventDefault();
  }

  function go() {
    if (unnamed) return;
    ongo(going, levels ? { name: called.trim(), parentId: on } : null);
  }
</script>

<div class="offer" role="group" aria-label={label}>
  <button type="button" class="btn small" bind:this={goButton} disabled={unnamed} onclick={go} onkeydown={held}>{label}</button>
  {#if onstay}
    <button type="button" class="btn small ghost" onclick={onstay} onkeydown={held}>{t('offer.stay')}</button>
  {/if}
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
  <button type="button" class="icon-btn" onclick={ondismiss} title={back} aria-label={back}>×</button>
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
