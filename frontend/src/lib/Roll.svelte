<script lang="ts">
  import type { Detail } from '../../bindings/ipg/internal/rules/models';
  import { t } from './i18n/index.svelte';

  // A roll, taken apart. The engine used to send one line of slugs built for prompts, which
  // could show that a modifier applied but never which side it came from — so the rule that a
  // target's tag INVERTS, the least obvious one in the whole engine, was invisible exactly
  // where it mattered.
  let { detail, live = false }: { detail: Detail; live?: boolean } = $props();

  let open = $state(false);

  const mods = $derived(detail.modifiers ?? []);
  const band = $derived(detail.band?.toLowerCase() ?? 'unknown');

  // Sources are a closed vocabulary in internal/rules; anything unrecognised falls back to
  // the raw slug rather than to an empty label, because a modifier with no explanation is
  // worse than one explained in English.
  function sourceOf(source: string): string {
    const key = `roll.from.${source}`;
    const label = t(key);
    return label === key ? source : label;
  }

  function signed(n: number): string {
    return n > 0 ? `+${n}` : `${n}`;
  }
</script>

<div class="roll" class:live>
  <button class="head" onclick={() => (open = !open)} aria-expanded={open}>
    <span class="who">{t('play.roll')}</span>
    <span class="dice">{detail.dice[0]} + {detail.dice[1]}</span>
    {#if detail.net !== 0}
      <span class="net">{signed(detail.net)}</span>
    {/if}
    <span class="total">{detail.total}</span>
    <span class="band {band}">{t(`roll.band.${detail.band}`)}</span>
    <span class="chev" aria-hidden="true">{open ? '▾' : '▸'}</span>
  </button>

  {#if open}
    <div class="detail">
      <p class="what">
        {t(`actionKind.${detail.kind}`)}{#if detail.target}<span class="target"
            >{t('roll.against', { name: detail.target })}</span
          >{/if}
      </p>

      {#if mods.length === 0}
        <p class="none">{t('roll.noModifiers')}</p>
      {:else}
        <ul class="mods">
          {#each mods as m, i (i)}
            <li class:helps={m.value > 0} class:hurts={m.value < 0}>
              <span class="value">{signed(m.value)}</span>
              <span class="label">{m.label || m.slug}</span>
              <span class="source">{sourceOf(m.source)}</span>
              {#if m.source === 'target-tag'}
                <!-- Read from the actor's side, so the sign on screen is already flipped from
                     the polarity on the tag. Said out loud, because a player looking at
                     "+1 wounded" on the person they are hitting will otherwise read it as
                     the wound helping them. -->
                <span class="inverted" title={t('roll.invertedHint')}>{t('roll.inverted')}</span>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}

      <p class="sum">
        <span>{t('roll.dice', { a: detail.dice[0], b: detail.dice[1] })}</span>
        <span>{t('roll.net', { n: signed(detail.net) })}</span>
        <span class="eq">= {detail.total}</span>
      </p>
      <p class="bands">
        {t('roll.thresholds', {
          partial: detail.partialFrom,
          partialTo: detail.fullFrom - 1,
          full: detail.fullFrom,
        })}
      </p>
    </div>
  {/if}
</div>

<style>
  .roll {
    align-self: flex-start;
    max-inline-size: 100%;
    border: 1px solid color-mix(in srgb, var(--accent) 35%, var(--border));
    border-radius: 8px;
    background: var(--bg-input);
  }

  /* The live roll lands before the prose does, so it is the only thing on screen for a few
     seconds. A touch more presence while it waits. */
  .roll.live { border-color: color-mix(in srgb, var(--accent) 60%, var(--border)); }

  .head {
    display: flex;
    align-items: baseline;
    gap: 0.5rem;
    inline-size: 100%;
    padding: 0.45rem 0.7rem;
    border: 0;
    border-radius: 8px;
    background: none;
    color: var(--fg);
    font: inherit;
    font-size: 0.82rem;
    text-align: start;
    cursor: pointer;
  }

  .who {
    font-size: 0.68rem;
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .dice,
  .net,
  .total {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
  }
  .net { color: var(--fg-muted); }
  .total { font-weight: 700; }

  .band {
    margin-inline-start: auto;
    font-size: 0.7rem;
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
  }
  .band.miss { color: var(--bad); }
  .band.partial { color: var(--fg-muted); }
  .band.full { color: var(--good, var(--accent)); }

  .chev { color: var(--fg-faint); font-size: 0.7rem; flex: none; }

  .detail {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    padding: 0 0.7rem 0.6rem;
    font-size: 0.8rem;
  }

  .what { margin: 0; color: var(--fg-muted); }
  .target { color: var(--fg-faint); }
  .none { margin: 0; color: var(--fg-faint); font-style: italic; }

  .mods {
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
  }

  .mods li {
    display: flex;
    align-items: baseline;
    gap: 0.45rem;
    flex-wrap: wrap;
  }

  .value {
    min-inline-size: 1.6rem;
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-weight: 700;
    color: var(--fg-muted);
  }
  li.helps .value { color: var(--good, var(--accent)); }
  li.hurts .value { color: var(--bad); }

  .source,
  .inverted {
    font-size: 0.72rem;
    color: var(--fg-faint);
  }
  .inverted {
    padding-inline: 0.35rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    cursor: help;
  }

  .sum,
  .bands {
    margin: 0;
    display: flex;
    gap: 0.6rem;
    font-size: 0.75rem;
    color: var(--fg-faint);
  }
  .sum .eq { color: var(--fg-muted); font-weight: 700; }
</style>
