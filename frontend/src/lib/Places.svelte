<script lang="ts">
  import { PlaceService } from '../../bindings/ipg';
  import type { PlaceView, PlaceEntry } from '../../bindings/ipg/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  let { campaignId }: { campaignId: string } = $props();

  let view = $state<PlaceView | null>(null);
  let errorCode = $state('');

  // Editing one place at a time, in place. A place is a name, a paragraph and a handful of
  // conditions; a separate editor screen for that would be more navigation than content.
  let editing = $state('');
  let name = $state('');
  let description = $state('');
  let parentId = $state('');

  // The condition being added, and to which place.
  let addingTo = $state('');
  let conditionSlug = $state('');

  // The link being written, and from where.
  let linkingFrom = $state('');
  let linkTo = $state('');
  let linkTravel = $state('');

  const places = $derived(view?.places ?? []);
  const slugs = $derived(view?.conditionSlugs ?? []);

  $effect(() => {
    const id = campaignId;
    void refresh(id);
  });

  async function refresh(id = campaignId) {
    try {
      view = await PlaceService.View(id);
      errorCode = '';
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  function startNew() {
    editing = 'new';
    name = '';
    description = '';
    parentId = '';
  }

  function startEditing(place: PlaceEntry) {
    editing = place.id;
    name = place.name;
    description = place.description;
    parentId = place.parentId;
  }

  async function save() {
    if (!name.trim()) return;
    errorCode = '';
    try {
      await PlaceService.Save({
        campaignId,
        id: editing === 'new' ? '' : editing,
        name,
        description,
        parentId,
      });
      editing = '';
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
  }

  async function remove(place: PlaceEntry) {
    if (!confirm(t('places.confirmDelete', { name: place.name }))) return;
    errorCode = '';
    try {
      await PlaceService.Delete(campaignId, place.id);
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
  }

  async function addCondition(placeId: string) {
    if (!conditionSlug) return;
    errorCode = '';
    try {
      // Polarity is only consulted for a slug the catalog does not know, and the picker only
      // offers ones it does — so the catalog supplies it, as it does everywhere else.
      await PlaceService.SetCondition({ campaignId, placeId, slug: conditionSlug, polarity: -1 });
      addingTo = '';
      conditionSlug = '';
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
  }

  async function clearCondition(placeId: string, slug: string) {
    errorCode = '';
    try {
      await PlaceService.ClearCondition({ campaignId, placeId, slug, polarity: 0 });
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
  }

  async function saveLink(fromId: string) {
    if (!linkTo) return;
    errorCode = '';
    try {
      await PlaceService.Link({ campaignId, fromId, toId: linkTo, travel: linkTravel });
      linkingFrom = '';
      linkTo = '';
      linkTravel = '';
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
  }

  async function clearLink(fromId: string, toId: string) {
    errorCode = '';
    try {
      await PlaceService.Link({ campaignId, fromId, toId, travel: '' });
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
  }

  function labelFor(slug: string): string {
    const key = `placeCondition.${slug}`;
    const label = t(key);
    return label === key ? slug : label;
  }
</script>

<section class="places">
  <header>
    <div>
      <h2>{t('places.title')}</h2>
      <p class="hint">{t('places.hint')}</p>
    </div>
    <button onclick={startNew}>{t('places.new')}</button>
  </header>

  {#if errorCode}
    <p class="error">{tError(errorCode)}</p>
  {/if}

  {#if editing === 'new'}
    <form class="editor" onsubmit={(e) => { e.preventDefault(); save(); }}>
      <label>
        {t('places.name')}
        <input bind:value={name} placeholder={t('places.namePlaceholder')} />
      </label>
      <label>
        {t('places.description')}
        <textarea bind:value={description} rows="2" placeholder={t('places.descriptionPlaceholder')}
        ></textarea>
      </label>
      <div class="row">
        <button type="submit" disabled={!name.trim()}>{t('places.save')}</button>
        <button type="button" class="link" onclick={() => (editing = '')}>{t('cast.cancel')}</button>
      </div>
    </form>
  {/if}

  {#if places.length === 0}
    <p class="empty">{t('places.empty')}</p>
  {/if}

  <ul class="list">
    {#each places as place (place.id)}
      <li class:here={place.id === view?.here}>
        {#if editing === place.id}
          <form class="editor" onsubmit={(e) => { e.preventDefault(); save(); }}>
            <label>
              {t('places.name')}
              <input bind:value={name} />
            </label>
            <label>
              {t('places.description')}
              <textarea bind:value={description} rows="2"></textarea>
            </label>
            <label>
              {t('places.parent')}
              <select bind:value={parentId}>
                <option value="">{t('places.noParent')}</option>
                {#each places.filter((p) => p.id !== place.id) as other (other.id)}
                  <option value={other.id}>{other.name}</option>
                {/each}
              </select>
            </label>
            <div class="row">
              <button type="submit" disabled={!name.trim()}>{t('places.save')}</button>
              <button type="button" class="link" onclick={() => (editing = '')}>
                {t('cast.cancel')}
              </button>
            </div>
          </form>
        {:else}
          <div class="head">
            <h3>{place.name}</h3>
            {#if place.id === view?.here}
              <span class="badge">{t('places.here')}</span>
            {/if}
            {#if place.ephemeral}
              <!-- The story invented this one. Same flag and the same meaning as a walk-on's. -->
              <span class="badge faint">{t('places.invented')}</span>
            {/if}
            <div class="tools">
              <button class="link" onclick={() => startEditing(place)}>{t('cast.edit')}</button>
              <button class="link" onclick={() => remove(place)}>{t('cast.delete')}</button>
            </div>
          </div>
          {#if place.description}
            <p class="desc">{place.description}</p>
          {/if}

          <div class="tags">
            {#each place.conditions ?? [] as tag (tag.slug)}
              <button
                class="tag"
                class:bad={tag.polarity < 0}
                onclick={() => clearCondition(place.id, tag.slug)}
                title={t('places.clearCondition')}
              >
                {tag.label || tag.slug} ×
              </button>
            {/each}
            {#if addingTo === place.id}
              <select bind:value={conditionSlug} onchange={() => addCondition(place.id)}>
                <option value="">{t('places.pickCondition')}</option>
                {#each slugs as slug (slug)}
                  <option value={slug}>{labelFor(slug)}</option>
                {/each}
              </select>
            {:else}
              <button class="link" onclick={() => { addingTo = place.id; conditionSlug = ''; }}>
                {t('places.addCondition')}
              </button>
            {/if}
          </div>

          <ul class="links">
            {#each place.links ?? [] as link (link.toId)}
              <li>
                <span>{link.travel} → {link.toName}</span>
                <button class="link" onclick={() => clearLink(place.id, link.toId)}>
                  {t('places.unlink')}
                </button>
              </li>
            {/each}
          </ul>
          {#if linkingFrom === place.id}
            <form class="linker" onsubmit={(e) => { e.preventDefault(); saveLink(place.id); }}>
              <input bind:value={linkTravel} placeholder={t('places.travelPlaceholder')} />
              <select bind:value={linkTo}>
                <option value="">{t('places.pickDestination')}</option>
                {#each places.filter((p) => p.id !== place.id) as other (other.id)}
                  <option value={other.id}>{other.name}</option>
                {/each}
              </select>
              <button type="submit" disabled={!linkTo}>{t('places.save')}</button>
              <button type="button" class="link" onclick={() => (linkingFrom = '')}>
                {t('cast.cancel')}
              </button>
            </form>
          {:else if places.length > 1}
            <button class="link" onclick={() => { linkingFrom = place.id; linkTo = ''; linkTravel = ''; }}>
              {t('places.addLink')}
            </button>
          {/if}
        {/if}
      </li>
    {/each}
  </ul>

  <p class="hint">{t('places.linkHint')}</p>
</section>

<style>
  .places { display: flex; flex-direction: column; gap: 0.9rem; max-inline-size: 44rem; }

  header { display: flex; align-items: start; justify-content: space-between; gap: 1rem; }
  h2 { margin: 0; font-size: 1.1rem; }
  h3 { margin: 0; font-size: 0.98rem; }

  .hint { margin: 0.15rem 0 0; font-size: 0.8rem; color: var(--fg-faint); }
  .error { margin: 0; color: var(--bad); font-size: 0.9rem; }
  .empty { margin: 0; color: var(--fg-muted); font-size: 0.92rem; }

  .list { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 0.6rem; }

  .list > li {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    padding: 0.7rem 0.85rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .list > li.here { border-color: color-mix(in srgb, var(--accent) 55%, var(--border)); }

  .head { display: flex; align-items: baseline; gap: 0.5rem; flex-wrap: wrap; }
  .head .tools { margin-inline-start: auto; display: flex; gap: 0.6rem; }

  .badge {
    padding: 0.05rem 0.45rem;
    border-radius: 999px;
    background: color-mix(in srgb, var(--accent) 22%, transparent);
    font-size: 0.68rem;
    font-weight: 700;
    letter-spacing: 0.05em;
    text-transform: uppercase;
  }
  .badge.faint { background: none; border: 1px solid var(--border); color: var(--fg-faint); }

  .desc { margin: 0; font-size: 0.88rem; color: var(--fg-muted); line-height: 1.5; }

  .tags { display: flex; flex-wrap: wrap; align-items: center; gap: 0.35rem; }

  .tag {
    padding: 0.05rem 0.45rem;
    border: 1px solid color-mix(in srgb, var(--accent) 30%, var(--border));
    border-radius: 999px;
    background: none;
    color: var(--fg-muted);
    font: inherit;
    font-size: 0.74rem;
    cursor: pointer;
  }
  .tag.bad {
    border-color: color-mix(in srgb, var(--bad) 40%, var(--border));
    color: color-mix(in srgb, var(--bad) 80%, var(--fg-muted));
  }

  .links { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 0.2rem; }
  .links li { display: flex; align-items: baseline; gap: 0.5rem; font-size: 0.84rem; color: var(--fg-muted); }

  .editor, .linker { display: flex; flex-direction: column; gap: 0.5rem; }
  .linker { flex-direction: row; flex-wrap: wrap; align-items: center; }

  label { display: flex; flex-direction: column; gap: 0.25rem; font-size: 0.8rem; color: var(--fg-muted); }

  .row { display: flex; align-items: center; gap: 0.6rem; }

  input, textarea, select {
    inline-size: 100%;
    padding-block: 0.4rem;
    padding-inline: 0.6rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
    font-size: 0.9rem;
  }
  .linker input { inline-size: auto; flex: 1; min-inline-size: 10rem; }
  .linker select { inline-size: auto; }

  button {
    padding-block: 0.4rem;
    padding-inline: 0.9rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: var(--accent);
    color: var(--accent-fg);
    font: inherit;
    font-size: 0.88rem;
    font-weight: 600;
    cursor: pointer;
  }
  button:disabled { opacity: 0.55; cursor: default; }

  button.link {
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg-muted);
    font-weight: 400;
    font-size: 0.78rem;
    text-decoration: underline;
  }
</style>
