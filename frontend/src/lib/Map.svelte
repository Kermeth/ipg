<script lang="ts">
  import { Events } from '@wailsio/runtime';
  import { ChatService, LoreService, MapService } from '../../bindings/ipg/internal/app';
  import type { MapView, CastEntry } from '../../bindings/ipg/internal/app/models';
  import type { Location, Connection } from '../../bindings/ipg/internal/store/models';
  import Avatar from './Avatar.svelte';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import { markUnsaved } from './unsaved.svelte';
  import { shortDuration } from './clock';

  let { worldId, onplay }: { worldId: string; onplay: () => void } = $props();

  // The canvas is a fixed coordinate space scaled to fit; positions are stored in it.
  const W = 1000;
  const H = 640;
  const R = 22;

  let map = $state<MapView | null>(null);
  let selected = $state('');
  let errorCode = $state('');
  // Editing the selected location.
  let name = $state('');
  let description = $state('');
  let linkTo = $state('');
  let linkMinutes = $state(10);
  let placeWho = $state('');
  let svg: SVGSVGElement | undefined = $state();
  // A drag in progress: which location and whether it has moved enough to count.
  let drag: { id: string; moved: boolean; dx: number; dy: number } | null = null;

  const locations = $derived(map?.locations ?? []);
  const connections = $derived(map?.connections ?? []);
  const characters = $derived(map?.characters ?? []);
  const byId = $derived(new Map(locations.map((l) => [l.id, l])));
  const current = $derived(locations.find((l) => l.id === selected));
  const dirty = $derived(!!current && (name !== current.name || description !== current.description));
  const here = $derived(characters.filter((c) => c.locationId === selected));
  const links = $derived(
    connections
      .filter((c) => c.a === selected || c.b === selected)
      .map((c) => ({ conn: c, other: byId.get(c.a === selected ? c.b : c.a) }))
      .filter((l) => l.other),
  );
  const linkable = $derived(
    locations.filter((l) => l.id !== selected && !links.some((x) => x.other?.id === l.id)),
  );
  const placeable = $derived(characters.filter((c) => !c.isPlayer && c.locationId !== selected));
  const offstage = $derived(characters.filter((c) => !c.isPlayer && !c.locationId));

  // True while the lorebooks are being read for places.
  let reading = $state(false);

  $effect(() => {
    const id = worldId;
    void refresh(id);
    const off = Events.On('map.updated', (e: any) => {
      if (e.data?.worldId === id && !drag) void refresh(id);
    });
    return () => off();
  });

  async function readPlaces() {
    reading = true;
    errorCode = '';
    try {
      await LoreService.ReadPlaces(worldId);
      await refresh();
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      reading = false;
    }
  }

  $effect(() => {
    markUnsaved(dirty);
  });

  async function refresh(id = worldId) {
    try {
      map = await MapService.View(id);
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function act(call: () => Promise<MapView>) {
    errorCode = '';
    try {
      map = await call();
    } catch (e) {
      errorCode = codeOf(e);
      await refresh();
    }
  }

  function select(id: string) {
    if (id === selected) return;
    if (dirty && !confirm(t('nav.discard'))) return;
    selected = id;
    const l = locations.find((x) => x.id === id);
    name = l?.name ?? '';
    description = l?.description ?? '';
    linkTo = '';
    placeWho = '';
  }

  async function addPlace() {
    // New places land near the middle, nudged so several in a row do not stack.
    const n = locations.length;
    const x = W / 2 + ((n * 47) % 260) - 130;
    const y = H / 2 + ((n * 83) % 200) - 100;
    const before = new Set(locations.map((l) => l.id));
    await act(() => MapService.CreateLocation(worldId, { name: t('map.newPlace'), description: '', x, y }));
    const made = locations.find((l) => !before.has(l.id));
    if (made) select(made.id);
  }

  async function save() {
    if (!current) return;
    await act(() => MapService.UpdateLocation(worldId, current.id, name, description));
    markUnsaved(false);
  }

  async function remove() {
    if (!current || !confirm(t('map.confirmDelete', { name: current.name }))) return;
    const id = current.id;
    selected = '';
    markUnsaved(false);
    await act(() => MapService.DeleteLocation(worldId, id));
  }

  async function link() {
    if (!current || !linkTo) return;
    await act(() => MapService.Connect(worldId, current.id, linkTo, Math.max(0, Math.round(linkMinutes))));
    linkTo = '';
  }

  async function setMinutes(c: Connection, value: string) {
    const m = parseInt(value, 10);
    if (Number.isNaN(m) || m < 0 || m === c.minutes) return;
    await act(() => MapService.Connect(worldId, c.a, c.b, m));
  }

  async function place(c: CastEntry | undefined, locationId: string) {
    if (!c) return;
    await act(() => MapService.PlaceCharacter(worldId, c.id, locationId));
    placeWho = '';
  }

  async function travelHere() {
    if (!current || !map) return;
    // From the map, everyone present comes along; the chat's travel panel lets you choose.
    const company = characters.filter((c) => c.present).map((c) => c.id);
    try {
      await ChatService.Travel(worldId, current.id, company);
      onplay();
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  // Pointer position in canvas coordinates.
  function point(e: PointerEvent): { x: number; y: number } {
    const ctm = svg?.getScreenCTM();
    if (!svg || !ctm) return { x: 0, y: 0 };
    const p = new DOMPoint(e.clientX, e.clientY).matrixTransform(ctm.inverse());
    return { x: p.x, y: p.y };
  }

  function down(e: PointerEvent, l: Location) {
    e.stopPropagation();
    const p = point(e);
    drag = { id: l.id, moved: false, dx: l.x - p.x, dy: l.y - p.y };
    (e.currentTarget as Element).setPointerCapture(e.pointerId);
  }

  function move(e: PointerEvent) {
    if (!drag || !map) return;
    const p = point(e);
    const l = map.locations?.find((x) => x.id === drag!.id);
    if (!l) return;
    const x = clamp(p.x + drag.dx, R, W - R);
    const y = clamp(p.y + drag.dy, R, H - R - 14);
    if (!drag.moved && Math.hypot(x - l.x, y - l.y) < 3) return;
    drag.moved = true;
    l.x = x;
    l.y = y;
  }

  async function up(l: Location) {
    const d = drag;
    drag = null;
    if (!d) return;
    if (!d.moved) {
      select(l.id);
      return;
    }
    try {
      await MapService.MoveLocation(worldId, l.id, l.x, l.y);
    } catch (e) {
      errorCode = codeOf(e);
      await refresh();
    }
  }

  function clamp(v: number, lo: number, hi: number) {
    return Math.min(hi, Math.max(lo, v));
  }

  function residents(id: string): CastEntry[] {
    return characters.filter((c) => c.locationId === id);
  }
</script>

<div class="map">
  <div class="canvas">
    <div class="toolbar">
      <button class="btn small" onclick={addPlace}>{t('map.addPlace')}</button>
      <span class="hint">{t('map.hint')}</span>
      <span class="grow"></span>
      {#if map && map.places.total > 0}
        <label class="grow-toggle" title={t('map.growHint')}>
          <input type="checkbox" checked={map.grow}
            onchange={(e) => act(() => MapService.SetGrow(worldId, e.currentTarget.checked))} />
          {t('map.grow')}
        </label>
        {#if reading}
          <span class="hint">{t('map.reading')}</span>
          <button class="btn small danger" onclick={() => ChatService.Abort()}>{t('chat.stop')}</button>
        {:else if map.places.read < map.places.total}
          <span class="hint">{t('map.placesProgress', { read: map.places.read, total: map.places.total })}</span>
          <button class="btn small ghost" onclick={readPlaces}>{t('map.readPlaces')}</button>
        {:else if map.places.undrawn > 0}
          <span class="hint">{t('map.placesKnown', { n: map.places.places })}</span>
          <button class="btn small ghost" onclick={readPlaces}>{t('map.drawPlaces', { n: map.places.undrawn })}</button>
        {:else}
          <span class="hint">{t('map.placesKnown', { n: map.places.places })}</span>
        {/if}
      {/if}
      {#if errorCode}<span class="error">{tError(errorCode)}</span>{/if}
    </div>
    <svg bind:this={svg} viewBox="0 0 {W} {H}" role="presentation" onpointermove={move}
      onpointerdown={() => select('')}>
      {#each connections as c (c.a + c.b)}
        {@const a = byId.get(c.a)}
        {@const b = byId.get(c.b)}
        {#if a && b}
          <line x1={a.x} y1={a.y} x2={b.x} y2={b.y} class="way"
            class:active={c.a === selected || c.b === selected} />
          <text x={(a.x + b.x) / 2} y={(a.y + b.y) / 2 - 6} class="mins">{shortDuration(c.minutes)}</text>
        {/if}
      {/each}
      {#each locations as l (l.id)}
        {@const people = residents(l.id)}
        <g class="node" class:selected={l.id === selected} class:here={l.id === map?.hereId}
          transform="translate({l.x} {l.y})" role="button" tabindex="0" aria-label={l.name}
          onpointerdown={(e) => down(e, l)} onpointerup={() => up(l)}
          onkeydown={(e) => e.key === 'Enter' && select(l.id)}>
          <circle r={R} />
          {#if l.id === map?.hereId}<circle r={R + 6} class="ring" />{/if}
          <text y={R + 16} class="name">{l.name}</text>
          {#if people.length}
            <text y="5" class="count">{people.length}</text>
          {/if}
        </g>
      {/each}
    </svg>
    {#if locations.length === 0}
      <p class="empty overlay">{t('map.empty')}</p>
    {/if}
  </div>

  <aside class="panel">
    {#if current}
      <label class="field">
        <span class="label">{t('map.name')}</span>
        <input class="input" bind:value={name} />
      </label>
      <label class="field">
        <span class="label">{t('map.description')}</span>
        <textarea class="input" rows="5" bind:value={description} placeholder={t('map.descriptionHint')}></textarea>
      </label>
      {#if current.loreEntryId}<p class="hint">{t('map.fromLore')}</p>{/if}
      <div class="row">
        <button class="btn small" disabled={!dirty} onclick={save}>{t('map.save')}</button>
        {#if current.id !== map?.hereId}
          <button class="btn small ghost" disabled={dirty} onclick={travelHere}>
            {map?.hereId ? t('map.goHere') : t('map.startHere')}
          </button>
        {:else}
          <span class="hint">{t('map.youAreHere')}</span>
        {/if}
      </div>

      <h3>{t('map.people')}</h3>
      {#each here as c (c.id)}
        <div class="person">
          <Avatar characterId={c.id} version={c.portraitVersion} name={c.name} size="sm" />
          <span class="grow">{c.name}{c.isPlayer ? ` (${t('cast.player')})` : ''}</span>
          {#if !c.isPlayer}
            <button class="icon-btn" onclick={() => place(c, '')} title={t('map.sendOffstage')}>×</button>
          {/if}
        </div>
      {:else}
        <p class="hint">{t('map.nobody')}</p>
      {/each}
      {#if placeable.length}
        <div class="row">
          <select class="input" bind:value={placeWho}>
            <option value="">{t('map.putSomeone')}</option>
            {#each placeable as c (c.id)}
              <option value={c.id}>{c.name}{c.locationName ? ` — ${c.locationName}` : ''}</option>
            {/each}
          </select>
          <button class="btn small ghost" disabled={!placeWho}
            onclick={() => place(placeable.find((c) => c.id === placeWho), selected)}>{t('map.put')}</button>
        </div>
      {/if}

      <h3>{t('map.ways')}</h3>
      {#each links as l (l.conn.a + l.conn.b)}
        <div class="way-row">
          <button class="link grow" onclick={() => select(l.other!.id)}>{l.other!.name}</button>
          <input class="input mins-in" type="number" min="0" value={l.conn.minutes}
            onchange={(e) => setMinutes(l.conn, (e.currentTarget as HTMLInputElement).value)} />
          <span class="hint">min</span>
          <button class="icon-btn" onclick={() => act(() => MapService.Disconnect(worldId, l.conn.a, l.conn.b))}
            title={t('map.disconnect')}>×</button>
        </div>
      {:else}
        <p class="hint">{t('map.noWays')}</p>
      {/each}
      {#if linkable.length}
        <div class="row">
          <select class="input" bind:value={linkTo}>
            <option value="">{t('map.connectTo')}</option>
            {#each linkable as l (l.id)}
              <option value={l.id}>{l.name}</option>
            {/each}
          </select>
          <input class="input mins-in" type="number" min="0" bind:value={linkMinutes} />
          <span class="hint">min</span>
          <button class="btn small ghost" disabled={!linkTo} onclick={link}>{t('map.connect')}</button>
        </div>
      {/if}

      <button class="btn small danger delete" onclick={remove}>{t('map.delete')}</button>
    {:else}
      <p class="hint">{t('map.selectHint')}</p>
      {#if offstage.length}
        <h3>{t('scene.offstage')}</h3>
        {#each offstage as c (c.id)}
          <div class="person">
            <Avatar characterId={c.id} version={c.portraitVersion} name={c.name} size="sm" />
            <span class="grow">{c.name}</span>
          </div>
        {/each}
      {/if}
    {/if}
  </aside>
</div>

<style>
  .map {
    flex: 1;
    display: grid;
    grid-template-columns: 1fr 19rem;
    gap: 1.25rem;
    min-block-size: 0;
  }

  .canvas {
    position: relative;
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    min-block-size: 0;
  }

  .toolbar {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.8rem;
  }

  .grow-toggle {
    font-size: 0.85rem;
  }

  svg {
    flex: 1;
    inline-size: 100%;
    min-block-size: 0;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--bg-raised);
    touch-action: none;
    user-select: none;
  }

  .overlay {
    position: absolute;
    inset: 50% auto auto 50%;
    transform: translate(-50%, -50%);
    pointer-events: none;
  }

  .way {
    stroke: var(--border);
    stroke-width: 3;
  }

  .way.active {
    stroke: var(--accent);
  }

  .mins {
    fill: var(--fg-faint);
    font-size: 13px;
    text-anchor: middle;
  }

  .node {
    cursor: grab;
  }

  .node circle {
    fill: var(--bg);
    stroke: var(--fg-faint);
    stroke-width: 2;
  }

  .node.selected circle:first-child {
    stroke: var(--accent);
    stroke-width: 3;
  }

  .node .ring {
    fill: none;
    stroke: var(--ok);
    stroke-width: 2;
    stroke-dasharray: 4 4;
  }

  .node .name {
    fill: var(--fg);
    font-size: 15px;
    text-anchor: middle;
  }

  .node .count {
    fill: var(--fg-muted);
    font-size: 14px;
    font-weight: 600;
    text-anchor: middle;
  }

  .panel {
    display: flex;
    flex-direction: column;
    gap: 0.55rem;
    overflow-y: auto;
  }

  .panel h3 {
    margin: 0.6rem 0 0;
    font-size: 0.75rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--fg-faint);
  }

  .row,
  .way-row,
  .person {
    display: flex;
    align-items: center;
    gap: 0.4rem;
  }

  .person {
    font-size: 0.9rem;
  }

  .grow {
    flex: 1;
    min-inline-size: 0;
  }

  .row select {
    flex: 1;
    min-inline-size: 0;
  }

  .mins-in {
    inline-size: 4.5rem;
  }

  .link {
    padding: 0;
    border: none;
    background: none;
    color: var(--fg);
    font: inherit;
    font-size: 0.9rem;
    text-align: start;
    cursor: pointer;
  }

  .link:hover {
    color: var(--accent);
  }

  .delete {
    align-self: flex-start;
    margin-block-start: 1rem;
  }
</style>
