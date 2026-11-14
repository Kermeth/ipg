<script lang="ts">
  import { ask } from './asking.svelte';
  import { Events } from '@wailsio/runtime';
  import { ChatService, LoreService, MapImportService, MapService, SettingsService } from '../../bindings/ipg/internal/app';
  import type { MapView, CastEntry } from '../../bindings/ipg/internal/app/models';
  import type { Location, Connection, LocationPoint } from '../../bindings/ipg/internal/store/models';
  import Avatar from './Avatar.svelte';
  import BackdropPicker from './BackdropPicker.svelte';
  import MapImport from './MapImport.svelte';
  import LoreMatch from './LoreMatch.svelte';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import { markUnsaved } from './unsaved.svelte';
  import { shortDuration } from './clock';

  let { worldId, onplay }: { worldId: string; onplay: () => void } = $props();

  // Positions are stored in map units. A new map fills the default 1000×640 canvas; a tidied or
  // grown one may spread past it, and the view (the SVG's viewBox) pans and zooms over it.
  const W = 1000;
  const H = 640;
  const R = 22;
  // Below this many screen pixels per map unit, names are hidden unless they matter; at or
  // above showMins, every way shows how long it takes.
  const hideNames = 0.55;
  const showMins = 1.3;

  let map = $state<MapView | null>(null);
  let selected = $state('');
  let errorCode = $state('');
  // Editing the selected location.
  let name = $state('');
  let description = $state('');
  // The place's named parts, edited as one comma-separated line.
  let spots = $state('');
  const spotList = (s: string) => s.split(',').map((x) => x.trim()).filter(Boolean);
  let linkTo = $state('');
  let linkMinutes = $state(10);
  let placeWho = $state('');
  let svg: SVGSVGElement | undefined = $state();
  // A drag in progress: which location and whether it has moved enough to count.
  let drag: { id: string; moved: boolean; dx: number; dy: number } | null = null;
  // A pan of the background in progress, in screen pixels from where it began.
  let pan = $state<{ sx: number; sy: number; vx: number; vy: number; moved: boolean } | null>(null);
  // The part of the map on screen, and the screen size of the SVG.
  let view = $state({ x: 0, y: 0, w: W, h: H });
  let size = $state({ w: W, h: H });
  // Screen pixels per map unit (the SVG letterboxes: preserveAspectRatio meet).
  const scale = $derived(Math.min(size.w / view.w, size.h / view.h));
  let hovered = $state('');
  // Where places were before the last tidy, while it can still be undone.
  let undo = $state<LocationPoint[] | null>(null);
  // The world whose map the view was last fitted to: a world's map is fitted when it first loads.
  let fitted = '';

  const locations = $derived(map?.locations ?? []);
  const connections = $derived(map?.connections ?? []);
  const characters = $derived(map?.characters ?? []);
  const byId = $derived(new Map(locations.map((l) => [l.id, l])));
  const current = $derived(locations.find((l) => l.id === selected));
  const spotsDirty = $derived(!!current && spotList(spots).join('|') !== (current.spots ?? []).join('|'));
  const dirty = $derived(!!current && (name !== current.name || description !== current.description || spotsDirty));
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

  // Building the map from a picture, offered only while the model server reads images.
  let canSee = $state(false);
  SettingsService.CanSee()
    .then((v) => (canSee = v))
    .catch(() => (canSee = false));
  let importing = $state(false);
  let matchingLore = $state(false);
  // What the selected place's backdrop suggests (ChatService.ReadBackdrop), kept until another
  // place is selected; each part goes into the panel's fields, saved as any edit is.
  let suggestion = $state<{ id: string; description: string; indoors: boolean; spots: string[] } | null>(null);
  let readingBackdrop = $state(false);

  async function readBackdrop() {
    if (!current || readingBackdrop) return;
    readingBackdrop = true;
    errorCode = '';
    const id = current.id;
    try {
      const r = await ChatService.ReadBackdrop(id);
      suggestion = { id, description: r.description, indoors: r.indoors, spots: r.spots ?? [] };
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      readingBackdrop = false;
    }
  }

  function useSuggestedDescription() {
    if (suggestion) description = suggestion.description;
  }

  function addSuggestedSpots() {
    if (!suggestion) return;
    const have = spotList(spots);
    spots = [...have, ...suggestion.spots.filter((x) => !have.some((h) => h.toLowerCase() === x.toLowerCase()))].join(', ');
  }
  // Places with no lore entry, offered "Match with lore" while the world has lore at all.
  const unlinked = $derived(locations.filter((l) => !l.loreEntryId).length);

  async function loreMatched(applied: boolean) {
    matchingLore = false;
    if (applied) await refresh();
  }

  // The picture under the map (from an import), fetched once per version. Whether it shows and
  // how strongly are this viewer's to choose, kept in localStorage.
  let backdrop = $state('');
  let backdropVersion = -1;
  let showPicture = $state(readPref('ipg.map.picture', '1') !== '0');
  let pictureOpacity = $state(Number(readPref('ipg.map.pictureOpacity', '0.85')) || 0.85);
  const picture = $derived(map?.background?.has ? map.background : null);
  // Over the picture the map is drawn the way the import's review draws it: small bright dots
  // that leave the picture's own icons visible, bright outlined ways, and names only where they
  // matter, since the picture carries its own.
  const pictured = $derived(!!picture && showPicture);
  const PR = 7;
  const nodeR = $derived(pictured ? PR : R);
  let allNames = $state(readPref('ipg.map.allNames', '0') === '1');

  function toggleNames() {
    allNames = !allNames;
    writePref('ipg.map.allNames', allNames ? '1' : '0');
  }

  function readPref(key: string, def: string): string {
    try {
      return localStorage.getItem(key) ?? def;
    } catch {
      return def;
    }
  }

  function writePref(key: string, value: string) {
    try {
      localStorage.setItem(key, value);
    } catch {
      // a viewer without storage keeps the choice for this session only
    }
  }

  $effect(() => {
    const bg = map?.background;
    const id = worldId;
    if (!bg?.has) {
      backdrop = '';
      backdropVersion = -1;
      return;
    }
    if (bg.version === backdropVersion) return;
    backdropVersion = bg.version;
    void MapService.MapBackground(id).then((uri) => {
      if (id === worldId) backdrop = uri;
    });
  });

  function togglePicture() {
    showPicture = !showPicture;
    writePref('ipg.map.picture', showPicture ? '1' : '0');
  }

  function setOpacity(v: number) {
    pictureOpacity = v;
    writePref('ipg.map.pictureOpacity', String(v));
  }

  let pictureInput: HTMLInputElement | undefined = $state();

  function setPicture(file: File | undefined) {
    if (!file) return;
    const fr = new FileReader();
    fr.onload = () => {
      void act(() => MapService.SetMapBackground(worldId, String(fr.result ?? ''))).then(() => fit());
    };
    fr.readAsDataURL(file);
  }

  async function removePicture() {
    if (!(await ask(t('map.picture.removeConfirm'), { ok: t('confirm.delete'), danger: true }))) return;
    await act(() => MapService.ClearMapBackground(worldId));
  }

  async function imported(applied: boolean) {
    importing = false;
    if (applied) {
      await refresh();
      fit();
    }
  }

  async function undoImport() {
    if (!(await ask(t('mapimport.undoConfirm')))) return;
    await act(() => MapImportService.UndoMapImport(worldId));
    fit();
  }

  $effect(() => {
    const id = worldId;
    undo = null;
    void refresh(id).then(() => {
      if (fitted !== id && worldId === id && map) {
        fitted = id;
        fit();
      }
    });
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
      fit();
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      reading = false;
    }
  }

  $effect(() => {
    markUnsaved(dirty);
  });

  // Track the SVG's size, and zoom on the wheel (a listener that may prevent scrolling).
  $effect(() => {
    const el = svg;
    if (!el) return;
    const ro = new ResizeObserver(() => {
      const r = el.getBoundingClientRect();
      if (r.width > 0 && r.height > 0) size = { w: r.width, h: r.height };
    });
    ro.observe(el);
    const wheel = (e: WheelEvent) => {
      e.preventDefault();
      zoom(Math.exp(e.deltaY * 0.0015), point(e));
    };
    el.addEventListener('wheel', wheel, { passive: false });
    return () => {
      ro.disconnect();
      el.removeEventListener('wheel', wheel);
    };
  });

  // An estimate of how wide a name is drawn, for fitting (world.LabelWidth is the Go side's).
  function labelWidth(name: string) {
    return name.length * 8.2;
  }

  // fit shows the whole map: the default canvas, widened to take in every place and its name.
  function fit() {
    let x0 = 0;
    let y0 = 0;
    let x1 = W;
    let y1 = H;
    const bg = map?.background;
    if (bg?.has && showPicture) {
      x0 = Math.min(x0, bg.x);
      y0 = Math.min(y0, bg.y);
      x1 = Math.max(x1, bg.x + bg.w);
      y1 = Math.max(y1, bg.y + bg.h);
    }
    for (const l of map?.locations ?? []) {
      const half = Math.max(R, labelWidth(l.name) / 2) + 12;
      x0 = Math.min(x0, l.x - half);
      x1 = Math.max(x1, l.x + half);
      y0 = Math.min(y0, l.y - R - 12);
      y1 = Math.max(y1, l.y + R + 30);
    }
    view = { x: x0, y: y0, w: x1 - x0, h: y1 - y0 };
  }

  // zoom scales the view by f (below 1 zooms in) about a point that stays put on screen.
  function zoom(f: number, at?: { x: number; y: number }) {
    const w = clamp(view.w * f, 200, 20000);
    f = w / view.w;
    const p = at ?? { x: view.x + view.w / 2, y: view.y + view.h / 2 };
    view = { x: p.x - (p.x - view.x) * f, y: p.y - (p.y - view.y) * f, w, h: view.h * f };
  }

  async function tidy() {
    if (map?.background?.has && !(await ask(t('map.picture.tidyConfirm')))) return;
    errorCode = '';
    try {
      const r = await MapService.Tidy(worldId);
      map = r.view;
      undo = r.before ?? null;
      fit();
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function undoTidy() {
    const before = undo;
    undo = null;
    if (!before) return;
    await act(() => MapService.MoveLocations(worldId, before));
    fit();
  }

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

  async function select(id: string) {
    if (id === selected) return;
    if (dirty && !(await ask(t('nav.discard'), { ok: t('confirm.discard'), danger: true }))) return;
    selected = id;
    const l = locations.find((x) => x.id === id);
    name = l?.name ?? '';
    description = l?.description ?? '';
    spots = (l?.spots ?? []).join(', ');
    linkTo = '';
    placeWho = '';
  }

  async function addPlace() {
    // New places land in the middle of the view, nudged so several in a row do not stack.
    const n = locations.length;
    const x = Math.round(view.x + view.w / 2 + ((n * 47) % 260) - 130);
    const y = Math.round(view.y + view.h / 2 + ((n * 83) % 200) - 100);
    const before = new Set(locations.map((l) => l.id));
    await act(() => MapService.CreateLocation(worldId, { name: t('map.newPlace'), description: '', x, y }));
    const made = locations.find((l) => !before.has(l.id));
    if (made) select(made.id);
  }

  async function save() {
    if (!current) return;
    const id = current.id;
    const changedSpots = spotsDirty;
    await act(() => MapService.UpdateLocation(worldId, id, name, description));
    if (changedSpots) await act(() => MapService.SetSpots(worldId, id, spotList(spots)));
    spots = (locations.find((l) => l.id === id)?.spots ?? []).join(', ');
    markUnsaved(false);
  }

  async function remove() {
    if (!current || !(await ask(t('map.confirmDelete', { name: current.name }), { ok: t('confirm.delete'), danger: true }))) return;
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

  // Pointer position in map coordinates.
  function point(e: PointerEvent | WheelEvent): { x: number; y: number } {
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

  // Dragging the background pans; a click on it without moving clears the selection.
  function backgroundDown(e: PointerEvent) {
    if (e.button !== 0) return;
    pan = { sx: e.clientX, sy: e.clientY, vx: view.x, vy: view.y, moved: false };
    svg?.setPointerCapture(e.pointerId);
  }

  function backgroundUp() {
    const p = pan;
    pan = null;
    if (p && !p.moved) select('');
  }

  function move(e: PointerEvent) {
    if (pan) {
      const dx = e.clientX - pan.sx;
      const dy = e.clientY - pan.sy;
      if (!pan.moved && Math.hypot(dx, dy) < 4) return;
      pan.moved = true;
      view = { ...view, x: pan.vx - dx / scale, y: pan.vy - dy / scale };
      return;
    }
    if (!drag || !map) return;
    const p = point(e);
    const l = map.locations?.find((x) => x.id === drag!.id);
    if (!l) return;
    const x = Math.round(p.x + drag.dx);
    const y = Math.round(p.y + drag.dy);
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

  // A way is lit when it touches the selected or hovered place; lit ways are drawn last.
  function lit(c: Connection) {
    return [c.a, c.b].some((id) => id === selected || id === hovered);
  }
  const ways = $derived([...connections].sort((a, b) => Number(lit(a)) - Number(lit(b))));
  // Names that show even zoomed far out: the selected and hovered places, the scene's, and
  // anywhere with people. The selected and hovered ones are drawn last, on top.
  function important(l: Location) {
    return l.id === selected || l.id === hovered || l.id === map?.hereId || residents(l.id).length > 0;
  }
  function hot(l: Location) {
    return l.id === selected || l.id === hovered;
  }
  // Names and travel times never get smaller on screen than this many pixels, however far out
  // the map is zoomed: the sizes are in map units, so they grow as the scale falls.
  const MIN_NAME_PX = 11;
  const MIN_MINS_PX = 10;
  const nameSize = $derived(Math.max(pictured ? 13 : 15, MIN_NAME_PX / scale));
  const minsSize = $derived(Math.max(13, MIN_MINS_PX / scale));
  // A name grown past its base size moves down with it, so it never sits on its circle.
  const nameLift = $derived(nameSize - (pictured ? 13 : 15));

  // A way's travel time sits at the middle of the line, off to its upper side, so it never
  // lands on either place's circle or name.
  function minsAt(a: { x: number; y: number }, b: { x: number; y: number }) {
    const dx = b.x - a.x;
    const dy = b.y - a.y;
    const len = Math.hypot(dx, dy) || 1;
    let nx = -dy / len;
    let ny = dx / len;
    if (ny > 0) {
      nx = -nx;
      ny = -ny;
    }
    const off = minsSize * 0.8;
    return { x: (a.x + b.x) / 2 + nx * off, y: (a.y + b.y) / 2 + ny * off + minsSize * 0.35 };
  }

  const labels = $derived(
    locations
      .filter((l) => (pictured ? allNames || important(l) : scale >= hideNames || important(l)))
      .sort((a, b) => Number(hot(a)) - Number(hot(b))),
  );
</script>

<div class="map">
  <div class="canvas">
    <div class="toolbar">
      <button class="btn small" onclick={addPlace}>{t('map.addPlace')}</button>
      {#if locations.length > 1}
        <button class="btn small ghost" onclick={tidy} title={t('map.tidyHint')}>{t('map.tidy')}</button>
      {/if}
      {#if undo}
        <button class="btn small ghost" onclick={undoTidy}>{t('map.undoTidy')}</button>
      {/if}
      {#if canSee}
        <button class="btn small ghost" onclick={() => (importing = true)} title={t('mapimport.hint')}>{t('mapimport.open')}</button>
      {/if}
      {#if map?.importUndo}
        <button class="btn small ghost" onclick={undoImport}>{t('mapimport.undo')}</button>
      {/if}
      {#if map && map.places.total > 0 && unlinked > 0}
        <button class="btn small ghost" onclick={() => (matchingLore = true)} title={t('lorematch.hint')}>{t('lorematch.open')}</button>
      {/if}
      {#if picture}
        <button class="btn small ghost" class:on={showPicture} onclick={togglePicture} title={t('map.picture.toggleHint')}>
          {showPicture ? t('map.picture.hide') : t('map.picture.show')}
        </button>
        {#if showPicture}
          <label class="grow-toggle" title={t('map.picture.namesHint')}>
            <input type="checkbox" checked={allNames} onchange={toggleNames} />{t('mapimport.showNames')}
          </label>
          <input class="opacity" type="range" min="0.2" max="1" step="0.05" value={pictureOpacity}
            oninput={(e) => setOpacity(Number(e.currentTarget.value))} aria-label={t('map.picture.opacity')}
            title={t('map.picture.opacity')} />
        {/if}
        <button class="btn small ghost" onclick={removePicture} title={t('map.picture.removeHint')}>{t('map.picture.remove')}</button>
      {:else if map && locations.length > 0}
        <input bind:this={pictureInput} type="file" accept="image/png,image/jpeg,image/webp" hidden
          onchange={(e) => setPicture(e.currentTarget.files?.[0])} />
        <button class="btn small ghost" onclick={() => pictureInput?.click()} title={t('map.picture.setHint')}>{t('map.picture.set')}</button>
      {/if}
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
    <svg bind:this={svg} viewBox="{view.x} {view.y} {view.w} {view.h}" role="application"
      aria-label={t('map.canvas')} class:pictured
      class:panning={pan?.moved} onpointermove={move} onpointerdown={backgroundDown} onpointerup={backgroundUp}>
      {#if picture && backdrop && showPicture}
        <image href={backdrop} x={picture.x} y={picture.y} width={picture.w} height={picture.h}
          opacity={pictureOpacity} preserveAspectRatio="none" class="picture" />
      {/if}
      {#each ways as c (c.a + c.b)}
        {@const a = byId.get(c.a)}
        {@const b = byId.get(c.b)}
        {#if a && b}
          {@const on = lit(c)}
          {#if pictured}<line x1={a.x} y1={a.y} x2={b.x} y2={b.y} class="way-halo" />{/if}
          <line x1={a.x} y1={a.y} x2={b.x} y2={b.y} class="way" class:active={on} />
          {#if on || (!pictured && scale >= showMins)}
            {@const at = minsAt(a, b)}
            <text x={at.x} y={at.y} class="mins" class:active={on} style:font-size="{minsSize}px">{shortDuration(c.minutes)}</text>
          {/if}
        {/if}
      {/each}
      {#each locations as l (l.id)}
        {@const people = residents(l.id)}
        <g class="node" class:selected={l.id === selected} class:here={l.id === map?.hereId}
          transform="translate({l.x} {l.y})" role="button" tabindex="0" aria-label={l.name}
          onpointerdown={(e) => down(e, l)}
          onpointerup={(e) => {
            e.stopPropagation();
            up(l);
          }}
          onpointerenter={() => (hovered = l.id)}
          onpointerleave={() => {
            if (hovered === l.id) hovered = '';
          }}
          onkeydown={(e) => {
            if (e.key === 'Enter' || e.key === ' ') {
              e.preventDefault();
              void select(l.id);
            }
          }}>
          {#if pictured}<circle r={PR * 2.2} class="hit" />{/if}
          <circle r={nodeR} class="dot" />
          {#if l.id === map?.hereId}<circle r={nodeR + (pictured ? 4 : 6)} class="ring" />{/if}
          {#if people.length}
            <text y={pictured ? -PR - 4 : 5} class="count">{people.length}</text>
          {/if}
        </g>
      {/each}
      <!-- Names go over every circle and way, so a neighbour never hides one. -->
      {#each labels as l (l.id)}
        <!-- A name takes the same clicks and drags as its place. -->
        <text x={l.x} y={l.y + nodeR + (pictured ? 14 : 16) + nameLift} class="name" class:hot={hot(l)}
          style:font-size="{nameSize}px" aria-hidden="true"
          onpointerdown={(e) => down(e, l)}
          onpointerup={(e) => {
            e.stopPropagation();
            up(l);
          }}
          onpointerenter={() => (hovered = l.id)}
          onpointerleave={() => {
            if (hovered === l.id) hovered = '';
          }}>{l.name}</text>
      {/each}
    </svg>
    <div class="zoom">
      <button class="icon-btn" onclick={() => zoom(1 / 1.3)} title={t('map.zoomIn')} aria-label={t('map.zoomIn')}>+</button>
      <button class="icon-btn" onclick={() => zoom(1.3)} title={t('map.zoomOut')} aria-label={t('map.zoomOut')}>−</button>
      <button class="icon-btn" onclick={fit} title={t('map.fit')} aria-label={t('map.fit')}>⤢</button>
    </div>
    {#if locations.length === 0}
      <p class="empty overlay">{t('map.empty')}</p>
    {/if}
  </div>

  {#if importing}
    <MapImport {worldId} onclose={imported} />
  {/if}
  {#if matchingLore}
    <LoreMatch {worldId} onclose={loreMatched} />
  {/if}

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
      <label class="field">
        <span class="label">{t('map.spots')}</span>
        <input class="input" bind:value={spots} placeholder={t('map.spotsHint')} />
      </label>
      {#if current.loreEntryId}<p class="hint">{t('map.fromLore')}</p>{/if}
      <label class="check" title={t('map.indoorsHint')}>
        <input type="checkbox" checked={current.indoors}
          onchange={(e) => act(() => MapService.SetIndoors(worldId, current.id, (e.currentTarget as HTMLInputElement).checked))} />
        {t('map.indoors')}
      </label>
      <BackdropPicker place={current} onchange={() => refresh()} />
      {#if canSee && current.hasBackdrop}
        <div class="row">
          <button class="btn small ghost" disabled={readingBackdrop} onclick={readBackdrop} title={t('map.backdrop.readHint')}>
            {readingBackdrop ? t('map.backdrop.reading') : t('map.backdrop.read')}
          </button>
        </div>
      {/if}
      {#if suggestion && suggestion.id === current.id}
        <div class="suggestion">
          <span class="label">{t('map.backdrop.suggests')}</span>
          {#if suggestion.description && suggestion.description !== description}
            <p class="hint">{suggestion.description}</p>
            <button class="btn small ghost" onclick={useSuggestedDescription}>
              {description.trim() ? t('map.backdrop.replaceDescription') : t('map.backdrop.useDescription')}
            </button>
          {/if}
          {#if suggestion.spots.some((x) => !spotList(spots).some((h) => h.toLowerCase() === x.toLowerCase()))}
            <p class="hint">{suggestion.spots.join(', ')}</p>
            <button class="btn small ghost" onclick={addSuggestedSpots}>{t('map.backdrop.addSpots')}</button>
          {/if}
          {#if suggestion.indoors !== current.indoors}
            <button class="btn small ghost"
              onclick={() => act(() => MapService.SetIndoors(worldId, current.id, suggestion!.indoors))}>
              {suggestion.indoors ? t('map.backdrop.markIndoors') : t('map.backdrop.markOutdoors')}
            </button>
          {/if}
        </div>
      {/if}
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
            aria-label={t('map.minutesTo', { name: l.other!.name })}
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
          <input class="input mins-in" type="number" min="0" bind:value={linkMinutes} aria-label={t('map.minutes')} />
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

  .check {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    font-size: 0.85rem;
    cursor: pointer;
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

  svg.panning {
    cursor: grabbing;
  }

  .zoom {
    position: absolute;
    inset: auto 0.6rem 0.6rem auto;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    padding: 0.25rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg);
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

  /* Text over the map gets a halo in the canvas colour, so a way or a neighbour crossing it
     does not make it unreadable. */
  .mins,
  .name {
    paint-order: stroke;
    stroke: var(--bg-raised);
    stroke-width: 4px;
    stroke-linejoin: round;
  }

  .mins {
    fill: var(--fg-faint);
    font-size: 13px;
    text-anchor: middle;
    pointer-events: none;
  }

  .mins.active {
    fill: var(--fg-muted);
  }

  .node {
    cursor: grab;
  }

  .node circle {
    fill: var(--bg);
    stroke: var(--fg-faint);
    stroke-width: 2;
  }

  .node.selected .dot {
    stroke: var(--accent);
    stroke-width: 3;
  }

  .node .ring {
    fill: none;
    stroke: var(--ok);
    stroke-width: 2;
    stroke-dasharray: 4 4;
  }

  .name {
    fill: var(--fg);
    font-size: 15px;
    text-anchor: middle;
    cursor: grab;
  }

  .name.hot {
    fill: var(--accent);
    font-weight: 600;
  }

  .node:hover circle:first-child {
    stroke: var(--fg-muted);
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

  /* A picker and its button share a row while they fit, else the button goes under. */
  .row {
    flex-wrap: wrap;
  }

  .row select {
    flex: 1 1 10rem;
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

  .picture {
    pointer-events: none;
  }

  .opacity {
    inline-size: 6rem;
  }

  /* Over the map picture: the review's look. */
  .pictured .way-halo {
    stroke: rgba(0, 0, 0, 0.55);
    stroke-width: 6;
    stroke-linecap: round;
  }

  .pictured .way {
    stroke: var(--accent);
    stroke-opacity: 0.8;
    stroke-width: 3;
    stroke-linecap: round;
  }

  .pictured .way.active {
    stroke-opacity: 1;
    stroke-width: 4;
  }

  .pictured .node .dot {
    fill: var(--ok);
    stroke: rgba(0, 0, 0, 0.75);
    stroke-width: 2;
  }

  .pictured .node.here .dot {
    fill: var(--accent);
  }

  .pictured .node.selected .dot {
    stroke: var(--fg);
    stroke-width: 3;
  }

  .pictured .hit {
    fill: transparent;
    stroke: none;
  }

  .pictured .count {
    font-size: 11px;
    font-weight: 700;
    paint-order: stroke;
    stroke: rgba(0, 0, 0, 0.8);
    stroke-width: 3px;
    fill: #fff;
  }

  .pictured .name {
    font-size: 13px;
    stroke: rgba(0, 0, 0, 0.75);
    fill: #fff;
  }

  .pictured .name.hot {
    fill: var(--accent);
  }

  .pictured .mins {
    stroke: rgba(0, 0, 0, 0.75);
    fill: #fff;
  }

  .suggestion {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.35rem;
    padding: 0.5rem 0.6rem;
    border-inline-start: 3px solid var(--accent);
    border-radius: 4px;
    background: var(--bg-raised);
  }

  .suggestion p {
    margin: 0;
  }
</style>
