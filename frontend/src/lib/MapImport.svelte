<script module lang="ts">
  // The picture each world's read came from, for drawing the review over it and for resuming
  // a stopped read. Memory only, like the read itself on the Go side (MapImportService).
  const pictures = new Map<string, string>();
</script>

<script lang="ts">
  import { ask } from './asking.svelte';
  // Building the map from a picture of one (M15): pick the picture, let the model read it
  // section by section, then review what it found over the picture before anything is stored.
  // The places' positions are the picture's pixels; ways are proposed from geometry in Go and
  // their times come from one scale set here.
  import { Events } from '@wailsio/runtime';
  import { ChatService, MapImportService } from '../../bindings/ipg/internal/app';
  import type { MapReading } from '../../bindings/ipg/internal/app/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import { shortDuration } from './clock';

  let { worldId, onclose }: { worldId: string; onclose: (applied: boolean) => void } = $props();

  type Place = {
    name: string;
    x: number;
    y: number;
    keep: boolean;
    edge: boolean;
    single: boolean;
    alternatives: string[];
    reads: number;
    lore: { id: string; title: string; gist: string } | null;
  };
  type Way = { a: number; b: number; keep: boolean; ferry: boolean; maybeSea: boolean };

  let picture = $state('');
  let reading = $state<MapReading | null>(null);
  let busy = $state(false);
  let progress = $state({ done: 0, total: 0, names: 0 });
  let errorCode = $state('');
  let places = $state<Place[]>([]);
  let ways = $state<Way[]>([]);
  let selected = $state(-1);
  let hovered = $state(-1);
  let filter = $state('');
  let hoursAcross = $state(24);
  let moveExisting = $state(false);
  let keepPicture = $state(true);
  let showNames = $state(false);
  let edited = $state(false);
  let linkTo = $state(-1);
  let input: HTMLInputElement | undefined = $state();
  // The two checks after reading: lore matching and sea crossings. check names the running one.
  let check = $state<'' | 'lore' | 'sea'>('');
  let checkProgress = $state({ done: 0, total: 0 });
  let checkNote = $state('');
  const maybeSea = $derived(
    ways.map((w, i) => ({ w, i })).filter(({ w }) => w.maybeSea && !w.ferry && w.keep && places[w.a]?.keep && places[w.b]?.keep),
  );

  // The view over the picture (an SVG viewBox in picture pixels), panned and zoomed.
  let svg: SVGSVGElement | undefined = $state();
  let view = $state({ x: 0, y: 0, w: 1000, h: 1000 });
  let drag: { i: number; moved: boolean } | null = null;
  let pan = $state<{ sx: number; sy: number; vx: number; vy: number; moved: boolean } | null>(null);

  const width = $derived(reading?.width ?? 0);
  const height = $derived(reading?.height ?? 0);
  const longSide = $derived(Math.max(width, height, 1));
  const r = $derived(longSide / 230);
  const font = $derived(longSide / 105);
  const complete = $derived(!!reading && reading.done >= reading.total);
  const kept = $derived(places.filter((p) => p.keep).length);
  const keptWays = $derived(ways.filter((w) => w.keep && places[w.a]?.keep && places[w.b]?.keep).length);
  const flagged = (p: Place) => p.edge || p.single || p.alternatives.length > 0;
  const listed = $derived(
    places
      .map((p, i) => ({ p, i }))
      .filter(({ p }) => !filter.trim() || p.name.toLowerCase().includes(filter.trim().toLowerCase()))
      .sort((a, b) => Number(flagged(b.p)) - Number(flagged(a.p)) || a.p.name.localeCompare(b.p.name)),
  );
  const current = $derived(selected >= 0 ? places[selected] : undefined);
  const mine = $derived(
    ways
      .map((w, i) => ({ w, i }))
      .filter(({ w }) => w.a === selected || w.b === selected),
  );
  // The nearest kept places not linked yet, offered for a new way.
  const linkable = $derived.by(() => {
    if (!current) return [];
    const linked = new Set(mine.filter(({ w }) => w.keep).map(({ w }) => (w.a === selected ? w.b : w.a)));
    return places
      .map((p, i) => ({ p, i, d: Math.hypot(p.x - current.x, p.y - current.y) }))
      .filter(({ p, i }) => i !== selected && p.keep && !linked.has(i))
      .sort((a, b) => a.d - b.d)
      .slice(0, 12);
  });

  $effect(() => {
    const id = worldId;
    picture = pictures.get(id) ?? '';
    void MapImportService.CurrentMapRead(id).then(([read, ok]) => {
      if (ok && id === worldId) load(read);
    });
    const off = Events.On('mapread.progress', (e: any) => {
      if (e.data?.worldId === id) progress = { done: e.data.done, total: e.data.total, names: e.data.names };
    });
    const offLore = Events.On('lorematch.progress', (e: any) => {
      if (e.data?.worldId === id) checkProgress = { done: e.data.done, total: e.data.total };
    });
    const offSea = Events.On('mapsea.progress', (e: any) => {
      if (e.data?.worldId === id) checkProgress = { done: e.data.done, total: e.data.total };
    });
    return () => {
      off();
      offLore();
      offSea();
    };
  });

  // Track wheel zoom on the review canvas (a listener that may prevent scrolling).
  $effect(() => {
    const el = svg;
    if (!el) return;
    const wheel = (e: WheelEvent) => {
      e.preventDefault();
      zoom(Math.exp(e.deltaY * 0.0015), point(e));
    };
    el.addEventListener('wheel', wheel, { passive: false });
    return () => el.removeEventListener('wheel', wheel);
  });

  function load(read: MapReading) {
    reading = read;
    places = (read.places ?? []).map((c) => ({
      name: c.name,
      x: c.point.x,
      y: c.point.y,
      keep: true,
      edge: !!c.edge,
      single: !!c.single,
      alternatives: c.alternatives ?? [],
      reads: c.reads,
      lore: null,
    }));
    ways = (read.ways ?? []).map((w) => ({ a: w.a, b: w.b, keep: true, ferry: false, maybeSea: false }));
    selected = -1;
    edited = false;
    view = { x: 0, y: 0, w: read.width || 1000, h: read.height || 1000 };
  }

  function pick(file: File | undefined) {
    if (!file) return;
    const fr = new FileReader();
    fr.onload = () => {
      picture = String(fr.result ?? '');
      pictures.set(worldId, picture);
      reading = null;
      places = [];
      ways = [];
      void read();
    };
    fr.readAsDataURL(file);
  }

  async function read() {
    if (!picture || busy) return;
    if (edited && !(await ask(t('mapimport.resumeLoses')))) return;
    busy = true;
    errorCode = '';
    progress = { done: reading?.done ?? 0, total: reading?.total ?? 0, names: 0 };
    try {
      load(await MapImportService.ReadMap(worldId, picture));
    } catch (e) {
      errorCode = codeOf(e);
      const [read, ok] = await MapImportService.CurrentMapRead(worldId);
      if (ok) load(read);
    } finally {
      busy = false;
    }
  }

  async function matchLore() {
    if (check) return;
    check = 'lore';
    checkProgress = { done: 0, total: 0 };
    checkNote = '';
    errorCode = '';
    try {
      const found = (await MapImportService.MatchLore(worldId, places.map((p) => p.name))) ?? [];
      let renamed = 0;
      for (const m of found) {
        const p = places[m.index];
        if (!p) continue;
        p.lore = { id: m.entryId, title: m.title, gist: m.gist };
        if (m.name && m.name !== p.name) {
          p.alternatives = [p.name, ...p.alternatives.filter((a) => a !== m.name)];
          p.name = m.name;
          renamed++;
        }
      }
      if (found.length) edited = true;
      checkNote = t('mapimport.lore.done', { n: found.length, renamed });
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      check = '';
    }
  }

  async function suggestSea() {
    if (check) return;
    check = 'sea';
    checkProgress = { done: 0, total: 0 };
    checkNote = '';
    errorCode = '';
    const asked = ways.map((w, i) => ({ w, i })).filter(({ w }) => w.keep && places[w.a]?.keep && places[w.b]?.keep);
    try {
      const found =
        (await MapImportService.SuggestFerries(
          worldId,
          places.map((p) => ({ x: p.x, y: p.y })),
          asked.map(({ w }) => [w.a, w.b]),
        )) ?? [];
      for (const k of found) {
        const i = asked[k]?.i;
        if (i !== undefined) ways[i].maybeSea = true;
      }
      checkNote = t('mapimport.sea.done', { n: found.length });
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      check = '';
    }
  }

  function judgeSea(i: number, bySea: boolean) {
    ways[i] = { ...ways[i], ferry: bySea, maybeSea: false };
    edited = true;
  }

  function minutes(w: Way): number {
    const a = places[w.a];
    const b = places[w.b];
    if (!a || !b) return 5;
    const m = (Math.hypot(a.x - b.x, a.y - b.y) / longSide) * hoursAcross * 60;
    return Math.max(5, Math.round(m / 5) * 5) * (w.ferry ? 2 : 1);
  }

  async function apply() {
    const index = new Map<number, number>();
    const out: { name: string; x: number; y: number; loreEntryId: string }[] = [];
    places.forEach((p, i) => {
      if (p.keep && p.name.trim()) {
        index.set(i, out.length);
        out.push({ name: p.name.trim(), x: p.x, y: p.y, loreEntryId: p.lore?.id ?? '' });
      }
    });
    const outWays = ways
      .filter((w) => w.keep && index.has(w.a) && index.has(w.b))
      .map((w) => ({ a: index.get(w.a)!, b: index.get(w.b)!, minutes: minutes(w) }));
    busy = true;
    errorCode = '';
    try {
      await MapImportService.ApplyMapImport(worldId, { places: out, ways: outWays, scale: 0, moveExisting, background: keepPicture });
      pictures.delete(worldId);
      onclose(true);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  async function discard() {
    if (reading && !(await ask(t('mapimport.discardConfirm'), { ok: t('confirm.discard'), danger: true }))) return;
    await MapImportService.DiscardMapRead(worldId);
    pictures.delete(worldId);
    onclose(false);
  }

  function select(i: number) {
    selected = i;
    linkTo = -1;
  }

  function focus(i: number) {
    select(i);
    const p = places[i];
    const w = Math.min(view.w, longSide / 3);
    const h = (w * view.h) / view.w;
    view = { x: p.x - w / 2, y: p.y - h / 2, w, h };
  }

  function rename(i: number, name: string) {
    places[i].name = name;
    edited = true;
  }

  function toggleKeep(i: number) {
    places[i].keep = !places[i].keep;
    edited = true;
  }

  function setWay(i: number, patch: Partial<Way>) {
    ways[i] = { ...ways[i], ...patch };
    edited = true;
  }

  function addWay() {
    if (selected < 0 || linkTo < 0) return;
    const [a, b] = [Math.min(selected, linkTo), Math.max(selected, linkTo)];
    const had = ways.findIndex((w) => w.a === a && w.b === b);
    if (had >= 0) setWay(had, { keep: true });
    else ways = [...ways, { a, b, keep: true, ferry: false, maybeSea: false }];
    linkTo = -1;
    edited = true;
  }

  // ---- the canvas: pan, zoom, drag

  function point(e: PointerEvent | WheelEvent) {
    const el = svg!;
    const box = el.getBoundingClientRect();
    const s = Math.min(box.width / view.w, box.height / view.h);
    const ox = (box.width - view.w * s) / 2;
    const oy = (box.height - view.h * s) / 2;
    return { x: view.x + (e.clientX - box.left - ox) / s, y: view.y + (e.clientY - box.top - oy) / s };
  }

  function zoom(f: number, at?: { x: number; y: number }) {
    const c = at ?? { x: view.x + view.w / 2, y: view.y + view.h / 2 };
    const w = Math.min(Math.max(view.w * f, longSide / 40), longSide * 1.5);
    const k = w / view.w;
    view = { x: c.x - (c.x - view.x) * k, y: c.y - (c.y - view.y) * k, w, h: view.h * k };
  }

  function fit() {
    view = { x: 0, y: 0, w: width || 1000, h: height || 1000 };
  }

  function placeDown(e: PointerEvent, i: number) {
    e.stopPropagation();
    (e.currentTarget as Element).setPointerCapture?.(e.pointerId);
    drag = { i, moved: false };
  }

  function backgroundDown(e: PointerEvent) {
    pan = { sx: e.clientX, sy: e.clientY, vx: view.x, vy: view.y, moved: false };
  }

  function move(e: PointerEvent) {
    if (drag) {
      const p = point(e);
      const pl = places[drag.i];
      if (drag.moved || Math.hypot(p.x - pl.x, p.y - pl.y) > r) {
        drag.moved = true;
        places[drag.i].x = Math.min(Math.max(p.x, 0), width);
        places[drag.i].y = Math.min(Math.max(p.y, 0), height);
      }
      return;
    }
    if (pan && svg) {
      const box = svg.getBoundingClientRect();
      const s = Math.min(box.width / view.w, box.height / view.h);
      const dx = (e.clientX - pan.sx) / s;
      const dy = (e.clientY - pan.sy) / s;
      if (Math.abs(dx) + Math.abs(dy) > 2 / s) pan.moved = true;
      view = { ...view, x: pan.vx - dx, y: pan.vy - dy };
    }
  }

  function up() {
    if (drag) {
      if (drag.moved) edited = true;
      else select(drag.i);
      drag = null;
      return;
    }
    if (pan && !pan.moved) selected = -1;
    pan = null;
  }

  function colour(p: Place) {
    if (!p.keep) return 'dropped';
    if (p.single) return 'single';
    if (p.edge) return 'edge';
    if (p.alternatives.length) return 'spelling';
    return '';
  }
</script>

<div class="overlay" role="presentation">
  <div class="sheet" role="dialog" aria-modal="true" aria-label={t('mapimport.title')} tabindex="-1"
    onkeydown={(e) => e.key === 'Escape' && !busy && onclose(false)}>
    <header>
      <strong>{t('mapimport.title')}</strong>
      <span class="grow"></span>
      {#if !busy}
        <button class="icon-btn" onclick={() => onclose(false)} aria-label={t('chat.cancel')} title={t('mapimport.closeKeeps')}>×</button>
      {/if}
    </header>

    {#if !reading && !busy}
      <div class="start">
        <p>{t('mapimport.intro')}</p>
        <p class="hint">{t('mapimport.time')}</p>
        <input bind:this={input} type="file" accept="image/png,image/jpeg,image/webp" hidden
          onchange={(e) => pick(e.currentTarget.files?.[0])} />
        <button class="btn" onclick={() => input?.click()}>{t('mapimport.pick')}</button>
        {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
      </div>
    {:else}
      {#if busy && !complete}
        <div class="progress">
          <div class="bar"><div style:inline-size="{progress.total ? (100 * progress.done) / progress.total : 0}%"></div></div>
          <span class="hint">{t('mapimport.reading', { done: progress.done, total: progress.total, names: progress.names })}</span>
          <button class="btn small danger" onclick={() => ChatService.Abort()}>{t('chat.stop')}</button>
        </div>
      {:else if reading && !complete}
        <div class="progress">
          <span class="hint">{t('mapimport.partial', { done: reading.done, total: reading.total })}</span>
          {#if picture}
            <button class="btn small" onclick={read}>{t('mapimport.resume')}</button>
          {:else}
            <span class="hint">{t('mapimport.pickAgain')}</span>
            <button class="btn small ghost" onclick={() => input?.click()}>{t('mapimport.pick')}</button>
            <input bind:this={input} type="file" accept="image/png,image/jpeg,image/webp" hidden
              onchange={(e) => pick(e.currentTarget.files?.[0])} />
          {/if}
        </div>
      {/if}
      {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
      {#if complete}
        <div class="progress">
          {#if check}
            <span class="hint">
              {check === 'lore' ? t('mapimport.lore.running', checkProgress) : t('mapimport.sea.running', checkProgress)}
            </span>
            <button class="btn small danger" onclick={() => ChatService.Abort()}>{t('chat.stop')}</button>
          {:else}
            <button class="btn small ghost" disabled={busy} onclick={matchLore} title={t('mapimport.lore.hint')}>
              {t('mapimport.lore.run')}
            </button>
            <button class="btn small ghost" disabled={busy || !picture} onclick={suggestSea} title={t('mapimport.sea.hint')}>
              {t('mapimport.sea.run')}
            </button>
            {#if checkNote}<span class="hint">{checkNote}</span>{/if}
          {/if}
        </div>
      {/if}

      <div class="body">
        <div class="canvas">
          <svg bind:this={svg} viewBox="{view.x} {view.y} {view.w} {view.h}" role="presentation"
            class:panning={pan?.moved} onpointerdown={backgroundDown} onpointermove={move} onpointerup={up}>
            {#if picture}
              <image href={picture} x="0" y="0" width={width} height={height} />
            {:else}
              <rect x="0" y="0" width={width} height={height} class="paper" />
            {/if}
            {#each ways as w, i (i)}
              {@const a = places[w.a]}
              {@const b = places[w.b]}
              {#if a && b && w.keep && a.keep && b.keep}
                <line x1={a.x} y1={a.y} x2={b.x} y2={b.y} class="way" class:ferry={w.ferry} class:maybe={w.maybeSea && !w.ferry}
                  class:lit={w.a === selected || w.b === selected} stroke-width={r / 3} />
              {/if}
            {/each}
            {#each places as p, i (i)}
              <circle cx={p.x} cy={p.y} r={i === selected ? r * 1.5 : r} class="dot {colour(p)}" class:selected={i === selected}
                stroke-width={r / 3} role="button" tabindex="-1" aria-label={p.name}
                onpointerdown={(e) => placeDown(e, i)}
                onpointerenter={() => (hovered = i)}
                onpointerleave={() => hovered === i && (hovered = -1)} />
            {/each}
            {#each places as p, i (i)}
              {#if showNames || i === selected || i === hovered}
                <text x={p.x} y={p.y - r * 1.8} font-size={font} class="label" class:dropped={!p.keep}
                  stroke-width={font / 4}>{p.name}</text>
              {/if}
            {/each}
          </svg>
          <div class="zoom">
            <button class="icon-btn" onclick={() => zoom(1 / 1.3)} title={t('map.zoomIn')}>+</button>
            <button class="icon-btn" onclick={() => zoom(1.3)} title={t('map.zoomOut')}>−</button>
            <button class="icon-btn" onclick={fit} title={t('map.fit')}>⤢</button>
          </div>
          <div class="legend">
            <span><i class="dot-key"></i>{t('mapimport.flag.none')}</span>
            <span><i class="dot-key edge"></i>{t('mapimport.flag.edge')}</span>
            <span><i class="dot-key single"></i>{t('mapimport.flag.single')}</span>
            <span><i class="dot-key spelling"></i>{t('mapimport.flag.spelling')}</span>
            <label class="check"><input type="checkbox" bind:checked={showNames} />{t('mapimport.showNames')}</label>
          </div>
        </div>

        <aside>
          {#if current}
            <button class="btn small ghost back" onclick={() => (selected = -1)}>← {t('mapimport.allPlaces')}</button>
            <label class="field">
              <span class="label">{t('map.name')}</span>
              <input class="input" value={current.name} oninput={(e) => rename(selected, e.currentTarget.value)} />
            </label>
            {#if current.alternatives.length}
              <div class="alts">
                <span class="hint">{t('mapimport.alsoRead')}</span>
                {#each current.alternatives as alt (alt)}
                  <button class="btn small ghost" onclick={() => rename(selected, alt)}>{alt}</button>
                {/each}
              </div>
            {/if}
            {#if current.lore}
              <div class="lore">
                <span class="label">{t('mapimport.lore.from', { title: current.lore.title })}</span>
                {#if current.lore.gist}<p class="hint">{current.lore.gist}</p>{/if}
                <button class="btn small ghost" onclick={() => {
                  places[selected].lore = null;
                  edited = true;
                }}>{t('mapimport.lore.unlink')}</button>
              </div>
            {/if}
            {#if current.edge}<p class="hint flag edge">{t('mapimport.why.edge')}</p>{/if}
            {#if current.single}<p class="hint flag single">{t('mapimport.why.single')}</p>{/if}
            <button class="btn small" class:danger={current.keep} onclick={() => toggleKeep(selected)}>
              {current.keep ? t('mapimport.drop') : t('mapimport.keep')}
            </button>

            <h3>{t('mapimport.ways')}</h3>
            {#each mine as { w, i } (i)}
              {@const other = places[w.a === selected ? w.b : w.a]}
              {#if w.maybeSea && !w.ferry && w.keep}
                <div class="sea-ask">
                  <span class="hint">{t('mapimport.sea.maybe')}</span>
                  <button class="btn small" onclick={() => judgeSea(i, true)}>{t('mapimport.sea.yes')}</button>
                  <button class="btn small ghost" onclick={() => judgeSea(i, false)}>{t('mapimport.sea.no')}</button>
                </div>
              {/if}
              <div class="way-row" class:off={!w.keep || !other.keep}>
                <button class="link" onclick={() => focus(w.a === selected ? w.b : w.a)}>{other.name}</button>
                <span class="hint">{shortDuration(minutes(w))}</span>
                <label class="check" title={t('mapimport.ferryHint')}>
                  <input type="checkbox" checked={w.ferry} onchange={(e) => setWay(i, { ferry: e.currentTarget.checked })} />
                  {t('mapimport.ferry')}
                </label>
                <button class="icon-btn" onclick={() => setWay(i, { keep: !w.keep })}
                  title={w.keep ? t('mapimport.removeWay') : t('mapimport.restoreWay')}>{w.keep ? '×' : '↺'}</button>
              </div>
            {:else}
              <p class="hint">{t('mapimport.noWays')}</p>
            {/each}
            {#if current.keep && linkable.length}
              <div class="row">
                <select class="input" bind:value={linkTo}>
                  <option value={-1}>{t('mapimport.linkTo')}</option>
                  {#each linkable as { p, i } (i)}<option value={i}>{p.name}</option>{/each}
                </select>
                <button class="btn small ghost" disabled={linkTo < 0} onclick={addWay}>{t('mapimport.addWay')}</button>
              </div>
            {/if}
          {:else}
            {#if maybeSea.length}
              <h3>{t('mapimport.sea.list', { n: maybeSea.length })}</h3>
              <ul class="list sea-list">
                {#each maybeSea as { w, i } (i)}
                  <li class="sea-item">
                    <button class="item" onclick={() => focus(w.a)}>{places[w.a].name} – {places[w.b].name}</button>
                    <button class="icon-btn" title={t('mapimport.sea.yes')} onclick={() => judgeSea(i, true)}>⛵</button>
                    <button class="icon-btn" title={t('mapimport.sea.no')} onclick={() => judgeSea(i, false)}>×</button>
                  </li>
                {/each}
              </ul>
            {/if}
            <input class="input" placeholder={t('mapimport.filter')} bind:value={filter} />
            <ul class="list">
              {#each listed as { p, i } (i)}
                <li>
                  <button class="item" class:dropped={!p.keep} onclick={() => focus(i)}>
                    <i class="dot-key {colour(p)}"></i>
                    <span>{p.name}</span>
                    {#if p.lore}<span class="badge" title={p.lore.title}>{t('mapimport.lore.badge')}</span>{/if}
                  </button>
                </li>
              {/each}
            </ul>
          {/if}
        </aside>
      </div>

      <footer>
        <span class="hint">{t('mapimport.counts', { places: kept, ways: keptWays })}</span>
        <label class="field inline" title={t('mapimport.hoursHint')}>
          <span class="label">{t('mapimport.hours')}</span>
          <input class="input hours" type="number" min="1" max="2000" bind:value={hoursAcross} />
        </label>
        <label class="check" title={t('mapimport.moveHint')}>
          <input type="checkbox" bind:checked={moveExisting} />{t('mapimport.move')}
        </label>
        <label class="check" title={t('mapimport.pictureHint')}>
          <input type="checkbox" bind:checked={keepPicture} />{t('mapimport.picture')}
        </label>
        <span class="grow"></span>
        <button class="btn small ghost" disabled={busy} onclick={discard}>{t('mapimport.discard')}</button>
        <button class="btn small" disabled={busy || !complete || kept === 0} onclick={apply}
          title={complete ? '' : t('mapimport.finishFirst')}>{t('mapimport.apply', { n: kept })}</button>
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
    inline-size: min(96rem, 96vw);
    block-size: min(60rem, 94vh);
    padding: 0.9rem 1rem;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--bg);
  }

  header,
  footer,
  .progress,
  .row,
  .alts {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    flex-wrap: wrap;
  }

  .grow {
    flex: 1;
  }

  .start {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.6rem;
    max-inline-size: 40rem;
  }

  .bar {
    inline-size: 12rem;
    block-size: 6px;
    border-radius: 3px;
    background: var(--bg-raised);
    overflow: hidden;
  }

  .bar > div {
    block-size: 100%;
    background: var(--accent);
    transition: inline-size 0.3s;
  }

  .body {
    flex: 1;
    min-block-size: 0;
    display: grid;
    grid-template-columns: 1fr 20rem;
    gap: 0.8rem;
  }

  .canvas {
    position: relative;
    min-block-size: 0;
    border: 1px solid var(--border);
    border-radius: 8px;
    overflow: hidden;
    background: var(--bg-raised);
  }

  svg {
    display: block;
    inline-size: 100%;
    block-size: 100%;
    cursor: grab;
    touch-action: none;
  }

  svg.panning {
    cursor: grabbing;
  }

  .paper {
    fill: var(--bg-input);
  }

  .way {
    stroke: var(--accent);
    stroke-opacity: 0.55;
  }

  .way.lit {
    stroke-opacity: 1;
  }

  .way.ferry {
    stroke-dasharray: 6 4;
  }

  .dot {
    fill: var(--ok);
    stroke: var(--bg);
    cursor: pointer;
  }

  .dot.edge,
  .dot-key.edge {
    fill: #e0a33a;
    background: #e0a33a;
  }

  .dot.single,
  .dot-key.single {
    fill: var(--bad);
    background: var(--bad);
  }

  .dot.spelling,
  .dot-key.spelling {
    fill: #5b8def;
    background: #5b8def;
  }

  .dot.dropped,
  .dot-key.dropped {
    fill: var(--fg-faint);
    background: var(--fg-faint);
    opacity: 0.6;
  }

  .dot.selected {
    stroke: var(--fg);
  }

  .label {
    fill: var(--fg);
    stroke: var(--bg);
    paint-order: stroke;
    text-anchor: middle;
    pointer-events: none;
  }

  .label.dropped {
    text-decoration: line-through;
    fill: var(--fg-muted);
  }

  .zoom {
    position: absolute;
    inset-block-start: 0.5rem;
    inset-inline-end: 0.5rem;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }

  .legend {
    position: absolute;
    inset-block-end: 0.5rem;
    inset-inline-start: 0.5rem;
    display: flex;
    flex-wrap: wrap;
    gap: 0.8rem;
    padding: 0.3rem 0.6rem;
    border-radius: 6px;
    background: color-mix(in srgb, var(--bg) 85%, transparent);
    font-size: 0.8rem;
  }

  .legend span,
  .item {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
  }

  .dot-key {
    display: inline-block;
    inline-size: 0.65rem;
    block-size: 0.65rem;
    border-radius: 50%;
    background: var(--ok);
    flex: none;
  }

  aside {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    min-block-size: 0;
    overflow-y: auto;
  }

  .back {
    align-self: flex-start;
  }

  .list {
    list-style: none;
    margin: 0;
    padding: 0;
    overflow-y: auto;
  }

  .item {
    inline-size: 100%;
    padding: 0.25rem 0.4rem;
    border: none;
    border-radius: 4px;
    background: none;
    color: var(--fg);
    text-align: start;
    cursor: pointer;
  }

  .item:hover {
    background: var(--bg-raised);
  }

  .item.dropped span {
    text-decoration: line-through;
    color: var(--fg-muted);
  }

  .flag {
    margin: 0;
    padding-inline-start: 0.5rem;
    border-inline-start: 3px solid var(--border);
  }

  .flag.edge {
    border-color: #e0a33a;
  }

  .flag.single {
    border-color: var(--bad);
  }

  .way-row {
    display: grid;
    grid-template-columns: 1fr auto auto auto;
    align-items: center;
    gap: 0.4rem;
  }

  .way-row.off .link {
    text-decoration: line-through;
    color: var(--fg-muted);
  }

  .link {
    padding: 0;
    border: none;
    background: none;
    color: var(--fg);
    text-align: start;
    cursor: pointer;
  }

  .check {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
  }

  .field.inline {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
  }

  .hours {
    inline-size: 5rem;
  }

  h3 {
    margin: 0.6rem 0 0;
    font-size: 0.9rem;
  }

  @media (max-width: 720px) {
    .body {
      grid-template-columns: 1fr;
      grid-template-rows: 1fr 14rem;
    }
  }

  .way.maybe {
    stroke: #e0a33a;
    stroke-opacity: 1;
    stroke-dasharray: 10 6;
  }

  .lore {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    padding: 0.4rem 0.5rem;
    border-inline-start: 3px solid var(--ok);
    background: var(--bg-raised);
    border-radius: 4px;
  }

  .lore p {
    margin: 0;
  }

  .sea-ask,
  .sea-item {
    display: flex;
    align-items: center;
    gap: 0.4rem;
  }

  .sea-item .item {
    flex: 1;
  }

  .sea-list {
    max-block-size: 12rem;
    flex: none;
  }

  .badge {
    margin-inline-start: auto;
    padding: 0 0.35rem;
    border-radius: 999px;
    font-size: 0.7rem;
    background: color-mix(in srgb, var(--ok) 25%, transparent);
    color: var(--fg-muted);
  }
</style>
