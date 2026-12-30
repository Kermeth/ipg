<script lang="ts">
  // Who comes along on a move: everybody present, unless unticked.
  import type { CastEntry } from '../../bindings/ipg/internal/app/models';
  import { t } from './i18n/index.svelte';

  let { present, going = $bindable() }: { present: CastEntry[]; going: string[] } = $props();

  // Who was left out by hand; anybody arriving meanwhile comes too.
  let staying = $state<string[]>([]);
  $effect(() => {
    going = present.map((c) => c.id).filter((id) => !staying.includes(id));
  });

  function toggle(id: string) {
    staying = staying.includes(id) ? staying.filter((x) => x !== id) : [...staying, id];
  }
</script>

{#if present.length}
  <div class="with">
    <span class="label">{t('scene.companions')}</span>
    {#each present as c (c.id)}
      <label><input type="checkbox" checked={!staying.includes(c.id)} onchange={() => toggle(c.id)} /> {c.name}</label>
    {/each}
  </div>
{/if}

<style>
  .with {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.35rem 0.8rem;
    font-size: 0.88rem;
  }

  .label {
    font-size: 0.7rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--fg-faint);
  }
</style>
