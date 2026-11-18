<script lang="ts">
  import { onMount } from 'svelte';
  import { CharacterService, ChatService, MapService, MemoryService } from '../../bindings/ipg/internal/app';
  import type { Conceived, Idea, Spark } from '../../bindings/ipg/internal/app/models';
  import type { Trait } from '../../bindings/ipg/internal/inspire/models';
  import type { Character, Location } from '../../bindings/ipg/internal/store/models';
  import ConceivedReview from './ConceivedReview.svelte';
  import DraftCast from './DraftCast.svelte';
  import LoreCharacter from './LoreCharacter.svelte';
  import { personLabel } from './people';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  // A new character from an idea: the user's own words, rolled ingredients (no model call),
  // three proposed people, or something the world already implies. The model writes the whole
  // card, which is reviewed before anything is stored.
  let {
    worldId,
    cast,
    onadopted,
    onclose,
  }: {
    worldId: string;
    cast: Character[];
    /** A character was added; id is theirs when known. */
    onadopted: (id: string) => void;
    onclose: () => void;
  } = $props();

  let idea = $state('');
  let name = $state('');
  let placeId = $state('');
  let bondTo = $state('');
  let bond = $state('');
  let traits = $state<Trait[]>([]);
  let locked = $state<Set<string>>(new Set());
  // The setting ingredients are rolled for ("" fits any world), and whether it was guessed.
  let setting = $state('');
  let settingGuessed = $state(false);
  const SETTINGS = ['', 'fantasy', 'modern', 'scifi'];
  let sparks = $state<Spark[]>([]);
  let ideas = $state<Idea[]>([]);
  let locations = $state<Location[]>([]);
  let hereId = $state('');
  let conceived = $state<Conceived | null>(null);
  // What is running: the label shown while the model works.
  let working = $state('');
  let errorCode = $state('');
  // A recurring person being drafted from the story instead.
  let drafting = $state<Idea | null>(null);
  // A person the lorebooks describe, being made into a character.
  let fromLore = $state<Idea | null>(null);

  const player = $derived(cast.find((c) => c.isPlayer));
  const others = $derived(cast.filter((c) => !c.isPlayer).map((c) => c.name));

  onMount(async () => {
    try {
      const [m, i, st] = await Promise.all([
        MapService.View(worldId),
        CharacterService.Ideas(worldId),
        CharacterService.InspireSetting(worldId),
      ]);
      setting = st.setting;
      settingGuessed = st.guessed;
      locations = m.locations ?? [];
      hereId = m.hereId;
      ideas = i ?? [];
    } catch (e) {
      errorCode = codeOf(e);
    }
  });

  function traitRows(): Record<string, number> {
    return Object.fromEntries(traits.map((x) => [x.table, x.row]));
  }

  async function roll() {
    const keep = Object.fromEntries(traits.filter((x) => locked.has(x.table)).map((x) => [x.table, x.row]));
    try {
      traits = (await CharacterService.RollTraits(worldId, keep)) ?? [];
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function chooseSetting(next: string) {
    setting = next;
    settingGuessed = false;
    try {
      await CharacterService.SetInspireSetting(worldId, next);
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  function toggleLock(table: string) {
    const next = new Set(locked);
    if (next.has(table)) next.delete(table);
    else next.add(table);
    locked = next;
  }

  function dropTrait(table: string) {
    traits = traits.filter((x) => x.table !== table);
  }

  async function run<T>(label: string, call: () => Promise<T>): Promise<T | undefined> {
    working = label;
    errorCode = '';
    try {
      return await call();
    } catch (e) {
      const code = codeOf(e);
      if (code !== 'ERR_LLM_ABORTED') errorCode = code;
    } finally {
      working = '';
    }
  }

  async function spark() {
    const got = await run(t('newchar.sparking'), () => ChatService.SuggestCharacters(worldId, idea, traitRows()));
    if (got) sparks = got;
  }

  async function conceive() {
    const got = await run(t('newchar.conceiving'), () =>
      ChatService.Conceive(worldId, { idea, name, traits: traitRows(), placeId, bondTo, bond }),
    );
    if (got) conceived = got;
  }

  function useSpark(s: Spark) {
    idea = s.pitch;
    name = s.name;
    placeId = s.placeId;
    bondTo = s.with;
    bond = s.bond;
    void conceive();
  }

  async function dismissLore(i: Idea) {
    try {
      await CharacterService.DismissLorePerson(worldId, i.loreEntryId);
      ideas = ideas.filter((x) => x !== i);
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  function useIdea(i: Idea) {
    if (i.kind === 'lore') {
      fromLore = i;
      return;
    }
    if (i.kind === 'person') {
      drafting = i;
      return;
    }
    if (i.kind === 'place') {
      placeId = i.placeId;
      idea = t('newchar.idea.livesAt', { place: i.name });
    } else {
      placeId = i.placeId;
      idea = t('newchar.idea.thread', { thread: i.name });
    }
    sparks = [];
  }

  async function adopt(bringIn: boolean) {
    if (!conceived) return;
    const c = conceived;
    const got = await run(t('newchar.adopting'), () => ChatService.AdoptCharacter(worldId, c, bringIn));
    if (got) onadopted(got.character.id);
  }

  const canConceive = $derived(!!(idea.trim() || name.trim() || traits.length));
</script>

<section class="new">
  <header>
    <h2>{t('newchar.title')}</h2>
    <button class="icon-btn" onclick={onclose} aria-label={t('chat.cancel')} disabled={!!working}>×</button>
  </header>

  {#if working}
    <div class="working" role="status" aria-live="polite">
      <span>{working}</span>
      <div class="bar" aria-hidden="true"><span></span></div>
      <button class="btn small danger" onclick={() => ChatService.Abort()}>{t('chat.stop')}</button>
    </div>
  {/if}
  {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}

  {#if drafting}
    <DraftCast
      {worldId}
      messageId={drafting.messageId}
      initialWho={personLabel(drafting)}
      suggestionId={drafting.suggestionId}
      roleOnly={!drafting.name}
      bringIn={false}
      onclose={() => (drafting = null)}
      ondone={() => {
        drafting = null;
        onadopted('');
      }}
    />
  {:else if fromLore}
    <LoreCharacter
      {worldId}
      entryId={fromLore.loreEntryId}
      name={fromLore.name}
      onadopted={onadopted}
      onclose={() => (fromLore = null)}
    />
  {:else if conceived}
    <ConceivedReview
      {worldId}
      bind:conceived
      {locations}
      {hereId}
      {others}
      playerName={player?.name ?? ''}
      busy={!!working}
      onadopt={adopt}
      onagain={conceive}
      onback={() => (conceived = null)}
    />
  {:else}
    <div class="panel">
      <label class="field">
        <span class="label">{t('newchar.idea')}</span>
        <textarea class="input" rows="3" bind:value={idea} placeholder={t('newchar.ideaPlaceholder')} disabled={!!working}></textarea>
      </label>
      <div class="row">
        <label class="field grow">
          <span class="label">{t('newchar.name')}</span>
          <input class="input" bind:value={name} placeholder={t('newchar.nameOptional')} disabled={!!working} />
        </label>
        <label class="field grow">
          <span class="label">{t('newchar.place')}</span>
          <select class="input" bind:value={placeId} disabled={!!working}>
            <option value="">{t('newchar.placeAny')}</option>
            {#each locations as l (l.id)}<option value={l.id}>{l.name}</option>{/each}
          </select>
        </label>
      </div>
      <div class="row">
        <label class="field grow">
          <span class="label">{t('newchar.bondTo')}</span>
          <select class="input" bind:value={bondTo} disabled={!!working}>
            <option value="">{t('newchar.bondNone')}</option>
            <option value={'{{user}}'}>{player?.name ?? t('cast.bonds.player')}</option>
            {#each others as n (n)}<option value={n}>{n}</option>{/each}
          </select>
        </label>
        {#if bondTo}
          <label class="field grow">
            <span class="label">{t('newchar.bond')}</span>
            <input class="input" bind:value={bond} placeholder={t('newchar.bondPlaceholder')} disabled={!!working} />
          </label>
        {/if}
      </div>

      <div class="traits">
        <div class="row">
          <span class="label">{t('newchar.traits')}</span>
          <select class="input setting" value={setting} onchange={(e) => chooseSetting((e.currentTarget as HTMLSelectElement).value)}
            aria-label={t('newchar.setting')} title={settingGuessed ? t('newchar.settingGuessed') : t('newchar.setting')} disabled={!!working}>
            {#each SETTINGS as s (s)}<option value={s}>{t(`inspire.setting.${s || 'any'}`)}</option>{/each}
          </select>
          <button class="btn small ghost" onclick={roll} disabled={!!working}>🎲 {traits.length ? t('newchar.reroll') : t('newchar.surprise')}</button>
          {#if traits.length}<button class="link" onclick={() => ((traits = []), (locked = new Set()))}>{t('newchar.clearTraits')}</button>{/if}
        </div>
        {#if traits.length}
          <div class="chips">
            {#each traits as x (x.table)}
              <span class="chip" class:locked={locked.has(x.table)}>
                <button class="lock" onclick={() => toggleLock(x.table)} title={t(locked.has(x.table) ? 'newchar.unlock' : 'newchar.lock')}
                  aria-pressed={locked.has(x.table)}>{locked.has(x.table) ? '🔒' : '🔓'}</button>
                <span class="table">{t(`inspire.table.${x.table}`)}</span>
                <span>{t(`inspire.${x.table}.${x.row}`)}</span>
                <button class="drop" onclick={() => dropTrait(x.table)} aria-label={t('newchar.dropTrait')}>×</button>
              </span>
            {/each}
          </div>
        {:else}
          <span class="hint">{t('newchar.traitsHint')}</span>
        {/if}
      </div>

      <div class="actions">
        <button class="btn" onclick={conceive} disabled={!!working || !canConceive}>{t('newchar.write')}</button>
        <button class="btn ghost" onclick={spark} disabled={!!working}>✨ {sparks.length ? t('newchar.sparkAgain') : t('newchar.spark')}</button>
      </div>
    </div>

    {#if sparks.length}
      <div class="cards">
        {#each sparks as s, i (i)}
          <article class="card">
            <header>
              <span class="emoji" aria-hidden="true">{s.emoji}</span>
              <span class="title">{s.name || '…'}</span>
            </header>
            <span class="direction">{t(`newchar.direction.${s.direction}`)}</span>
            <p class="pitch">{s.pitch}</p>
            <div class="facts">
              {#if s.place}<span class="fact">📍 {s.place}</span>{/if}
              {#if s.with}<span class="fact">♥ {s.with === '{{user}}' ? (player?.name ?? '') : s.with}{s.bond ? `: ${s.bond}` : ''}</span>{/if}
            </div>
            <button class="btn small" disabled={!!working} onclick={() => useSpark(s)}>{t('newchar.useSpark')}</button>
          </article>
        {/each}
      </div>
    {/if}

    {#if ideas.length}
      <div class="panel">
        <h3>{t('newchar.ideas')}</h3>
        <p class="hint">{t('newchar.ideasHint')}</p>
        <ul class="ideas">
          {#each ideas as i (i.kind + (i.loreEntryId || i.suggestionId || i.placeId || i.threadId) + i.name)}
            <li class:with-dismiss={i.kind === 'lore'}>
              <button class="idea" onclick={() => useIdea(i)} disabled={!!working}>
                <span class="kind">{t(`newchar.ideaKind.${i.kind}`)}</span>
                <span class="what">{i.kind === 'person' ? personLabel(i) : i.name}</span>
                {#if i.kind === 'person' && i.scenes > 1}<span class="hint">{t('newchar.scenes', { n: i.scenes })}</span>
                {:else if i.kind === 'person' && i.mentions > 1}<span class="hint">{t('newchar.mentions', { n: i.mentions })}</span>{/if}
                {#if i.note}<span class="note">{i.note}</span>{/if}
              </button>
              {#if i.kind === 'lore'}
                <button
                  class="icon-btn dismiss"
                  onclick={() => dismissLore(i)}
                  disabled={!!working}
                  title={t('newchar.dismissLore', { name: i.name })}
                  aria-label={t('newchar.dismissLore', { name: i.name })}>×</button>
              {/if}
            </li>
          {/each}
        </ul>
      </div>
    {/if}
  {/if}
</section>

<style>
  .new {
    display: flex;
    flex-direction: column;
    gap: 1rem;
    max-inline-size: 48rem;
  }

  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
  }

  h2 {
    margin: 0;
    font-size: 1.1rem;
  }

  h3 {
    margin: 0;
    font-size: 0.75rem;
    font-weight: 700;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .panel {
    display: flex;
    flex-direction: column;
    gap: 0.8rem;
    padding: 1rem 1.1rem;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--bg-raised);
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }

  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 0.6rem;
  }

  .grow {
    flex: 1;
    min-inline-size: 12rem;
  }

  .traits {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .traits .row {
    align-items: center;
  }

  .setting {
    inline-size: auto;
  }

  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
  }

  .chip {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    padding: 0.15rem 0.4rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    font-size: 0.82rem;
    background: var(--bg);
  }

  .chip.locked {
    border-color: color-mix(in srgb, var(--accent) 60%, var(--border));
  }

  .chip .table {
    font-size: 0.7rem;
    font-weight: 600;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .lock,
  .drop,
  .link {
    padding: 0;
    border: none;
    background: none;
    color: var(--fg-muted);
    cursor: pointer;
  }

  .link {
    font-size: 0.78rem;
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }

  .working {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    font-size: 0.85rem;
  }

  .bar {
    flex: 1;
    block-size: 3px;
    overflow: hidden;
    border-radius: 2px;
    background: var(--border);
  }

  .bar span {
    display: block;
    inline-size: 30%;
    block-size: 100%;
    background: var(--accent);
    animation: sweep 1.4s ease-in-out infinite;
  }

  @keyframes sweep {
    from {
      transform: translateX(-100%);
    }
    to {
      transform: translateX(340%);
    }
  }

  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(13rem, 1fr));
    gap: 0.6rem;
  }

  .card {
    display: flex;
    flex-direction: column;
    gap: 0.45rem;
    padding: 0.7rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .card header {
    justify-content: flex-start;
  }

  .emoji {
    font-size: 1.3rem;
  }

  .title {
    font-weight: 600;
  }

  .direction {
    font-size: 0.7rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--fg-faint);
  }

  .pitch {
    flex: 1;
    margin: 0;
    font-size: 0.88rem;
  }

  .facts {
    display: flex;
    flex-wrap: wrap;
    gap: 0.3rem;
  }

  .fact {
    padding: 0.05rem 0.5rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    font-size: 0.75rem;
    color: var(--fg-muted);
  }

  .ideas {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .idea {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 0.5rem;
    inline-size: 100%;
    padding: 0.45rem 0.6rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: none;
    color: inherit;
    text-align: start;
    cursor: pointer;
  }

  .with-dismiss {
    display: flex;
    align-items: flex-start;
    gap: 0.25rem;
  }

  .dismiss {
    flex: none;
    margin-block-start: 0.3rem;
  }

  .idea:hover:not(:disabled) {
    border-color: var(--border);
    background: var(--bg);
  }

  .kind {
    font-size: 0.7rem;
    font-weight: 600;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .what {
    font-weight: 600;
  }

  .note {
    flex-basis: 100%;
    font-size: 0.8rem;
    color: var(--fg-muted);
  }
</style>
