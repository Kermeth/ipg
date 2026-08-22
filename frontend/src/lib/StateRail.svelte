<script lang="ts">
  import type { CastEntry } from '../../bindings/ipg/models';
  import type { Scene, Place } from '../../bindings/ipg/internal/store/models';
  import { Scope, type Tag } from '../../bindings/ipg/internal/rules/models';
  import { t } from './i18n/index.svelte';
  import Avatar from './Avatar.svelte';
  import FightBoard from './FightBoard.svelte';

  // Every tag, disposition and scene title the engine runs on used to be reachable only by
  // leaving the Play tab, so the mechanical half of the game was invisible in the one place
  // it was actually happening.
  let {
    cast,
    scene,
    turnCounter,
    place = undefined,
    knownPlaces = [],
    campaignId,
    round = 0,
    onAim = undefined,
    onTravel = undefined,
    onFightChange = undefined,
  }: {
    campaignId: string;
    // Bumped after every turn, so the board reloads when a round resolves.
    round?: number;
    cast: CastEntry[];
    scene: Scene | undefined;
    turnCounter: number;
    // Where the scene is. Undefined or unnamed means nowhere — the ordinary state of a
    // campaign that does not use places, and of every scene recorded before they existed.
    place?: Place | undefined;
    knownPlaces?: Place[];
    onAim?: ((name: string) => void) | undefined;
    onTravel?: ((placeId: string) => void) | undefined;
    onFightChange?: (() => void) | undefined;
  } = $props();

  // Everywhere except here. Not filtered by link: a missing link means "tell me how", not
  // "you cannot", so hiding unlinked places would turn a note about a journey into a wall.
  const elsewhere = $derived(knownPlaces.filter((p) => p.id !== place?.id));
  let going = $state(false);

  const you = $derived(cast.find((c) => c.kind === 'pc'));
  // Present is the backend's approximation — spoke in this scene, or was named by it — and
  // deliberately the same one the Narrator's pressures use. A rail that disagreed with the
  // prompt about who is in the room would be worse than no rail.
  const here = $derived(cast.filter((c) => c.kind !== 'pc' && c.present));

  // Same split as the character sheet: what a character IS, and what has happened to them.
  const traits = $derived((you?.tags ?? []).filter((tg) => tg.scope === Scope.ScopePermanent));
  const conditions = $derived((you?.tags ?? []).filter((tg) => tg.scope !== Scope.ScopePermanent));

  // Only what has happened to someone. Their permanent traits are who they are, and the rail
  // is about the state of a scene rather than a cast list.
  function conditionsOf(entry: CastEntry): Tag[] {
    return (entry.tags ?? []).filter((tg) => tg.scope !== Scope.ScopePermanent);
  }

  function dispositionOf(entry: CastEntry): string {
    const n = Math.max(-3, Math.min(3, entry.disposition ?? 0));
    return t(`disposition.${n}`);
  }
</script>

<aside class="rail">
  <section class="block">
    <h3>{scene?.title || t('rail.untitled')}</h3>
    {#if place?.name}
      <p class="place">{place.name}</p>
    {/if}
    <p class="meta">{t('rail.turn', { n: turnCounter })}</p>

    {#if onTravel && elsewhere.length > 0}
      {#if going}
        <select
          onchange={(e) => {
            const id = (e.currentTarget as HTMLSelectElement).value;
            going = false;
            if (id) onTravel(id);
          }}
        >
          <option value="">{t('rail.pickPlace')}</option>
          {#each elsewhere as p (p.id)}
            <option value={p.id}>{p.name}</option>
          {/each}
        </select>
      {:else}
        <button class="go" onclick={() => (going = true)}>{t('rail.goTo')}</button>
      {/if}
    {/if}
  </section>

  <section class="block">
    <FightBoard {campaignId} {cast} {round} onChange={onFightChange} />
  </section>

  <section class="block">
    <h4>{t('rail.here')}</h4>
    {#if here.length === 0}
      <p class="meta">{t('rail.nobody')}</p>
    {:else}
      <ul class="people">
        {#each here as person (person.id)}
          <li>
            <Avatar
              characterId={person.id}
              version={person.portraitVersion}
              name={person.name}
              size="sm"
              onclick={onAim ? () => onAim(person.name) : undefined}
            />
            <div class="who">
              <span class="name">{person.name}</span>
              <span class="meta">{dispositionOf(person)}</span>
              {#each conditionsOf(person) as tag (tag.slug)}
                <span class="tag" class:bad={tag.polarity < 0}>{tag.label || tag.slug}</span>
              {/each}
            </div>
          </li>
        {/each}
      </ul>
    {/if}
  </section>

  <section class="block">
    <h4>{t('rail.you')}</h4>
    <p class="sub">{t('sheet.traits')}</p>
    {#if traits.length === 0}
      <p class="meta">{t('sheet.noTraits')}</p>
    {:else}
      <div class="tags">
        {#each traits as tag (tag.slug)}
          <span class="tag" class:bad={tag.polarity < 0}>{tag.label || tag.slug}</span>
        {/each}
      </div>
    {/if}

    <p class="sub">{t('sheet.conditions')}</p>
    {#if conditions.length === 0}
      <p class="meta">{t('rail.noConditions')}</p>
    {:else}
      <div class="tags">
        {#each conditions as tag (tag.slug)}
          <span class="tag" class:bad={tag.polarity < 0} title={t(`scope.${tag.scope}`)}>
            {tag.label || tag.slug}
            <span class="scope">{t(`scope.${tag.scope}`)}</span>
          </span>
        {/each}
      </div>
    {/if}
  </section>
</aside>

<style>
  .rail {
    inline-size: 15rem;
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 0.9rem;
    overflow-y: auto;
    padding: 0.9rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
    font-size: 0.84rem;
    --wails-draggable: no-drag;
  }

  .block { display: flex; flex-direction: column; gap: 0.4rem; }

  h3 { margin: 0; font-size: 0.95rem; line-height: 1.3; }

  h4 {
    margin: 0;
    font-size: 0.7rem;
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .place { margin: 0; font-size: 0.82rem; color: var(--fg-muted); }
  .sub { margin: 0.2rem 0 0; font-size: 0.75rem; color: var(--fg-muted); }

  .go {
    align-self: flex-start;
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg-muted);
    font: inherit;
    font-size: 0.76rem;
    text-decoration: underline;
    cursor: pointer;
  }

  select {
    inline-size: 100%;
    padding-block: 0.3rem;
    padding-inline: 0.4rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
    font-size: 0.8rem;
  }
  .meta { margin: 0; font-size: 0.76rem; color: var(--fg-faint); }

  .people { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 0.6rem; }
  .people li { display: flex; gap: 0.5rem; align-items: start; }

  .who { display: flex; flex-direction: column; gap: 0.15rem; min-inline-size: 0; }
  .name { font-weight: 600; overflow-wrap: anywhere; }

  .tags { display: flex; flex-wrap: wrap; gap: 0.25rem; }

  .tag {
    align-self: flex-start;
    display: inline-flex;
    align-items: baseline;
    gap: 0.3rem;
    padding: 0.05rem 0.4rem;
    border: 1px solid color-mix(in srgb, var(--accent) 30%, var(--border));
    border-radius: 999px;
    font-size: 0.72rem;
    color: var(--fg-muted);
    overflow-wrap: anywhere;
  }

  .tag.bad {
    border-color: color-mix(in srgb, var(--bad) 40%, var(--border));
    color: color-mix(in srgb, var(--bad) 80%, var(--fg-muted));
  }

  .scope { font-size: 0.66rem; color: var(--fg-faint); }
</style>
