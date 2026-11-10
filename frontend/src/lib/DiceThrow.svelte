<script lang="ts">
  // The player's 2d6, thrown on screen: they tumble, land on the result Go rolled, show the
  // total and the band, and go. Presentation only; the roll line in the transcript is the record.
  import { onDestroy } from 'svelte';
  import { fade } from 'svelte/transition';
  import type { Result } from '../../bindings/ipg/internal/dice/models';
  import { t } from './i18n/index.svelte';

  let { result, ondone }: { result: Result; ondone: () => void } = $props();

  const TUMBLE_MS = 950;
  const HOLD_MS = 1900;
  const still = typeof window !== 'undefined' && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;

  const face = () => 1 + Math.floor(Math.random() * 6);
  // Each throw is its own component (the chat keys it), so the result never changes under it.
  const rolled = (): [number, number] => [result.dice[0], result.dice[1]];
  let faces = $state<[number, number]>(still ? rolled() : [face(), face()]);
  let landed = $state(still);

  const timers: ReturnType<typeof setTimeout>[] = [];
  let spin: ReturnType<typeof setInterval> | undefined;
  if (!still) {
    spin = setInterval(() => (faces = [face(), face()]), 85);
    timers.push(setTimeout(land, TUMBLE_MS));
  }
  timers.push(setTimeout(() => ondone(), (still ? 0 : TUMBLE_MS) + HOLD_MS));

  function land() {
    clearInterval(spin);
    faces = rolled();
    landed = true;
  }

  onDestroy(() => {
    clearInterval(spin);
    timers.forEach(clearTimeout);
  });

  // Which of the nine cells of a face hold a pip.
  const PIPS: Record<number, number[]> = {
    1: [4],
    2: [0, 8],
    3: [0, 4, 8],
    4: [0, 2, 6, 8],
    5: [0, 2, 4, 6, 8],
    6: [0, 2, 3, 5, 6, 8],
  };

  const mod = $derived(result.modifier > 0 ? ` + ${result.modifier}` : result.modifier < 0 ? ` − ${-result.modifier}` : '');
</script>

<button class="throw {landed ? result.band : ''}" class:landed onclick={ondone} title={t('dice.skipThrow')}
  out:fade={{ duration: still ? 0 : 400 }} aria-live="polite">
  <span class="who">{result.who} — {result.action}</span>
  <span class="dice" aria-hidden="true">
    {#each faces as f, i (i)}
      <span class="die" class:tumbling={!landed} style:--delay="{i * 70}ms">
        {#each Array(9) as _, cell (cell)}
          <span class="cell">{#if PIPS[f]?.includes(cell)}<span class="pip"></span>{/if}</span>
        {/each}
      </span>
    {/each}
  </span>
  {#if landed}
    <span class="sum" in:fade={{ duration: still ? 0 : 250 }}>
      {result.dice[0]} + {result.dice[1]}{mod} = <strong>{result.total}</strong>
      <span class="band">{t(`dice.band.${result.band}`)}</span>
    </span>
  {/if}
</button>

<style>
  .throw {
    position: absolute;
    inset-inline: 0;
    inset-block-start: 30%;
    z-index: 20;
    margin-inline: auto;
    inline-size: max-content;
    max-inline-size: calc(100% - 2rem);
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.6rem;
    padding: 0.9rem 1.4rem 1rem;
    border: 1px solid var(--border);
    border-radius: 14px;
    background: color-mix(in srgb, var(--bg-raised) 92%, transparent);
    box-shadow: 0 12px 40px rgb(0 0 0 / 0.45);
    color: var(--fg);
    font: inherit;
    cursor: pointer;
    transition: border-color 0.3s;
  }

  .throw.hit {
    border-color: var(--ok);
  }

  .throw.partial {
    border-color: color-mix(in srgb, var(--ok) 50%, var(--bad));
  }

  .throw.miss {
    border-color: var(--bad);
  }

  .who {
    font-size: 0.82rem;
    color: var(--fg-muted);
    overflow-wrap: anywhere;
    text-align: center;
  }

  .dice {
    display: flex;
    gap: 1rem;
  }

  .die {
    display: grid;
    grid-template: repeat(3, 1fr) / repeat(3, 1fr);
    inline-size: 3.2rem;
    block-size: 3.2rem;
    padding: 0.4rem;
    border-radius: 0.6rem;
    background: linear-gradient(145deg, #fdfbf6, #e4ded2);
    box-shadow:
      inset 0 -3px 0 rgb(0 0 0 / 0.12),
      0 4px 10px rgb(0 0 0 / 0.35);
  }

  .die.tumbling {
    animation: tumble 0.95s cubic-bezier(0.25, 0.9, 0.35, 1) var(--delay) both;
  }

  .throw.landed .die {
    animation: settle 0.3s ease-out;
  }

  @keyframes tumble {
    0% {
      transform: translate(-5rem, -2.5rem) rotate(-260deg) scale(0.7);
      opacity: 0;
    }
    15% {
      opacity: 1;
    }
    45% {
      transform: translate(-1.2rem, 0.4rem) rotate(-80deg) scale(1);
    }
    65% {
      transform: translate(0.3rem, -0.5rem) rotate(20deg);
    }
    82% {
      transform: translate(0, 0.15rem) rotate(-6deg);
    }
    100% {
      transform: none;
    }
  }

  @keyframes settle {
    0% {
      transform: scale(1.12);
    }
    100% {
      transform: none;
    }
  }

  .cell {
    display: grid;
    place-items: center;
  }

  .pip {
    inline-size: 0.55rem;
    block-size: 0.55rem;
    border-radius: 50%;
    background: radial-gradient(circle at 35% 35%, #4a4038, #1b1612);
  }

  .sum {
    font-size: 0.95rem;
    font-variant-numeric: tabular-nums;
  }

  .sum strong {
    font-size: 1.15rem;
  }

  .band {
    margin-inline-start: 0.4rem;
    font-weight: 600;
  }

  .hit .band {
    color: var(--ok);
  }

  .miss .band {
    color: var(--bad);
  }

  @media (prefers-reduced-motion: reduce) {
    .die.tumbling,
    .throw.landed .die {
      animation: none;
    }
  }
</style>
