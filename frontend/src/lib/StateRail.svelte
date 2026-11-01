<script lang="ts">
  import type { CastEntry, PlaceEntry, PlanView, ThreatBadge } from '../../bindings/ipg/internal/app/models';
  import type { Scene, Place } from '../../bindings/ipg/internal/store/models';
  import { Scope, type Tag } from '../../bindings/ipg/internal/rules/models';
  import { t } from './i18n/index.svelte';
  import Avatar from './Avatar.svelte';

  // Every tag, disposition and scene title the engine runs on used to be reachable only by
  // leaving the Play tab, so the mechanical half of the game was invisible in the one place
  // it was actually happening.
  let {
    cast,
    scene,
    turnCounter,
    place = undefined,
    knownPlaces = [],
    onAim = undefined,
    onTravel = undefined,
    onPresence = undefined,
    paces = [],
    onPace = undefined,
    coming = [],
    plan = undefined,
  }: {
    cast: CastEntry[];
    scene: Scene | undefined;
    turnCounter: number;
    // Where the scene is, assembled: the room, what is true of it, and the ways out.
    // Undefined or unnamed means nowhere — the ordinary state of a campaign that does not use
    // places, and of every scene recorded before they existed.
    place?: PlaceEntry | undefined;
    knownPlaces?: Place[];
    onAim?: ((name: string) => void) | undefined;
    onTravel?: ((placeId: string) => void) | undefined;
    // Correcting who the engine thinks is in the room. Undefined leaves the control out
    // entirely rather than drawing a dead one.
    onPresence?: ((entityId: string, here: boolean) => void) | undefined;
    // What this scene is for. Its STEPS are deliberately not here and never will be — see
    // PlanView in Go: a rail listing what the world means to do next is a spoiler with none of
    // the details filed off.
    plan?: PlanView | undefined;
    // The pace vocabulary, from Go. Never hardcoded here: a second copy of the list is one
    // that disagrees with agents.ValidPaces the first time either moves, and the wrong one
    // would be the one with a click on it.
    paces?: string[];
    // Overriding how hard the world may press. Undefined leaves the control out, onPresence's
    // rule — a dead control is worse than no control.
    onPace?: ((pace: string) => void) | undefined;
    // What is on its way, nearest first. Read-only: winding is authoring and lives in the World
    // tab, and a button here would be the player turning their own screw beside prose that has
    // not earned it.
    coming?: ThreatBadge[];
  } = $props();

  // Everywhere except here. Not filtered by link: a missing link means "tell me how", not
  // "you cannot", so hiding unlinked places would turn a note about a journey into a wall.
  const elsewhere = $derived(knownPlaces.filter((p) => p.id !== place?.id));
  let going = $state(false);

  // A room's conditions are riders (rules.PlaceRiders), applied in Go whether or not any agent
  // mentions them — and which of them fire depends on what is being attempted, so a fire
  // hinders running and leaves the talking alone. Naming them here is what lets a modifier the
  // roll box labels "the room" mean something to the person reading it.
  const placeConditions = $derived(place?.conditions ?? []);

  // The ways out that were actually authored, with somewhere real on the other end. A link
  // whose destination has since been deleted keeps its prose but has nothing to travel to.
  const waysOut = $derived((place?.links ?? []).filter((l) => l.toId && l.toName));

  // A description is authored prose of any length, and the rail is a column. Clamped by
  // default, with the toggle offered only when there is something to unfold — measuring the
  // rendered height would be exact and would also mean a layout read on every turn, for a
  // question a character count answers well enough.
  let showDesc = $state(false);
  const longDesc = $derived((place?.description ?? '').length > 150);

  const you = $derived(cast.find((c) => c.kind === 'pc'));
  // Present is the backend's approximation — spoke in this scene, or was named by it — and
  // deliberately the same one the Narrator's pressures use. A rail that disagreed with the
  // prompt about who is in the room would be worse than no rail.
  const here = $derived(cast.filter((c) => c.kind !== 'pc' && c.present));

  // Only the people somebody deliberately sent out, never merely everyone the scene has not
  // been about — the rest of the cast is elsewhere for the ordinary reason and there is
  // nothing to undo. `sentOut` is a separate flag from `present` for exactly this.
  const sentOut = $derived(cast.filter((c) => c.kind !== 'pc' && c.sentOut));

  // Same split as the character sheet: what a character IS, and what has happened to them.
  const traits = $derived((you?.tags ?? []).filter((tg) => tg.scope === Scope.ScopePermanent));
  const conditions = $derived((you?.tags ?? []).filter((tg) => tg.scope !== Scope.ScopePermanent));

  // Only what has happened to someone. Their permanent traits are who they are, and the rail
  // is about the state of a scene rather than a cast list.
  function conditionsOf(entry: CastEntry): Tag[] {
    return (entry.tags ?? []).filter((tg) => tg.scope !== Scope.ScopePermanent);
  }

  function bandOf(entry: CastEntry): number {
    return Math.max(-3, Math.min(3, entry.disposition ?? 0));
  }

  function dispositionOf(entry: CastEntry): string {
    return t(`disposition.${bandOf(entry)}`);
  }
