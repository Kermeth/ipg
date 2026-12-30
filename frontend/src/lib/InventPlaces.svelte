<script lang="ts">
  // Places the model makes from the user's idea: one place, or a small map of rooms. All of it
  // is read and changed here first; nothing is on the map until it is added.
  import { untrack } from 'svelte';
  import { ask } from './asking.svelte';
  import { ChatService } from '../../bindings/ipg/internal/app';
  import type { Invented, InventedAdded } from '../../bindings/ipg/internal/app/models';
  import type { Location } from '../../bindings/ipg/internal/store/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import { takenNames, waysIn } from './mapview';

  let { worldId, parent, fill, places, near, dirty = $bindable(), onadded, onclose }: {
    worldId: string;
    /** The place whose map they go on, or the one to fill; none is the world's own map. */
    parent: Location | null;
    fill: boolean;
    /** What that map holds now. */
    places: Location[];
    /** The place on it offered a way to the new one. */
    near: string;
    dirty: boolean;
    onadded: (r: InventedAdded) => void;
    onclose: () => void;
  } = $props();

  const SIZES = ['one', 'small', 'medium', 'large'];
  let idea = $state('');
  let size = $state(untrack(() => (fill ? 'small' : 'one')));
  let made = $state<Invented | null>(null);
  let working = $state(false);
  let adding = $state(false);
  let errorCode = $state('');

  $effect(() => {
    dirty = made !== null;
  });
  $effect(() => () => {
    dirty = false;
  });

  const rooms = $derived(made?.rooms ?? []);
  const kept = $derived(rooms.filter((r) => !r.skip));
  const leads = $derived(waysIn(rooms));
  // Names that cannot be told from another on the same map.
  const badRooms = $derived(takenNames(rooms.map((r) => (r.skip ? null : r.name)), fill ? places.map((p) => p.name) : []));
  const badName = $derived(!fill && made !== null && takenNames([made.name], places.map((p) => p.name)).has(0));
  const canAdd = $derived(!!made && !badName && badRooms.size === 0 && (!fill || kept.length > 0));

  const frame = $derived.by(() => {
    const xs = rooms.map((r) => r.x);
    const ys = rooms.map((r) => r.y);
    const [x, y] = [Math.min(...xs) - 90, Math.min(...ys) - 40];
    return `${x} ${y} ${Math.max(...xs) + 90 - x} ${Math.max(...ys) + 50 - y}`;
  });

  async function invent() {
    working = true;
    errorCode = '';
    try {
      const got = await ChatService.InventPlaces(worldId, { parentId: parent?.id ?? '', fill, idea, size });
      made = { ...got, rooms: got.rooms ?? [], nearId: fill ? '' : near };
    } catch (e) {
      const code = codeOf(e);
      if (code !== 'ERR_LLM_ABORTED') errorCode = code;
    } finally {
      working = false;
    }
  }

  async function add() {
    if (!made || !canAdd) return;
    adding = true;
    errorCode = '';
    try {
      const r = await ChatService.AddInventedPlaces(worldId, { ...made, nearMinutes: Math.max(0, Math.round(made.nearMinutes || 0)) });
      dirty = false;
      onadded(r);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      adding = false;
    }
  }

  async function close() {
    if (working || adding) return;
    if (made && !(await ask(t('invent.discard'), { ok: t('confirm.discard'), danger: true }))) return;
    onclose();
  }

  const title = $derived(fill ? t('invent.titleFill', { name: parent?.name ?? '' }) : parent ? t('invent.titleIn', { name: parent.name }) : t('invent.title'));
</script>

