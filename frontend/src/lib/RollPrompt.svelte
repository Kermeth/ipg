<script lang="ts">
  import type { PendingView } from '../../bindings/ipg/internal/app/models';
  import { t } from './i18n/index.svelte';

  // The question a check asks before it is answered. Roll.svelte with the dice taken out and a
  // decision put in — deliberately the same markup for the modifier list, because the whole
  // promise of this panel is that these are the numbers the roll will use, and two components
  // rendering a modifier two ways is two chances for it to stop being true.
  //
  // The dice are already decided: they come from (seed, at_turn) and at_turn was written down
  // when the question was asked. Nothing here can change the outcome, and the copy says so
  // rather than letting the button imply otherwise. What is on offer is whether to go through
  // with it, knowing what it is up against.
  let {
    pending,
    busy = false,
    onroll,
    onwithdraw,
  }: {
    pending: PendingView;
    busy?: boolean;
    onroll: () => void;
    onwithdraw: () => void;
  } = $props();

  const mods = $derived(pending.modifiers ?? []);

  // Sources are a closed vocabulary in internal/rules; anything unrecognised falls back to the
  // raw slug rather than to an empty label, because a modifier with no explanation is worse
  // than one explained in English. Roll.svelte's rule, and its reason.
  function sourceOf(source: string): string {
    const key = `roll.from.${source}`;
    const label = t(key);
    return label === key ? source : label;
  }

  function signed(n: number): string {
    return n > 0 ? `+${n}` : `${n}`;
  }
</script>

<section class="prompt" aria-live="polite">
  <header>
    <span class="title">{t('prompt.title')}</span>
    <span class="what">
      {t(`actionKind.${pending.kind}`)}
      <span class="against">
        {t('prompt.against')}
        {pending.targetName || t('prompt.noTarget')}
      </span>
    </span>
  </header>

  {#if pending.actorName}
    <!-- Only when it is not the player. The referee can name somebody else as the one
         attempting it — a healer asked to close a wound — and then the dice are theirs. -->
    <p class="actor">{pending.actorName}</p>
  {/if}

  {#if mods.length === 0}
    <p class="none">{t('prompt.noModifiers')}</p>
  {:else}
    <ul class="mods">
      {#each mods as m, i (i)}
        <li class:helps={m.value > 0} class:hurts={m.value < 0}>
          <span class="value">{signed(m.value)}</span>
          <span class="label">{m.label || m.slug}</span>
          <span class="source">{sourceOf(m.source)}</span>
          {#if m.source === 'target-tag'}
            <!-- Read from the actor's side, so the sign on screen is already flipped from the
                 polarity on the tag. Said out loud here for the same reason it is said in the
                 roll box: a player looking at "+1 wounded" on the person they are hitting will
                 otherwise read it as the wound helping them. -->
            <span class="inverted" title={t('roll.invertedHint')}>{t('roll.inverted')}</span>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}

  <p class="sum">
    <span class="net">{t('prompt.net')} {signed(pending.net)}</span>
    <span class="bands">
      {t('prompt.needFor', { partial: pending.partialFrom, full: pending.fullFrom })}
    </span>
  </p>

  <div class="actions">
    <button class="roll" onclick={onroll} disabled={busy}>{t('prompt.rollIt')}</button>
    <button class="withdraw" onclick={onwithdraw} disabled={busy}>
      {t('prompt.withdraw')}
    </button>
  </div>
  <p class="hint">{t('prompt.withdrawHint')}</p>
  <p class="settled">{t('prompt.settled')}</p>
</section>

<style>
  .prompt {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    margin-block: 0.6rem;
    padding: 0.7rem 0.85rem;
    border: 1px solid color-mix(in srgb, var(--accent) 60%, var(--border));
    border-radius: 10px;
    background: var(--bg-input);
  }

  header {
    display: flex;
    align-items: baseline;
    gap: 0.5rem;
    flex-wrap: wrap;
  }

  .title {
    font-size: 0.68rem;
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--accent);
  }

  .what {
    font-size: 0.85rem;
    color: var(--fg);
  }
  .against { color: var(--fg-faint); }

  .actor {
    margin: 0;
    font-size: 0.8rem;
    color: var(--fg-muted);
  }

  .none {
    margin: 0;
    font-size: 0.8rem;
    color: var(--fg-faint);
    font-style: italic;
  }

  .mods {
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    font-size: 0.8rem;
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

  .sum {
    margin: 0;
    display: flex;
    gap: 0.7rem;
    flex-wrap: wrap;
    font-size: 0.78rem;
    color: var(--fg-faint);
  }
  .net {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-weight: 700;
    color: var(--fg-muted);
  }

  .actions {
    display: flex;
    gap: 0.5rem;
    flex-wrap: wrap;
  }

  .actions button {
    padding: 0.4rem 1.1rem;
    border-radius: 8px;
    border: 1px solid var(--border);
    font: inherit;
    font-size: 0.85rem;
    cursor: pointer;
  }
  .actions button:disabled {
    opacity: 0.55;
    cursor: default;
  }

  .roll {
    border-color: transparent;
    background: var(--accent);
    color: var(--bg);
    font-weight: 700;
  }
  .withdraw {
    background: none;
    color: var(--fg-muted);
  }

  .hint,
  .settled {
    margin: 0;
    font-size: 0.72rem;
    color: var(--fg-faint);
  }
  .settled { font-style: italic; }
</style>
