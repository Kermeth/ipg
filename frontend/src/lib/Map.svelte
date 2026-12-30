<script lang="ts">
  import { ask, asking } from './asking.svelte';
  import { Events } from '@wailsio/runtime';
  import { ChatService, LoreService, MapImportService, MapService, SettingsService } from '../../bindings/ipg/internal/app';
  import type { MapView, CastEntry } from '../../bindings/ipg/internal/app/models';
  import type { InventedAdded } from '../../bindings/ipg/internal/app/models';
  import type { Location, LocationPoint } from '../../bindings/ipg/internal/store/models';
  import Avatar from './Avatar.svelte';
  import MapPanel from './MapPanel.svelte';
  import MapImport from './MapImport.svelte';
  import LoreMatch from './LoreMatch.svelte';
  import InventPlaces from './InventPlaces.svelte';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import { markUnsaved } from './unsaved.svelte';
  import { shortDuration } from './clock';
  import { chain, deletes, shownAs, waysOn, waysOut, type Way } from './mapview';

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

  // The place whose map is open, or '' for the world's own. It opens where the scene is.
  let level = $state('');
  const all = $derived(map?.locations ?? []);
  const byId = $derived(new Map(all.map((l) => [l.id, l])));
  const locations = $derived(all.filter((l) => l.parentId === level));
  const connections = $derived(waysOn(byId, level, map?.connections ?? []));
  const doors = $derived(waysOut(byId, level, map?.connections ?? []));
  const holders = $derived(new Set(all.map((l) => l.parentId).filter(Boolean)));
  // The open map and those it is in, the world's first.
  const crumbs = $derived(chain(byId, level).reverse().map((id) => byId.get(id)!));
  const hereAt = $derived(map?.hereId ? shownAs(byId, level, map.hereId) : '');
  const characters = $derived(map?.characters ?? []);
  const current = $derived(locations.find((l) => l.id === selected));
  // Whether the panel holds unsaved edits of the selected place.
  let dirty = $state(false);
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
  // Places with no lore entry, offered "Match with lore" while the world has lore at all.
  const unlinked = $derived(all.filter((l) => !l.loreEntryId).length);

  async function loreMatched(applied: boolean) {
    matchingLore = false;
    if (applied) await refresh();
  }

  // The picture under the map (from an import), fetched once per version. Whether it shows and
  // how strongly are this viewer's to choose, kept in localStorage.
  let backdrop = $state('');
  // Which map's picture it is, and its version.
  let backdropKey = '';
  let showPicture = $state(readPref('ipg.map.picture', '1') !== '0');
  let pictureOpacity = $state(Number(readPref('ipg.map.pictureOpacity', '0.85')) || 0.85);
  const background = $derived(level ? map?.pictures?.[level] : map?.background);
  const picture = $derived(background?.has ? background : null);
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
    const bg = background;
    const id = worldId;
    const at = level;
    const key = bg?.has ? `${id}|${at}|${bg.version}` : '';
    if (key === backdropKey) return;
    backdropKey = key;
    backdrop = '';
    if (!key) return;
    void MapService.MapBackground(id, at).then((uri) => {
      if (key === backdropKey) backdrop = uri;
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
      void act(() => MapService.SetMapBackground(worldId, level, String(fr.result ?? ''))).then(() => fit());
    };
    fr.readAsDataURL(file);
  }

  async function removePicture() {
    if (!(await ask(t('map.picture.removeConfirm'), { ok: t('confirm.delete'), danger: true }))) return;
    await act(() => MapService.ClearMapBackground(worldId, level));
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
    level = '';
    selected = '';
    void refresh(id).then(() => {
      if (fitted !== id && worldId === id && map) {
        fitted = id;
        level = byId.get(map.hereId)?.parentId ?? '';
        fit();
      }
    });
    const off = Events.On('map.updated', (e: any) => {
      if (e.data?.worldId === id && !drag) void refresh(id);
    });
    return () => off();
  });

  async function readPlaces(again = false) {
    reading = true;
    errorCode = '';
    try {
      await (again ? LoreService.ReadPlacesAgain(worldId) : LoreService.ReadPlaces(worldId));
      await refresh();
      fit();
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      reading = false;
    }
  }

  $effect(() => {
    markUnsaved(dirty || inventDirty);
  });

  // The place whose map is open may be gone (deleted, or taken back by a regenerated reply).
  $effect(() => {
    if (map && level && !byId.has(level)) show('');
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
    const bg = background;
    if (bg?.has && showPicture) {
      x0 = Math.min(x0, bg.x);
      y0 = Math.min(y0, bg.y);
      x1 = Math.max(x1, bg.x + bg.w);
      y1 = Math.max(y1, bg.y + bg.h);
    }
    for (const l of locations) {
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
    if (background?.has && !(await ask(t('map.picture.tidyConfirm')))) return;
    errorCode = '';
    try {
      const r = await MapService.Tidy(worldId, level);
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
    const at = byId.get(id)?.parentId ?? level;
    dirty = false;
    selected = id;
    // A place on another map (a road's far end) is shown there.
    if (at !== level) show(at);
  }

  function show(at: string) {
    level = at;
    undo = null;
    hovered = '';
    fit();
  }

  /** Opens the map inside a place, or the world's own with ''. */
  async function openMap(id: string) {
    if (id === level) return;
    await select('');
    if (selected === '') show(id);
  }

  // Places being made from an idea: on the open map, or inside a place (fill).
  let inventing = $state<{ parent: string; fill: boolean } | null>(null);
  // Whether that holds something made and not added.
  let inventDirty = $state(false);

  async function invented(r: InventedAdded) {
    inventing = null;
    dirty = false;
    selected = '';
    map = r.view;
    const made = byId.get(r.placeId);
    // A new map is opened; a single place is selected where it stands.
    if (made && holders.has(made.id)) show(made.id);
    else if (made) await select(made.id);
  }

  /** Deletes the selected place, once asked: the panel's button and the Delete key. */
  async function remove() {
    const l = current;
    if (!l || !(await ask(t(holders.has(l.id) ? 'map.confirmDeleteHolding' : 'map.confirmDelete', { name: l.name }), { ok: t('confirm.delete'), danger: true }))) return;
    dirty = false;
    selected = '';
    await act(() => MapService.DeleteLocation(worldId, l.id));
  }

  function keydown(e: KeyboardEvent) {
    if (!current || drag || pan || asking.current || document.querySelector('[role="dialog"]') || !deletes(e)) return;
    e.preventDefault();
    void remove();
  }

  async function addPlace() {
    // New places land in the middle of the view, nudged so several in a row do not stack.
    const n = locations.length;
    const x = Math.round(view.x + view.w / 2 + ((n * 47) % 260) - 130);
    const y = Math.round(view.y + view.h / 2 + ((n * 83) % 200) - 100);
    const before = new Set(all.map((l) => l.id));
    await act(() => MapService.CreateLocation(worldId, { parentId: level, name: t('map.newPlace'), description: '', x, y }));
    const made = locations.find((l) => !before.has(l.id));
    if (made) await select(made.id);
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

  // Everybody at a place, or somewhere inside it, by the place this map shows. Worked out once
  // for the map, as names and circles ask on every hover and zoom.
  const residents = $derived.by(() => {
    const out = new Map<string, CastEntry[]>();
    for (const c of characters) {
      const at = c.locationId && shownAs(byId, level, c.locationId);
      if (at) out.set(at, [...(out.get(at) ?? []), c]);
    }
    return out;
  });

  // A way is lit when it touches the selected or hovered place; lit ways are drawn last.
  function lit(c: Way) {
    return [c.a, c.b].some((id) => id === selected || id === hovered);
  }
  const ways = $derived([...connections].sort((a, b) => Number(lit(a)) - Number(lit(b))));
  // Names that show even zoomed far out: the selected and hovered places, the scene's, and
  // anywhere with people. The selected and hovered ones are drawn last, on top.
  function important(l: Location) {
    return l.id === selected || l.id === hovered || l.id === hereAt || residents.has(l.id);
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

<svelte:window onkeydown={keydown} />

<div class="map">
  <div class="canvas">
    {#if holders.size || level}
      <nav class="crumbs" aria-label={t('map.levels')}>
        <button class="link" aria-current={level === '' ? 'page' : undefined} onclick={() => openMap('')}>{t('map.world')}</button>
        {#each crumbs as c (c.id)}
          <span aria-hidden="true">›</span>
          <button class="link" aria-current={level === c.id ? 'page' : undefined} onclick={() => openMap(c.id)}>{c.name}</button>
        {/each}
      </nav>
    {/if}
    <div class="toolbar">
      <button class="btn small" onclick={addPlace}>{t('map.addPlace')}</button>
      <button class="btn small ghost" onclick={() => (inventing = { parent: level, fill: false })} title={t('invent.hint')}>✨ {t('invent.open')}</button>
      {#if locations.length > 1}
        <button class="btn small ghost" onclick={tidy} title={t('map.tidyHint')}>{t('map.tidy')}</button>
      {/if}
      {#if undo}
        <button class="btn small ghost" onclick={undoTidy}>{t('map.undoTidy')}</button>
      {/if}
      {#if canSee && !level}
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
      {:else if map && (level || locations.length > 0)}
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
          <button class="btn small ghost" onclick={() => readPlaces()}>{t('map.readPlaces')}</button>
        {:else if map.places.undrawn > 0}
          <span class="hint">{t('map.placesKnown', { n: map.places.places })}</span>
          <button class="btn small ghost" onclick={() => readPlaces()}>{t('map.drawPlaces', { n: map.places.undrawn })}</button>
        {:else}
          <span class="hint">{t('map.placesKnown', { n: map.places.places })}</span>
          <button class="btn small ghost" title={t('map.readAgainHint')} onclick={() => readPlaces(true)}>{t('map.readAgain')}</button>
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
        {@const people = residents.get(l.id) ?? []}
        <g class="node" class:selected={l.id === selected} class:here={l.id === hereAt}
          transform="translate({l.x} {l.y})" role="button" tabindex="0" aria-label={holders.has(l.id) ? t('map.nameInside', { name: l.name }) : l.name}
          onpointerdown={(e) => down(e, l)}
          ondblclick={() => openMap(l.id)}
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
          {#if holders.has(l.id)}<circle r={nodeR + (pictured ? 3 : 4)} class="rim" />{/if}
          <circle r={nodeR} class="dot" />
          {#if l.id === hereAt}<circle r={nodeR + (pictured ? 6 : 9)} class="ring" />{/if}
          {#if people.length}
            <text y={pictured ? -PR - 4 : 5} class="count">{people.length}</text>
          {/if}
          {#if holders.has(l.id)}
            <!-- The same as double-clicking the place; from the keyboard, the panel's button. -->
            <g class="door inside" transform="translate({-nodeR * 0.75} {-nodeR * 0.75}) scale({pictured ? 0.75 : 1})" aria-hidden="true"
              onpointerdown={(e) => e.stopPropagation()}
              onpointerup={(e) => {
                e.stopPropagation();
                void openMap(l.id);
              }}>
              <title>{t('map.hasInside', { count: all.filter((x) => x.parentId === l.id).length })}</title>
              <circle r="10" /><path d="M-5-5H5V5H-5ZM0-5V5M0 0H5" />
            </g>
          {/if}
          {#if doors.has(l.id)}
            <g class="door" transform="translate({nodeR * 0.75} {-nodeR * 0.75})">
              <title>{t('map.leadsOut')}</title>
              <circle r={pictured ? 5 : 8} /><path d={pictured ? 'M0 2.5V-2.5M-2-0.5L0-2.5L2-0.5' : 'M0 4V-4M-3-1L0-4L3-1'} />
            </g>
          {/if}
        </g>
      {/each}
      <!-- Names go over every circle and way, so a neighbour never hides one. -->
      {#each labels as l (l.id)}
        <!-- A name takes the same clicks and drags as its place. -->
        <text x={l.x} y={l.y + nodeR + (pictured ? 14 : 16) + nameLift} class="name" class:hot={hot(l)}
          style:font-size="{nameSize}px" aria-hidden="true"
          ondblclick={() => openMap(l.id)}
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
      <p class="empty overlay">{level ? t('map.emptyInside', { name: byId.get(level)?.name ?? '' }) : t('map.empty')}</p>
    {/if}
  </div>

  {#if importing}
    <MapImport {worldId} onclose={imported} />
  {/if}
  {#if matchingLore}
    <LoreMatch {worldId} onclose={loreMatched} />
  {/if}

  {#if inventing && map}
    {@const parent = byId.get(inventing.parent) ?? null}
    <InventPlaces {worldId} {parent} fill={inventing.fill} places={all.filter((l) => l.parentId === (parent?.id ?? ''))}
      near={inventing.fill ? '' : selected} bind:dirty={inventDirty} onadded={invented} onclose={() => (inventing = null)} />
  {/if}

  <aside class="panel">
    {#if current && map}
      {#key current.id}
        <MapPanel {worldId} {map} {current} {canSee} {act} bind:dirty onselect={select} onopen={openMap} onremove={remove}
          oninvent={(id) => (inventing = { parent: id, fill: true })}
          onrefresh={() => refresh()} {onplay} onerror={(code) => (errorCode = code)} />
      {/key}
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

  .crumbs {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem;
    color: var(--fg-faint);
  }

  .crumbs [aria-current] {
    font-weight: 600;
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

  /* A place with a map of its own has a second rim, and a floor plan that opens it. */
  .node .rim {
    fill: none;
    stroke-width: 1.5;
  }

  .door circle {
    fill: var(--bg-raised);
    stroke: var(--fg-faint);
    stroke-width: 1.5;
  }

  .node .inside circle {
    fill: var(--accent);
    stroke: var(--bg);
  }

  .node .inside:hover circle {
    stroke: var(--fg);
  }

  .node .inside path {
    stroke: var(--bg);
  }

  .inside {
    cursor: pointer;
  }

  .door path {
    fill: none;
    stroke: var(--fg);
    stroke-width: 1.5;
    stroke-linecap: round;
    stroke-linejoin: round;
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

  .person {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    font-size: 0.9rem;
  }

  .grow {
    flex: 1;
    min-inline-size: 0;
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

</style>
