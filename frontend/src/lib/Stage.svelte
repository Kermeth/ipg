<script lang="ts">
  // The stage: everyone present standing above the transcript, as in a visual novel. Each
  // shows the sprite their tracked mood picks; whoever speaks steps forward and the rest dim.
  // Pictures only, nothing written: the user wants no HUD.
  import { fade } from 'svelte/transition';
  import type { CastEntry } from '../../bindings/ipg/internal/app/models';
  import { faceFor } from './expression';
  import { expressionFor, portraitFor, spriteFor, stageFor } from './portraits.svelte';
  import { t } from './i18n/index.svelte';
  import { colourOf } from './colours.svelte';

  let {
    people,
    moods,
    speakerId = '',
    onaddress,
  }: {
    people: CastEntry[];
    moods: Map<string, { mood?: string } | undefined>;
    speakerId?: string;
    onaddress?: (id: string) => void;
  } = $props();

  // Size and collapse are this viewer's preference, kept in the browser when it can be.
  const HEIGHT_KEY = 'ipg.stage.height';
  const COLLAPSED_KEY = 'ipg.stage.collapsed';
  function stored(key: string): string | null {
    try {
      return localStorage.getItem(key);
    } catch {
      return null;
    }
  }
  function store(key: string, value: string) {
    try {
      localStorage.setItem(key, value);
    } catch {
      // Not kept: it still works for this session.
    }
  }
  let height = $state(Number(stored(HEIGHT_KEY)) || 300);
  let collapsed = $state(stored(COLLAPSED_KEY) === null ? window.innerWidth < 900 : stored(COLLAPSED_KEY) === '1');

  function toggle() {
    collapsed = !collapsed;
    store(COLLAPSED_KEY, collapsed ? '1' : '0');
  }

  // Dragging the bottom edge resizes the stage, within reason.
  function startResize(e: PointerEvent) {
    const handle = e.currentTarget as HTMLElement;
    handle.setPointerCapture(e.pointerId);
    const y0 = e.clientY;
    const h0 = height;
    const move = (ev: PointerEvent) => {
      height = Math.round(Math.min(Math.max(h0 + ev.clientY - y0, 140), window.innerHeight * 0.6));
    };
    const up = () => {
      handle.removeEventListener('pointermove', move);
      handle.removeEventListener('pointerup', up);
      store(HEIGHT_KEY, String(height));
    };
    handle.addEventListener('pointermove', move);
    handle.addEventListener('pointerup', up);
  }

  type Shown = { src: string; sprite: boolean };

  // What each person would show now: the sprite their mood picks, else their neutral sprite,
  // else the face their mood picks among expressions kept only as a crop (framed, so the mood
  // still shows), else their main picture (framed), else their avatar portrait (framed).
  // '' while loading.
  function wanted(c: CastEntry): Shown {
    const mood = moods.get(c.id)?.mood ?? '';
    const all = c.expressions ?? [];
    const sprites = all.filter((e) => e.sprite);
    const label = faceFor(mood, sprites.map((e) => e.label)) ||
      (sprites.some((e) => e.label === 'neutral') ? 'neutral' : '');
    const e = sprites.find((x) => x.label === label);
    if (e) return { src: spriteFor(c.id, e.label, e.version), sprite: true };
    const crop = all.find((x) => x.label === faceFor(mood, all.map((y) => y.label)));
    if (crop) return { src: expressionFor(c.id, crop.label, crop.version), sprite: false };
    if (c.hasStageImage) return { src: stageFor(c.id, c.portraitVersion), sprite: false };
    return { src: c.hasPortrait ? portraitFor(c.id, c.portraitVersion) : '', sprite: false };
  }

  // The last picture each person showed, so a new one loading never flashes another in between.
  let last = $state<Record<string, Shown>>({});
  const shown = $derived(
    people.map((c) => {
      const w = wanted(c);
      return { c, view: w.src ? w : last[c.id] ?? w };
    }),
  );
  $effect(() => {
    for (const { c, view } of shown) {
      if (view.src && last[c.id]?.src !== view.src) last[c.id] = view;
    }
  });

  const speaking = $derived(people.some((c) => c.id === speakerId) ? speakerId : '');
</script>

