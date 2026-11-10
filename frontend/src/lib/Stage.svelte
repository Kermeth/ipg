<script lang="ts">
  // The stage: everyone present standing above the transcript, as in a visual novel. Each
  // shows the sprite their tracked mood picks; whoever speaks steps forward and the rest dim.
  // Pictures only, nothing written: the user wants no HUD.
  import { fade } from 'svelte/transition';
  import type { CastEntry } from '../../bindings/ipg/internal/app/models';
  import type { Location } from '../../bindings/ipg/internal/store/models';
  import { faceFor } from './expression';
  import { backdropFor, expressionFor, portraitFor, spriteFor, stageFor } from './portraits.svelte';
  import { t } from './i18n/index.svelte';
  import { colourOf } from './colours.svelte';
  import { lightAt } from './light';
  import TitleCard from './TitleCard.svelte';
  import type { SceneStarted } from '../../bindings/ipg/internal/app/models';

  let {
    people,
    moods,
    speakerId = '',
    place = null,
    minute = null,
    card = null,
    ondismiss,
    onaddress,
  }: {
    people: CastEntry[];
    moods: Map<string, { mood?: string } | undefined>;
    speakerId?: string;
    // Where the scene is: its backdrop is drawn behind everyone.
    place?: Location | null;
    // The story clock's minute of the day: the stage takes the light of the hour. null: none.
    minute?: number | null;
    // A new scene's title card, shown over the stage (or on its own while the stage is hidden).
    card?: SceneStarted | null;
    ondismiss?: () => void;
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

  // Close framing crops a figure at the thighs, as visual novels do: bigger, and no feet
  // floating over a backdrop. Full shows them head to toe.
  const FRAMING_KEY = 'ipg.stage.framing';
  let full = $state(stored(FRAMING_KEY) === 'full');
  function toggleFraming() {
    full = !full;
    store(FRAMING_KEY, full ? 'full' : 'close');
  }

  /** Shows or hides the stage (also the chat's Alt+S). */
  export function toggle() {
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

  // The place's backdrop; the last one stays up while a new one loads (after travel).
  let lastBackdrop = $state('');
  const backdrop = $derived.by(() => {
    const src = place?.hasBackdrop ? backdropFor(place.id, place.backdropVersion) : '';
    return src || (place?.hasBackdrop ? lastBackdrop : '');
  });
  $effect(() => {
    if (backdrop) lastBackdrop = backdrop;
  });

  const light = $derived(minute === null ? null : lightAt(minute, place?.indoors ?? false));

  const speaking = $derived(people.some((c) => c.id === speakerId) ? speakerId : '');
</script>

{#snippet titleCard()}
  {#if card}
    {#key card.sceneId}
      <TitleCard {card} ondismiss={() => ondismiss?.()} />
    {/key}
  {/if}
{/snippet}

{#if !(people.length > 0 || place?.hasBackdrop) || collapsed}
  <!-- No stage to lay the card over: it shows on a strip of its own while it lasts. -->
  {#if card}
    <div class="solo">{@render titleCard()}</div>
  {/if}
{/if}
{#if people.length > 0 || place?.hasBackdrop}
  {#if collapsed}
    <div class="bar">
      <button class="btn small ghost" onclick={toggle}>{t('stage.show')}</button>
    </div>
  {:else}
    <section class="stage" class:scenic={!!backdrop} class:full
      style="--stage-h: {height}px"
      style:--light-tint={light?.tint ?? '#ffffff'}
      style:--light-alpha={light?.alpha ?? 0}
      style:--light-dim={light?.dim ?? 1}
      style:--light-figures={light?.figures ?? 1}
      aria-label={t('stage.label')}>
      {#if backdrop}
        {#key backdrop}
          <img class="backdrop" src={backdrop} alt="" transition:fade={{ duration: 600 }} />
        {/key}
      {/if}
      <div class="light" aria-hidden="true"></div>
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
            <span class="name">{c.name}</span>
          </button>
        {/each}
      </div>
      <div class="tools">
        <button class="icon-btn" onclick={toggleFraming} title={full ? t('stage.close') : t('stage.full')}
          aria-label={full ? t('stage.close') : t('stage.full')}>{full ? '⤡' : '⤢'}</button>
        <button class="icon-btn" onclick={toggle} title={t('stage.hide')} aria-label={t('stage.hide')}>×</button>
      </div>
      {@render titleCard()}
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div class="grip" onpointerdown={startResize} title={t('stage.resize')}></div>
    </section>
  {/if}
{/if}

<style>
  .solo {
    position: relative;
    flex: none;
    block-size: 8.5rem;
    border-radius: 14px;
    overflow: hidden;
    border: 1px solid var(--border);
  }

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

  /* The place behind everyone, pushed back as visual novels do: dimmed, a little blurred
     (scaled up so the blur has no soft edge), with darkened edges and a darker foot so the
     figures stand out. The three knobs are here. */
  .stage {
    --backdrop-dim: 0.68;
    --backdrop-blur: 1.5px;
    --backdrop-saturate: 0.85;
  }

  .backdrop {
    position: absolute;
    inset: 0;
    inline-size: 100%;
    block-size: 100%;
    max-inline-size: none;
    object-fit: cover;
    object-position: center 60%;
    filter: brightness(calc(var(--backdrop-dim) * var(--light-dim))) saturate(var(--backdrop-saturate))
      blur(var(--backdrop-blur));
    transform: scale(1.04);
    transition: filter 2s ease;
  }

  /* The light of the hour: a tint laid over the scene (dawn rose, dusk amber, night blue), and
     a fainter one over the people, who are also dimmed less, so they stay readable. */
  .light {
    position: absolute;
    inset: 0;
    background: var(--light-tint);
    opacity: var(--light-alpha);
    mix-blend-mode: multiply;
    pointer-events: none;
    transition:
      background-color 2s ease,
      opacity 2s ease;
  }

  .floor {
    filter: brightness(var(--light-figures));
    transition: filter 2s ease;
  }

  .floor::after {
    content: '';
    position: absolute;
    inset: 0;
    background: var(--light-tint);
    opacity: calc(var(--light-alpha) * 0.35);
    mix-blend-mode: multiply;
    pointer-events: none;
    transition:
      background-color 2s ease,
      opacity 2s ease;
  }

  .scenic::after {
    content: '';
    position: absolute;
    inset: 0;
    background:
      radial-gradient(ellipse at 50% 45%, transparent 55%, rgb(0 0 0 / 0.45)),
      linear-gradient(to bottom, transparent 60%, rgb(0 0 0 / 0.4));
    pointer-events: none;
  }

  /* Everyone spread over the positions of a visual novel: one in the middle, two at the
     thirds, three at left, centre and right. */
  .floor {
    position: relative;
    z-index: 1;
    block-size: 100%;
    display: flex;
    justify-content: space-evenly;
    align-items: flex-end;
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

  /* Old and new pictures share one cell, so a changed face crossfades in place. The one row
     is sized by the stage, not by the picture, so the picture takes the row's height and its
     width follows. */
  .pic {
    position: relative;
    display: grid;
    grid-template-rows: minmax(0, 1fr);
    grid-template-columns: minmax(0, auto);
    block-size: 100%;
    min-block-size: 0;
    align-items: start;
    justify-items: center;
    transition: filter 0.3s ease;
  }

  .pic > :global(*) {
    grid-area: 1 / 1;
  }

  img {
    display: block;
    object-fit: contain;
  }

  /* Close: the sprite is drawn half as tall again as the stage, from just under its top, and
     the stage's edge crops it at the thighs. */
  .pic:not(.framed) img {
    block-size: 150%;
    inline-size: auto;
    max-inline-size: none;
    margin-block-start: 3%;
    filter: drop-shadow(0 6px 10px rgb(0 0 0 / 0.35));
  }

  /* Full: head to toe, standing on the stage's foot above the name. */
  .full .pic:not(.framed) {
    block-size: calc(100% - 2.2rem);
    align-items: end;
  }

  .full .pic:not(.framed) img {
    block-size: 100%;
    max-inline-size: 100%;
    margin-block-start: 0;
    object-position: bottom;
  }

  /* A main picture with its own background, faded into the scene at the edges rather than
     pasted on it as a card. */
  .framed {
    block-size: 100%;
    align-items: end;
  }

  .framed img {
    block-size: 100%;
    inline-size: auto;
    max-inline-size: 100%;
    -webkit-mask-image: radial-gradient(ellipse 50% 50% at 50% 50%, #000 55%, transparent 100%);
    mask-image: radial-gradient(ellipse 50% 50% at 50% 50%, #000 55%, transparent 100%);
  }

  /* Whoever speaks is lit by their own colour. */
  .who.speaking .pic {
    filter: drop-shadow(0 0 14px color-mix(in srgb, var(--who) 60%, transparent));
  }

  .blank {
    display: grid;
    place-items: center;
    aspect-ratio: 3 / 4;
    block-size: 60%;
    align-self: center;
    border-radius: 12px;
    border: 1px dashed var(--border);
    font-size: 2rem;
    color: var(--fg-faint);
  }

  /* The name on a small dark pill in their colour, readable over any backdrop. */
  .name {
    position: absolute;
    inset-block-end: 0.55rem;
    inset-inline-start: 50%;
    transform: translateX(-50%);
    padding: 0.1rem 0.6rem;
    border-radius: 999px;
    border: 1px solid color-mix(in srgb, var(--who) 55%, transparent);
    background: rgb(0 0 0 / 0.6);
    color: var(--who);
    font-size: 0.8rem;
    white-space: nowrap;
  }

  .speaking .name {
    font-weight: 600;
    background: rgb(0 0 0 / 0.75);
    border-color: var(--who);
  }

  .tools {
    position: absolute;
    z-index: 2;
    inset-block-start: 0.4rem;
    inset-inline-end: 0.4rem;
    display: flex;
    gap: 0.1rem;
    opacity: 0.5;
  }

  .tools:hover,
  .tools:focus-within {
    opacity: 1;
  }

  .scenic .tools .icon-btn {
    background: rgb(0 0 0 / 0.45);
  }

  .grip {
    position: absolute;
    z-index: 2;
    inset-inline: 0;
    inset-block-end: 0;
    block-size: 8px;
    cursor: ns-resize;
  }

  .grip:hover {
    background: color-mix(in srgb, var(--accent) 35%, transparent);
  }

  @media (prefers-reduced-motion: reduce) {
    .who,
    .pic {
      transition: none;
    }
  }
</style>
