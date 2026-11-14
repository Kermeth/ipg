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
  import Avatar from './Avatar.svelte';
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
    side = false,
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
    // A column beside the story (wide windows) rather than a band above it: full height, no
    // drag to resize.
    side?: boolean;
  } = $props();

  // Size and collapse are this viewer's preference, kept in the browser when it can be.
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
  // The height is kept as a share of the window, so a size picked maximised still fits a small
  // window. Until it is dragged, it follows the window: about a quarter, within reason.
  const SHARE_KEY = 'ipg.stage.share';
  const MIN_H = 140;
  let viewport = $state(window.innerHeight);
  let share = $state(Number(stored(SHARE_KEY)) || 0);
  function clampHeight(h: number): number {
    return Math.round(Math.min(Math.max(h, MIN_H), Math.max(MIN_H, viewport * 0.6)));
  }
  const height = $derived(share > 0 ? clampHeight(share * viewport) : clampHeight(Math.min(viewport * 0.28, 420)));
  // A short window starts with the stage folded to a strip of faces, so the story keeps the room.
  let collapsed = $state(stored(COLLAPSED_KEY) === null ? window.innerHeight < 760 : stored(COLLAPSED_KEY) === '1');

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
      share = clampHeight(h0 + ev.clientY - y0) / viewport;
    };
    const up = () => {
      handle.removeEventListener('pointermove', move);
      handle.removeEventListener('pointerup', up);
      store(SHARE_KEY, share.toFixed(4));
    };
    handle.addEventListener('pointermove', move);
    handle.addEventListener('pointerup', up);
  }

  // The handle also takes the arrow keys.
  function resizeKey(e: KeyboardEvent) {
    const step = e.key === 'ArrowUp' ? -24 : e.key === 'ArrowDown' ? 24 : 0;
    if (!step) return;
    e.preventDefault();
    share = clampHeight(height + step) / viewport;
    store(SHARE_KEY, share.toFixed(4));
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

<svelte:window bind:innerHeight={viewport} />

{#if people.length > 0 || place?.hasBackdrop || card}
<div class="slot" class:side class:folded={collapsed}>
{#if !(people.length > 0 || place?.hasBackdrop) || collapsed}
  <!-- No stage to lay the card over: it shows on a strip of its own while it lasts. -->
  {#if card}
    <div class="solo">{@render titleCard()}</div>
  {/if}
{/if}
{#if people.length > 0 || place?.hasBackdrop}
  {#if collapsed}
    <!-- Folded: the faces stay, to see who is here and to address them. -->
    <div class="bar">
      <div class="faces">
        {#each people as c (c.id)}
          <span class="face" class:speaking={speaking === c.id} style:--who={colourOf(c) || 'var(--accent)'}>
            <Avatar characterId={c.id} version={c.portraitVersion} name={c.name} size="sm"
              expressions={c.expressions} mood={moods.get(c.id)?.mood ?? ''}
              onclick={() => onaddress?.(c.id)} />
          </span>
        {/each}
      </div>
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
                <!-- No picture yet: a figure in their colour, not a box that looks broken. -->
                <svg class="blank" viewBox="0 0 60 100" aria-hidden="true">
                  <circle cx="30" cy="22" r="13" />
                  <path d="M6 100 C6 64 14 44 30 44 C46 44 54 64 54 100 Z" />
                </svg>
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
      {#if !side}
        <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
        <div class="grip" role="separator" aria-orientation="horizontal" aria-label={t('stage.resize')}
          aria-valuenow={height} tabindex="0"
          onpointerdown={startResize} onkeydown={resizeKey} title={t('stage.resize')}><span></span></div>
      {/if}
    </section>
  {/if}
{/if}
</div>
{/if}

<style>
  /* Above the story the slot adds nothing; beside it, it is the stage's column. */
  .slot {
    display: contents;
  }

  .slot.side {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    inline-size: clamp(18rem, 28%, 34rem);
    min-block-size: 0;
  }

  .slot.side.folded {
    inline-size: auto;
  }

  .side .stage {
    flex: 1;
    block-size: auto;
  }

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
    align-items: center;
    gap: 0.5rem;
    padding: 0.25rem 0.4rem;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--bg-raised);
  }

  .faces {
    flex: 1;
    display: flex;
    gap: 0.35rem;
    min-inline-size: 0;
    overflow: hidden;
  }

  .side .bar {
    flex-direction: column;
  }

  .side .faces {
    flex-direction: column;
    flex: none;
  }

  .face {
    border-radius: 50%;
    outline: 2px solid transparent;
    outline-offset: 1px;
  }

  .face.speaking {
    outline-color: var(--who);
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
    display: block;
    block-size: 82%;
    align-self: end;
    aspect-ratio: 3 / 5;
    max-block-size: 22rem;
    fill: color-mix(in srgb, var(--who) 30%, var(--bg-raised));
    opacity: 0.85;
  }

  /* The name on a small dark pill in their colour, readable over any backdrop. */
  .name {
    position: absolute;
    inset-block-end: 0.9rem;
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

  /* The drag handle: a short bar at the foot, brighter under the pointer or the keyboard. */
  .grip {
    position: absolute;
    z-index: 2;
    inset-inline: 0;
    inset-block-end: 0;
    block-size: 12px;
    display: grid;
    place-items: center;
    cursor: ns-resize;
  }

  .grip span {
    inline-size: 2.5rem;
    block-size: 4px;
    border-radius: 999px;
    background: color-mix(in srgb, var(--fg) 35%, transparent);
    transition:
      background-color 0.15s,
      inline-size 0.15s;
  }

  .grip:hover span,
  .grip:focus-visible span {
    inline-size: 4rem;
    background: var(--accent);
  }

  .grip:focus-visible {
    outline: none;
  }

  @media (prefers-reduced-motion: reduce) {
    .who,
    .pic {
      transition: none;
    }
  }
</style>