<div class="overlay" role="presentation">
  <div class="sheet" role="dialog" aria-modal="true" aria-label={title} tabindex="-1"
    onkeydown={(e) => {
      if (e.key === 'Escape') void close();
    }}>
    <header>
      <strong>{title}</strong>
      <span class="grow"></span>
      {#if !working}<button class="icon-btn" onclick={close} aria-label={t('chat.cancel')}>×</button>{/if}
    </header>
    {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}

    <!-- svelte-ignore a11y_autofocus -->
    <textarea class="input" rows="2" bind:value={idea} disabled={working} autofocus aria-label={t('invent.idea')}
      placeholder={fill ? t('invent.ideaFill') : t('invent.ideaHint')}></textarea>
    <div class="row">
      <select class="input size" bind:value={size} disabled={working} aria-label={t('invent.size')}>
        {#each SIZES as s (s)}
          {#if !(fill && s === 'one')}<option value={s}>{t(`invent.size.${s}`)}</option>{/if}
        {/each}
      </select>
      {#if working}
        <span class="hint" role="status">{t('invent.working')}</span>
        <button class="btn small danger" onclick={() => ChatService.Abort()}>{t('chat.stop')}</button>
      {:else}
        <button class="btn small" class:ghost={!!made} disabled={adding || (!fill && !idea.trim())} onclick={invent}>
          {made ? t('invent.again') : t('invent.make')}</button>
      {/if}
    </div>

    {#if made}
      <div class="review" class:stale={working}>
        {#if rooms.length > 1}
          <svg viewBox={frame} aria-hidden="true">
            {#each rooms as r, i (i)}
              {#each leads[i] as f (f)}
                <line x1={rooms[f].x} y1={rooms[f].y} x2={r.x} y2={r.y} />
              {/each}
            {/each}
            {#each rooms as r, i (i)}
              <g class:skip={r.skip} class:first={r === kept[0]} transform="translate({r.x} {r.y})">
                <circle r="16" /><text y="34">{r.name}</text>
              </g>
            {/each}
          </svg>
        {/if}
        {#if !fill}
          <div class="card">
            <input class="input" class:bad={badName} bind:value={made.name} aria-label={t('map.name')} />
            {#if badName}<span class="error">{t('invent.nameTaken')}</span>{/if}
            <textarea class="input" rows="2" bind:value={made.about} aria-label={t('map.description')}></textarea>
            {#if parent || places.length}
              <div class="row">
                <span class="hint">{t('invent.way')}</span>
                <select class="input" bind:value={made.nearId}>
                  <option value="">{parent ? t('map.wayOut', { name: parent.name }) : t('invent.noWay')}</option>
                  {#each places as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
                </select>
                {#if made.nearId}
                  <input class="input mins" type="number" min="0" bind:value={made.nearMinutes} aria-label={t('map.minutes')} />
                  <span class="hint">min</span>
                {/if}
              </div>
            {/if}
          </div>
        {/if}
        {#each rooms as r, i (i)}
          <div class="card" class:off={r.skip}>
            <div class="row">
              <input type="checkbox" checked={!r.skip} onchange={() => (r.skip = !r.skip)} aria-label={t('invent.keep', { name: r.name })} />
              <input class="input grow" class:bad={badRooms.has(i)} bind:value={r.name} disabled={r.skip} aria-label={t('map.name')} />
              <span class="hint from">
                {r === kept[0] ? t('invent.entrance') : leads[i].length ? t('invent.from', { names: leads[i].map((f) => rooms[f].name).join(', ') }) : ''}
              </span>
            </div>
            {#if badRooms.has(i)}<span class="error">{t('invent.nameTaken')}</span>{/if}
            {#if !r.skip}
              <textarea class="input" rows="2" bind:value={r.about} aria-label={t('map.description')}></textarea>
              {#if r.spots?.length}<span class="hint">{r.spots.join(' · ')}</span>{/if}
            {/if}
          </div>
        {/each}
      </div>
      <footer>
        <span class="hint grow">{t('invent.reviewHint')}</span>
        <button class="btn" disabled={!canAdd || working || adding} onclick={add}>{t('invent.add')}</button>
      </footer>
    {/if}
  </div>
</div>

<style>
  .overlay {
    position: fixed;
    inset: 0;
    z-index: 50;
    display: grid;
    place-items: center;
    background: color-mix(in srgb, var(--bg) 60%, transparent);
  }

  .sheet {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    inline-size: min(48rem, 94vw);
    max-block-size: 90vh;
    padding: 0.9rem 1rem;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--bg);
  }

  header,
  footer,
  .row {
    display: flex;
    align-items: center;
    gap: 0.6rem;
  }

  .grow {
    flex: 1;
    min-inline-size: 0;
  }

  .size {
    inline-size: auto;
  }

  .mins {
    inline-size: 4.5rem;
  }

  .review {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    overflow-y: auto;
  }

  .stale,
  .off {
    opacity: 0.55;
  }

  .card {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    padding: 0.5rem 0.6rem;
    border: 1px solid var(--border);
    border-radius: 8px;
  }

  .from {
    max-inline-size: 45%;
  }

  .bad {
    border-color: var(--danger);
  }

  svg {
    flex: none;
    inline-size: 100%;
    block-size: 15rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-raised);
  }

  line {
    stroke: var(--fg-faint);
    stroke-width: 2;
  }

  circle {
    fill: var(--bg);
    stroke: var(--fg-faint);
    stroke-width: 2;
  }

  .first circle {
    stroke: var(--accent);
    stroke-width: 3;
  }

  text {
    fill: var(--fg);
    font-size: 14px;
    text-anchor: middle;
  }

  .skip {
    opacity: 0.25;
  }
</style>