</script>

<aside class="rail">
  <section class="block">
    <h4>{t('rail.where')}</h4>

    {#if place?.name}
      <h3>{place.name}</h3>
      {#if place.parentName}
        <p class="parent">{t('rail.inside', { name: place.parentName })}</p>
      {/if}

      {#if place.description}
        <p class="desc" class:clamped={longDesc && !showDesc}>{place.description}</p>
        {#if longDesc}
          <button class="link" onclick={() => (showDesc = !showDesc)}>
            {showDesc ? t('rail.less') : t('rail.more')}
          </button>
        {/if}
      {/if}

      {#if placeConditions.length > 0}
        <div class="tags">
          {#each placeConditions as tag (tag.slug)}
            <!-- An authored condition is campaign-scoped and simply true of the room; one a
                 roll just made is scene-scoped and ends with the scene. Worth telling apart:
                 the second is why the cellar went dark this turn. -->
            <span class="tag" class:bad={tag.polarity < 0}>
              {tag.label || tag.slug}
              {#if tag.scope !== Scope.ScopeCampaign}
                <span class="scope">{t(`scope.${tag.scope}`)}</span>
              {/if}
            </span>
          {/each}
        </div>
        <!-- Said out loud because it is not guessable: these are counted in Go on every roll
             made here, and the referee is handed them already applied. -->
        <p class="meta">{t('rail.placeAffects')}</p>
      {/if}
    {:else}
      <p class="meta">{t('rail.nowhere')}</p>
    {/if}

    {#if waysOut.length > 0}
      <p class="sub">{t('rail.waysOut')}</p>
      <ul class="exits">
        {#each waysOut as way (way.toId)}
          <li>
            <button class="exit" disabled={!onTravel} onclick={() => onTravel?.(way.toId)}>
              {way.toName}
            </button>
            {#if way.travel}<span class="travel">{way.travel}</span>{/if}
          </li>
        {/each}
      </ul>
    {/if}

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
        <button class="link" onclick={() => (going = true)}>
          {waysOut.length > 0 ? t('rail.elsewhere') : t('rail.goTo')}
        </button>
      {/if}
    {/if}

    <p class="meta scene">
      {t('rail.sceneMeta', { title: scene?.title || t('rail.untitled'), n: turnCounter })}
    </p>

    <!-- What the scene is for, in the planner's own sentence. Not what the world is about to
         do: that is the part the player finds out by it happening. The count says the scene is
         moving without saying what moved, which is the line a threat's clock already walks
         two blocks up. -->
    {#if plan?.intent}
      <p class="intent">{plan.intent}</p>
      {#if plan.endsWhen}
        <p class="meta ends">{t('rail.endsWhen', { what: plan.endsWhen })}</p>
      {/if}
      {#if plan.total > 0}
        <p class="meta ends">{t('rail.planProgress', { spent: plan.spent, total: plan.total })}</p>
      {/if}
    {/if}

    <!-- How hard the world may press here. Go picks it at every scene open from the rhythm of
         the ones behind it; this is the override, and it takes effect on the next beat rather
         than the next scene. Beside the scene's own name because it is a fact about the scene,
         not about the room. -->
    {#if onPace && paces.length > 0}
      <label class="pace" title={t('rail.paceHint')}>
        <span>{t('rail.pace')}</span>
        <select
          value={scene?.pace ?? 'even'}
          onchange={(e) => onPace?.((e.currentTarget as HTMLSelectElement).value)}
        >
          {#each paces as p (p)}
            <option value={p}>{t(`pace.${p}`)}</option>
          {/each}
        </select>
      </label>
    {/if}
  </section>

  <!-- Second, directly under where the player is, because what is coming is SITUATION — the
       same kind of thing as the room and what is true of it. Drawn only when there is something
       on its way: an empty block on every campaign that does not use threats is a permanent
       reminder of a feature nobody asked for. -->
  {#if coming.length > 0}
    <section class="block">
      <h4>{t('rail.coming')}</h4>
      <ul class="coming">
        {#each coming as threat (threat.name)}
          <li class:arrived={threat.arrived}>
            <span class="name">{threat.name}</span>
            <span class="near">{t(`nearness.${threat.nearnessWord}`)}</span>
            <span class="count">{threat.filled}/{threat.segments}</span>
          </li>
        {/each}
      </ul>
    </section>
  {/if}

  <section class="block">
    <h4>{t('rail.here')}</h4>
    {#if here.length === 0}
      <p class="meta">{t('rail.nobody')}</p>
    {:else}
      <ul class="people">
        {#each here as person (person.id)}
          {@const band = bandOf(person)}
          <li>
            <Avatar
              characterId={person.id}
              version={person.portraitVersion}
              name={person.name}
              size="sm"
              onclick={onAim ? () => onAim(person.name) : undefined}
            />
            <div class="who">
              <span class="nameline">
                <span class="name">{person.name}</span>
                {#if onPresence}
                  <!-- Presence is approximated from the transcript, which goes on naming
                       somebody long after they have walked out. This is the player saying
                       otherwise, and it is reversible from the list below. -->
                  <button
                    class="dismiss"
                    title={t('rail.sendOutHint', { name: person.name })}
                    onclick={() => onPresence?.(person.id, false)}
                  >
                    {t('rail.sendOut')}
                  </button>
                {/if}
              </span>
              <span class="feels" class:warm={band > 0} class:cold={band < 0}>
                {dispositionOf(person)}
              </span>
              {#if person.dispositionReason}
                <span class="because">
                  {t('rail.feelsBecause', { reason: person.dispositionReason })}
                </span>
              {/if}

              <!-- What the world is pressing with. The same three fields memory.Pressures
                   hands the Narrator, so the rail and the prose want the same things. -->
              {#if person.shortTermGoal}
                <p class="want"><span class="lbl">{t('rail.wants')}</span>{person.shortTermGoal}</p>
              {/if}
              {#if person.nextStep}
                <p class="want"><span class="lbl">{t('rail.next')}</span>{person.nextStep}</p>
              {/if}

              {#if conditionsOf(person).length > 0}
                <div class="tags">
                  {#each conditionsOf(person) as tag (tag.slug)}
                    <span class="tag" class:bad={tag.polarity < 0}>{tag.label || tag.slug}</span>
                  {/each}
                </div>
              {/if}
            </div>
          </li>
        {/each}
      </ul>
    {/if}

    {#if sentOut.length > 0}
      <p class="sub">{t('rail.sentOut')}</p>
      <ul class="gone">
        {#each sentOut as person (person.id)}
          <li>
            <span class="name">{person.name}</span>
            {#if onPresence}
              <button class="link" onclick={() => onPresence?.(person.id, true)}>
                {t('rail.bringBack')}
              </button>
            {/if}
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
    inline-size: 17.5rem;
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

  /* A hairline between blocks. The rail answers three unrelated questions — where, who else,
     and what is on you — and gap alone left them reading as one list. */
  .block {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
  }

  .block + .block {
    padding-block-start: 0.9rem;
    border-block-start: 1px solid var(--border);
  }

  h3 {
    margin: 0;
    font-size: 1rem;
    line-height: 1.25;
    overflow-wrap: anywhere;
  }

  h4 {
    margin: 0;
    font-size: 0.7rem;
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .parent {
    margin: 0;
    font-size: 0.78rem;
    color: var(--fg-faint);
  }

  .desc {
    margin: 0.1rem 0 0;
    font-size: 0.8rem;
    line-height: 1.45;
    color: var(--fg-muted);
    overflow-wrap: anywhere;
  }

  .desc.clamped {
    display: -webkit-box;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }

  .sub {
    margin: 0.2rem 0 0;
    font-size: 0.75rem;
    color: var(--fg-muted);
  }

  .meta {
    margin: 0;
    font-size: 0.76rem;
    color: var(--fg-faint);
  }

  /* The scene's own name and the turn counter close the block rather than open it: the room
     is what the player needs at a glance, and "Unnamed scene" was the largest text in the
     rail while carrying the least. */
  .coming {
    list-style: none;
    margin: 0;
    padding: 0;
  }

  .coming li {
    display: flex;
    align-items: baseline;
    gap: 0.4rem;
    font-size: 0.8rem;
    padding: 0.12rem 0;
  }

  .coming .name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .coming .near {
    opacity: 0.75;
  }

  .coming .count {
    opacity: 0.5;
    font-size: 0.72rem;
  }

  /* Landed, and waiting on a scene to say so. */
  .coming li.arrived .near {
    opacity: 1;
    font-weight: 600;
  }

  /* One line, label and picker, sitting under the scene's own name. Deliberately quiet: it is
     a dial the player rarely touches, and the rail is already dense. */
  .pace {
    display: flex;
    align-items: baseline;
    gap: 0.4rem;
    margin-top: 0.35rem;
    font-size: 0.78rem;
    opacity: 0.75;
  }

  .pace select {
    flex: 1;
    min-width: 0;
    font-size: 0.78rem;
  }

  .intent {
    margin: 0.35rem 0 0;
    font-size: 0.8rem;
    line-height: 1.45;
    color: var(--fg-muted);
  }

  .meta.scene {
    margin-block-start: 0.15rem;
    font-size: 0.73rem;
  }

  .link {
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

  .link:hover {
    color: var(--fg);
  }

  .exits {
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }

  .exits li {
    display: flex;
    flex-direction: column;
    gap: 0.05rem;
  }

  .exit {
    align-self: flex-start;
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg);
    font: inherit;
    font-size: 0.8rem;
    font-weight: 600;
    text-align: start;
    cursor: pointer;
    overflow-wrap: anywhere;
  }

  .exit:hover:not(:disabled) {
    color: var(--accent);
  }

  .exit:disabled {
    color: var(--fg-muted);
    cursor: default;
  }

  /* Prose, not a distance. It is the whole of what a link records. */
  .travel {
    font-size: 0.74rem;
    line-height: 1.35;
    color: var(--fg-faint);
    overflow-wrap: anywhere;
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

  .people {
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }

  .people li {
    display: flex;
    gap: 0.5rem;
    align-items: start;
  }

  .who {
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
    min-inline-size: 0;
  }

  .name {
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  /* The control sits on the name's line and appears on hover or keyboard focus: it is a
     correction the player makes occasionally, and a button against every face turns a list of
     people into a list of buttons. */
  .nameline {
    display: flex;
    align-items: baseline;
    gap: 0.4rem;
    min-inline-size: 0;
  }

  .dismiss {
    flex: none;
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg-faint);
    font: inherit;
    font-size: 0.7rem;
    text-decoration: underline;
    cursor: pointer;
    opacity: 0;
  }

  .people li:hover .dismiss,
  .dismiss:focus-visible {
    opacity: 1;
  }

  .dismiss:hover {
    color: var(--bad);
  }

  /* Not a second cast list. Only people somebody sent out appear here, and only so the
     removal has a way back — see sentOut. */
  .gone {
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
  }

  .gone li {
    display: flex;
    align-items: baseline;
    gap: 0.4rem;
    font-size: 0.8rem;
    color: var(--fg-faint);
  }

  .gone .name {
    font-weight: 500;
  }

  /* Disposition is words rather than a number everywhere in this app, for the reason the
     engine gives: "-2" does not drive behaviour. The colour is that same fact again, at a
     glance, and carries nothing the words do not. */
  .feels {
    font-size: 0.78rem;
    color: var(--fg-muted);
  }

  .feels.warm {
    color: color-mix(in srgb, var(--ok) 75%, var(--fg-muted));
  }

  .feels.cold {
    color: color-mix(in srgb, var(--bad) 70%, var(--fg-muted));
  }

  .because {
    font-size: 0.73rem;
    font-style: italic;
    line-height: 1.35;
    color: var(--fg-faint);
    overflow-wrap: anywhere;
  }

  .want {
    margin: 0.1rem 0 0;
    font-size: 0.76rem;
    line-height: 1.35;
    color: var(--fg-muted);
    overflow-wrap: anywhere;
  }

  .want .lbl {
    margin-inline-end: 0.3rem;
    font-size: 0.66rem;
    font-weight: 700;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .tags {
    display: flex;
    flex-wrap: wrap;
    gap: 0.25rem;
    margin-block-start: 0.15rem;
  }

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

  .scope {
    font-size: 0.66rem;
    color: var(--fg-faint);
  }
</style>
