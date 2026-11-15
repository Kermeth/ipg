<script lang="ts">
  import type { CharacterState } from '../../bindings/ipg/internal/store/models';
  import { t } from './i18n/index.svelte';
  import { wornText, offText } from './trackers';

  // One person's tracked state, folded into the chat rail: a one-line summary under their
  // name, and the rest when opened. Editing stays in the Trackers tab.
  let {
    state,
    isPlayer = false,
    open = false,
  }: { state: CharacterState | undefined; isPlayer?: boolean; open?: boolean } = $props();

  const items = $derived(state?.inventory ?? []);
  const worn = $derived(wornText(state?.garments ?? [], t) || state?.outfit || '');
  const off = $derived(offText(state?.garments ?? [], t));
  const closeness = $derived(isPlayer ? 0 : (state?.closeness ?? 0));
  const relation = $derived(isPlayer ? '' : (state?.relation ?? ''));
  const empty = $derived(!state || (!state.spot && !state.position && !state.mood && !worn && !off && !items.length && !relation && !closeness));
  // The folded line: where they are first, since it changes most, then how they feel.
  const line = $derived(
    [state?.spot, state?.position, state?.mood || relation].filter(Boolean).join(' · ') ||
      t('trackers.carryingN', { n: items.length }),
  );
</script>

{#if !empty && state}
  {#if !open}
    <span class="line" title={line}>{line}</span>
    {#if closeness}
      <span class="meter" title="{t('trackers.closeness')} {closeness > 0 ? '+' : ''}{closeness}">
        <span class="fill" class:neg={closeness < 0}
          style="inline-size: {Math.abs(closeness) * 5}%; {closeness < 0 ? 'inset-inline-end: 50%' : 'inset-inline-start: 50%'}"></span>
      </span>
    {/if}
  {:else}
    <dl>
      {#if state.spot}<dt>{t('trackers.spot')}</dt><dd>{state.spot}</dd>{/if}
      {#if state.position}<dt>{t('trackers.position')}</dt><dd>{state.position}</dd>{/if}
      {#if state.mood}<dt>{t('trackers.mood')}</dt><dd>{state.mood}</dd>{/if}
      {#if relation || closeness}
        <dt>{t('trackers.relation')}</dt>
        <dd>
          {relation || '—'}
          <span class="meter" title="{closeness > 0 ? '+' : ''}{closeness}">
            <span class="fill" class:neg={closeness < 0}
              style="inline-size: {Math.abs(closeness) * 5}%; {closeness < 0 ? 'inset-inline-end: 50%' : 'inset-inline-start: 50%'}"></span>
          </span>
        </dd>
      {/if}
      {#if worn}<dt>{t('trackers.outfit')}</dt><dd>{worn}</dd>{/if}
      {#if off}<dt>{t('trackers.takenOff')}</dt><dd>{off}</dd>{/if}
      {#if items.length}
        <dt>{t('trackers.inventory')}</dt>
        <dd class="chips">{#each items as it}<span class="chip">{it}</span>{/each}</dd>
      {/if}
    </dl>
  {/if}
{:else if open}
  <span class="line">{t('trackers.nothingYet')}</span>
{/if}

<style>
  .line {
    display: block;
    overflow: hidden;
    color: var(--fg-muted);
    font-size: 0.78rem;
    white-space: nowrap;
    text-overflow: ellipsis;
  }

  dl {
    display: grid;
    grid-template-columns: 1fr;
    gap: 0.1rem;
    margin: 0.3rem 0 0;
    font-size: 0.8rem;
  }

  dt {
    margin-block-start: 0.25rem;
    color: var(--fg-faint);
    font-size: 0.68rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
  }

  dt:first-child {
    margin-block-start: 0;
  }

  dd {
    margin: 0;
    min-inline-size: 0;
    overflow-wrap: anywhere;
  }

  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 0.2rem;
  }

  .chip {
    padding: 0 0.4rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    font-size: 0.75rem;
  }

  .meter {
    position: relative;
    display: block;
    block-size: 0.22rem;
    margin-block-start: 0.25rem;
    border-radius: 999px;
    background: var(--bg-raised);
  }

  .meter::after {
    content: '';
    position: absolute;
    inset-block: -2px;
    inset-inline-start: 50%;
    inline-size: 1px;
    background: var(--fg-faint);
  }

  .fill {
    position: absolute;
    inset-block: 0;
    border-radius: 999px;
    background: var(--ok);
  }

  .fill.neg {
    background: var(--bad);
  }
</style>