{#if people.length > 0}
  {#if collapsed}
    <div class="bar">
      <button class="btn small ghost" onclick={toggle}>{t('stage.show')}</button>
    </div>
  {:else}
    <section class="stage" style="--stage-h: {height}px" aria-label={t('stage.label')}>
      <div class="floor">
        {#each shown as { c, view } (c.id)}
          <button
            class="who"
            class:speaking={speaking === c.id}
            class:dim={speaking !== '' && speaking !== c.id}
            onclick={() => onaddress?.(c.id)}
            title={c.name}
            style:--who={colourOf(c) || 'var(--accent)'}
            transition:fade={{ duration: 300 }}
          >
            <span class="pic" class:framed={!view.sprite}>
              {#if view.src}
                {#key view.src}
                  <img src={view.src} alt={c.name} transition:fade={{ duration: 350 }} />
                {/key}
              {:else}
                <span class="blank">{c.name.slice(0, 1)}</span>
              {/if}
            </span>
            <span class="name" style:color={colourOf(c) || undefined}>{c.name}</span>
          </button>
        {/each}
      </div>
      <button class="icon-btn hide" onclick={toggle} title={t('stage.hide')} aria-label={t('stage.hide')}>×</button>
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div class="grip" onpointerdown={startResize} title={t('stage.resize')}></div>
    </section>
  {/if}
{/if}

<style>
  .bar {
    display: flex;
    justify-content: flex-end;
  }

  .stage {
    position: relative;
    flex: none;
    block-size: var(--stage-h);
    border-radius: 14px;
    overflow: hidden;
    border: 1px solid var(--border);
    /* A plain ground until places have backdrops of their own. */
    background:
      radial-gradient(ellipse at 50% 120%, color-mix(in srgb, var(--accent) 22%, transparent), transparent 60%),
      linear-gradient(to bottom, color-mix(in srgb, var(--fg) 4%, var(--bg)), var(--bg-raised));
  }

  .floor {
    block-size: 100%;
    display: flex;
    justify-content: center;
    align-items: flex-end;
    gap: 1rem;
    padding-inline: 1rem;
  }

  .who {
    position: relative;
    block-size: 100%;
    flex: 0 1 auto;
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: flex-end;
    padding: 0;
    border: none;
    background: none;
    cursor: pointer;
    transition:
      filter 0.3s ease,
      opacity 0.3s ease,
      transform 0.3s ease;
    transform-origin: bottom center;
  }

  .who.dim {
    filter: brightness(0.6) saturate(0.7);
    opacity: 0.85;
  }

  .who.speaking {
    transform: scale(1.04);
    z-index: 1;
  }

  /* Old and new pictures share one cell, so a changed face crossfades in place. */
  /* The one row is sized by the stage, not by the picture, so a tall sprite shrinks to fit
     rather than overflowing: the picture takes the row's height and its width follows. */
  .pic {
    position: relative;
    display: grid;
    grid-template-rows: minmax(0, 1fr);
    grid-template-columns: minmax(0, auto);
    block-size: calc(100% - 1.6rem);
    min-block-size: 0;
    align-items: end;
    justify-items: center;
  }

  .pic > :global(*) {
    grid-area: 1 / 1;
  }

  img {
    block-size: 100%;
    inline-size: auto;
    max-inline-size: 100%;
    object-fit: contain;
    object-position: bottom;
    display: block;
  }

  .pic:not(.framed) img {
    filter: drop-shadow(0 6px 10px rgb(0 0 0 / 0.35));
  }

  .framed {
    block-size: calc(85% - 1.6rem);
    align-self: center;
    margin-block-end: auto;
    margin-block-start: auto;
  }

  .framed img {
    border-radius: 12px;
    border: 1px solid var(--border);
    box-shadow: 0 8px 24px rgb(0 0 0 / 0.35);
  }

  .blank {
    display: grid;
    place-items: center;
    aspect-ratio: 3 / 4;
    block-size: 60%;
    border-radius: 12px;
    border: 1px dashed var(--border);
    font-size: 2rem;
    color: var(--fg-faint);
  }

  .name {
    block-size: 1.6rem;
    font-size: 0.8rem;
    color: var(--fg-muted);
    white-space: nowrap;
  }

  .speaking .name {
    font-weight: 600;
  }

  /* The one speaking stands in a pool of their own colour. */
  .who::before {
    content: '';
    position: absolute;
    inset-inline: 10%;
    inset-block-end: 1rem;
    block-size: 2.2rem;
    border-radius: 50%;
    background: radial-gradient(closest-side, color-mix(in srgb, var(--who) 55%, transparent), transparent);
    opacity: 0;
    transition: opacity 0.3s ease;
    pointer-events: none;
  }

  .who.speaking::before {
    opacity: 1;
  }

  .hide {
    position: absolute;
    inset-block-start: 0.4rem;
    inset-inline-end: 0.4rem;
    opacity: 0.5;
  }

  .hide:hover,
  .hide:focus-visible {
    opacity: 1;
  }

  .grip {
    position: absolute;
    inset-inline: 0;
    inset-block-end: 0;
    block-size: 8px;
    cursor: ns-resize;
  }

  .grip:hover {
    background: color-mix(in srgb, var(--accent) 35%, transparent);
  }

  @media (prefers-reduced-motion: reduce) {
    .who {
      transition: none;
    }
  }
</style>
