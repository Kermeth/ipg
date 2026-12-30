<script lang="ts">
  // The selected place: its name and description, what it is inside, who is there and the ways
  // on. Map.svelte makes it anew for each place, so its fields start from what is stored.
  import { untrack } from 'svelte';
  import { ask } from './asking.svelte';
  import { ChatService, MapService } from '../../bindings/ipg/internal/app';
  import type { MapView, CastEntry } from '../../bindings/ipg/internal/app/models';
  import type { Location, Connection } from '../../bindings/ipg/internal/store/models';
  import Avatar from './Avatar.svelte';
  import BackdropPicker from './BackdropPicker.svelte';
  import Companions from './Companions.svelte';
  import { t } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import { chain, holdersFor } from './mapview';

  let { worldId, map, current, canSee, act, dirty = $bindable(), onselect, onopen, onremove, oninvent, onrefresh, onplay, onerror }: {
    worldId: string;
    map: MapView;
    current: Location;
    canSee: boolean;
    act: (call: () => Promise<MapView>) => Promise<void>;
    dirty: boolean;
    onselect: (id: string) => void;
    onopen: (id: string) => void;
    onremove: () => void;
    /** Makes the place's inside from an idea. */
    oninvent: (id: string) => void;
    onrefresh: () => void;
    onplay: () => void;
    onerror: (code: string) => void;
  } = $props();

  let name = $state(untrack(() => current.name));
  let description = $state(untrack(() => current.description));
  // The place's named parts, edited as one comma-separated line.
  let spots = $state(untrack(() => (current.spots ?? []).join(', ')));
  const spotList = (s: string) => s.split(',').map((x) => x.trim()).filter(Boolean);
  let linkTo = $state('');
  let linkMinutes = $state(10);
  let placeWho = $state('');
  let going = $state<string[]>([]);

  const spotsDirty = $derived(spotList(spots).join('|') !== (current.spots ?? []).join('|'));
  $effect(() => {
    dirty = name !== current.name || description !== current.description || spotsDirty;
  });

  const byId = $derived(new Map((map.locations ?? []).map((l) => [l.id, l])));
  const characters = $derived(map.characters ?? []);
  const present = $derived(characters.filter((c) => c.present));
  const here = $derived(characters.filter((c) => c.locationId === current.id));
  const placeable = $derived(characters.filter((c) => !c.isPlayer && c.locationId !== current.id));
  const holds = $derived((map.locations ?? []).some((l) => l.parentId === current.id));
  const links = $derived(
    (map.connections ?? [])
      .filter((c) => c.a === current.id || c.b === current.id)
      .map((c) => ({ conn: c, other: byId.get(c.a === current.id ? c.b : c.a) }))
      .filter((l) => l.other),
  );
  // Places on this map first, then the one it is in and those inside it, then the rest.
  const linkable = $derived.by(() => {
    const rank = (l: Location) =>
      l.parentId === current.parentId ? 0 : l.id === current.parentId || l.parentId === current.id ? 1 : 2;
    return (map.locations ?? [])
      .filter((l) => l.id !== current.id && !links.some((x) => x.other?.id === l.id))
      .sort((a, b) => rank(a) - rank(b));
  });
  const insideOptions = $derived.by(() => {
    const now = byId.get(current.parentId);
    return [...(now ? [now] : []), ...holdersFor(byId, current.id)];
  });

  /** A name with what the place lies in, as the lists span every map. */
  function fullName(l: Location): string {
    const held = chain(byId, l.id).slice(1).map((id) => byId.get(id)!.name);
    return held.length ? `${l.name} — ${held.join(', ')}` : l.name;
  }

  function wayName(l: Location): string {
    if (l.id === current.parentId) return t('map.wayOut', { name: l.name });
    if (l.parentId === current.id) return t('map.wayIn', { name: l.name });
    return l.parentId === current.parentId ? l.name : fullName(l);
  }

  async function moveInside(parentId: string) {
    const id = current.id;
    await act(() => MapService.SetParent(worldId, id, parentId));
    // It is on another map now: follow it there.
    onselect('');
    onselect(id);
  }

  // A description or spots written in the background while the panel is open show in it, unless
  // the user has begun their own: a blank field left over them would look like an edit, and
  // saving it would wipe them.
  let was = untrack(() => ({ description: current.description, spots: (current.spots ?? []).join(', ') }));
  $effect(() => {
    const now = { description: current.description, spots: (current.spots ?? []).join(', ') };
    untrack(() => {
      if (description === was.description) description = now.description;
      if (spots === was.spots) spots = now.spots;
      was = now;
    });
  });

  // What the place's backdrop suggests (ChatService.ReadBackdrop), or the story and the user's
  // wish (DescribePlace); each part goes into the fields, saved as any edit is.
  let suggestion = $state<{ from: 'backdrop' | 'story'; description: string; indoors: boolean; spots: string[] } | null>(null);
  let suggesting = $state<'' | 'backdrop' | 'story'>('');
  let wish = $state('');

  async function suggest(from: 'backdrop' | 'story') {
    if (suggesting) return;
    suggesting = from;
    onerror('');
    try {
      const r = await (from === 'story'
        ? ChatService.DescribePlace(current.id, description, wish)
        : ChatService.ReadBackdrop(current.id));
      suggestion = { from, description: r.description, indoors: r.indoors, spots: r.spots ?? [] };
    } catch (e) {
      onerror(codeOf(e));
    } finally {
      suggesting = '';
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

  async function save() {
    const id = current.id;
    const changedSpots = spotsDirty;
    await act(() => MapService.UpdateLocation(worldId, id, name, description));
    if (changedSpots) await act(() => MapService.SetSpots(worldId, id, spotList(spots)));
    spots = (current.spots ?? []).join(', ');
  }

  async function link() {
    if (!linkTo) return;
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
    try {
      await ChatService.Travel(worldId, current.id, going);
      onplay();
    } catch (e) {
      onerror(codeOf(e));
    }
  }
</script>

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
<div class="row describe">
    <input class="input" bind:value={wish} maxlength="800" placeholder={t('map.describe.wish')} aria-label={t('map.describe.wish')}
      onkeydown={(e) => { if (e.key === 'Enter' && !e.isComposing) void suggest('story'); }} />
    <button class="btn small ghost" disabled={!!suggesting} onclick={() => suggest('story')} title={t('map.describe.hint')}>
      ✨ {suggesting === 'story' ? t('map.describe.working') : t(description.trim() ? 'map.describe.rework' : 'map.describe')}
    </button>
</div>
{#if suggestion?.from === 'story'}{@render suggested()}{/if}
{#if current.loreEntryId}<p class="hint">{t('map.fromLore')}</p>{/if}
<label class="check" title={t('map.indoorsHint')}>
    <input type="checkbox" checked={current.indoors}
      onchange={(e) => act(() => MapService.SetIndoors(worldId, current.id, (e.currentTarget as HTMLInputElement).checked))} />
    {t('map.indoors')}
</label>
<BackdropPicker place={current} onchange={onrefresh} />
{#if canSee && current.hasBackdrop}
    <div class="row">
      <button class="btn small ghost" disabled={!!suggesting} onclick={() => suggest('backdrop')} title={t('map.backdrop.readHint')}>
        {suggesting === 'backdrop' ? t('map.backdrop.reading') : t('map.backdrop.read')}
      </button>
    </div>
{/if}
{#if suggestion?.from === 'backdrop'}{@render suggested()}{/if}
{#snippet suggested()}
  {#if suggestion}
    <div class="suggestion">
      <span class="label">{t(suggestion.from === 'story' ? 'map.describe.suggests' : 'map.backdrop.suggests')}</span>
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
{/snippet}
<div class="row">
    <button class="btn small" disabled={!dirty} onclick={save}>{t('map.save')}</button>
    {#if current.id !== map.hereId}
      <button class="btn small ghost" disabled={dirty} onclick={travelHere}>
        {map.hereId ? t('map.goHere') : t('map.startHere')}
      </button>
    {:else}
      <span class="hint">{t('map.youAreHere')}</span>
    {/if}
    <button class="btn small ghost" onclick={() => onopen(current.id)}>{holds ? t('map.openMap') : t('map.makeMap')}</button>
    <button class="btn small ghost" disabled={dirty} onclick={() => oninvent(current.id)}>✨ {t('invent.inside')}</button>
</div>
{#if map.hereId && current.id !== map.hereId}<Companions {present} bind:going />{/if}

{#if insideOptions.length || current.parentId}
    <label class="field" title={t('map.insideHint')}>
      <span class="label">{t('map.inside')}</span>
      <select class="input" value={current.parentId} disabled={dirty}
        onchange={(e) => moveInside(e.currentTarget.value)}>
        <option value="">{t('map.insideNothing')}</option>
        {#each insideOptions as p (p.id)}
          <option value={p.id}>{fullName(p)}</option>
        {/each}
      </select>
    </label>
{/if}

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
        onclick={() => place(placeable.find((c) => c.id === placeWho), current.id)}>{t('map.put')}</button>
    </div>
{/if}

<h3>{t('map.ways')}</h3>
{#each links as l (l.conn.a + l.conn.b)}
    <div class="way-row">
      <button class="link grow" onclick={() => onselect(l.other!.id)}>{wayName(l.other!)}</button>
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
          <option value={l.id}>{wayName(l)}</option>
        {/each}
      </select>
      <input class="input mins-in" type="number" min="0" bind:value={linkMinutes} aria-label={t('map.minutes')} />
      <span class="hint">min</span>
      <button class="btn small ghost" disabled={!linkTo} onclick={link}>{t('map.connect')}</button>
    </div>
{/if}

<button class="btn small danger delete" title={`${t('map.delete')} (${t('map.deleteKey')})`} onclick={onremove}>{t('map.delete')}</button>

<style>
  h3 {
    margin: 0.6rem 0 0;
    font-size: 0.75rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--fg-faint);
  }

  .check {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    font-size: 0.85rem;
    cursor: pointer;
  }

  .row,
  .way-row,
  .person {
    display: flex;
    align-items: center;
    gap: 0.4rem;
  }

  /* A picker and its button share a row while they fit, else the button goes under. */
  .row {
    flex-wrap: wrap;
  }

  .row select {
    flex: 1 1 10rem;
    min-inline-size: 0;
  }

  .describe {
    flex-wrap: nowrap;
  }

  .describe .input {
    flex: 1;
    min-inline-size: 0;
  }

  .describe .btn {
    flex: none;
  }

  .mins-in {
    inline-size: 4.5rem;
  }

  .delete {
    align-self: flex-start;
    margin-block-start: 1rem;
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

  .grow {
    flex: 1;
    min-inline-size: 0;
  }

  .person {
    font-size: 0.9rem;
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
</style>
