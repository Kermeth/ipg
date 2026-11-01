<script lang="ts">
  import type { Snippet } from 'svelte';
  import { CharacterService } from '../../bindings/ipg/internal/app';
  import type { AcceptInput, Accepted } from '../../bindings/ipg/internal/app/models';
  import type { Card, Faction } from '../../bindings/ipg/internal/store/models';
  import type { Tag } from '../../bindings/ipg/internal/rules/models';
  import { Scope } from '../../bindings/ipg/internal/rules/models';
  import { t } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import PortraitPicker from './PortraitPicker.svelte';
  import CharacterCard from './CharacterCard.svelte';
  import Inventory from './Inventory.svelte';

  /**
   * One character, however they are reached.
   *
   * The player's sheet and the cast editor described the same kind of thing and looked nothing
   * alike — one was a single panel with folded sections, the other a flat form with no gear on
   * it at all, though an NPC's items have always granted them tags through AllEffectiveTags.
   * This is both of them.
   *
   * What stays NPC-only is not a matter of taste. A faction row on the player is never read
   * (feelingsToward takes the TARGET's faction), a disposition on them would be their feeling
   * about themselves, and a short-term goal would be state AdvanceWorld skips because
   * tickTargets filters on kind. Each of those would be a row nothing reads.
   */

  let {
    campaignId,
    characterId,
    kind,
    draft,
    portraitVersion = 0,
    hasPortrait = false,
    card,
    notes = '',
    tags = [],
    cardKey,
    factions = [],
    goalStatuses = [],
    disabled = false,
    actions,
    oncard,
    onnotes,
    onmeta,
    onpending,
    onaccepted,
    ontags,
    onportrait,
    onerror,
  }: {
    campaignId: string;
    /** Empty for an NPC with no row yet: a trait, a portrait and an item all need one. */
    characterId: string;
    kind: 'pc' | 'npc';
    /**
     * MUST be a $state object — the panel binds into it, which a Svelte 5 state proxy carries
     * back to the caller. The sheet passes its store.Character, the cast editor its NPCInput;
     * both have a name, and only the second has the rest.
     */
    draft: { name: string; [key: string]: any };
    portraitVersion?: number;
    hasPortrait?: boolean;
    card: Card;
    notes?: string;
    tags?: Tag[];
    /**
     * What to key the description editor on. A prop rather than characterId because that is
     * '' for every unsaved NPC, and because the cast list stays on screen under the open
     * editor — switching to another member leaves the {#if} true and Svelte reuses the
     * component, which seeds its draft once with untrack.
     */
    cardKey: string;
    factions?: Faction[];
    goalStatuses?: string[];
    disabled?: boolean;
    /** The host's own Save (and Cancel), rendered beside the name. */
    actions: Snippet;
    oncard: (card: Card) => void;
    onnotes: (notes: string) => void;
    onmeta?: (patch: MetaPatch) => void;
    onpending?: (accept: AcceptInput) => void;
    onaccepted?: (result: Accepted) => void;
    /**
     * The tag list after a trait was added or cleared. AddTrait and RemoveTrait both return
     * it, so a host that re-fetched its whole view here would be paying for an answer it had
     * already been given — and redrawing the screen around a change of one chip.
     */
    ontags?: (tags: Tag[]) => void;
    onportrait?: (version: number) => void;
    onerror?: (code: string) => void;
  } = $props();

  /** What the composer may set that lives on a host's form, not on the card. Restated rather
      than imported: it is declared in CharacterCard's instance script. */
  type MetaPatch = {
    name?: string;
    persona?: string;
    voice?: string;
    disposition?: number;
    dispositionReason?: string;
    longTermGoal?: string;
    shortTermGoal?: string;
  };

  let newTrait = $state('');
  let newPolarity = $state(1);
  let busy = $state(false);

  let gearCount = $state(0);

  // The sections fold by HIDING, never by unmounting: the description editor holds a draft
  // seeded once with untrack, and the gear panel holds a fetched view and a half-filled add
  // form. Collapsing either by unmounting it would discard work the author can see.
  let openDescription = $state(false);
  let openGear = $state(false);
  let openStanding = $state(false);

  // What a character IS, versus what has happened to them. Only the first is authored.
  const traits = $derived(tags.filter((tg) => tg.scope === Scope.ScopePermanent));
  const conditions = $derived(tags.filter((tg) => tg.scope !== Scope.ScopePermanent));

  // Card is exactly the eight description fields, so counting its own values needs no list of
  // keys here that could fall out of step with the one the store holds.
  const cardFields = $derived(Object.values(card ?? {}) as string[]);
  const written = $derived(cardFields.filter((v) => (v ?? '').trim() !== '').length);

  async function addTrait() {
    if (!characterId || !newTrait.trim()) return;
    busy = true;
    try {
      const next = (await CharacterService.AddTrait({
        campaignId,
        characterId,
        slug: newTrait,
        label: newTrait,
        polarity: newPolarity,
      })) ?? [];
      newTrait = '';
      ontags?.(next);
    } catch (e) {
      onerror?.(codeOf(e));
    } finally {
      busy = false;
    }
  }

  async function removeTrait(slug: string) {
    if (!characterId) return;
    busy = true;
    try {
      const next = (await CharacterService.RemoveTrait(campaignId, characterId, slug)) ?? [];
      ontags?.(next);
    } catch (e) {
      onerror?.(codeOf(e));
    } finally {
      busy = false;
    }
  }

  function sign(tag: Tag): string {
    return tag.polarity > 0 ? '+1' : '−1';
  }
</script>

<!-- One header for every folded section. The count sits in it on purpose: a folded section
     that does not say how much is inside is a section nobody opens. -->
{#snippet head(label: string, count: string, open: boolean, toggle: () => void)}
  <button type="button" class="disclose" aria-expanded={open} onclick={toggle}>
    <span class="caret" class:open>&#9656;</span>
    <span class="section">{label}</span>
    <span class="count">{count}</span>
  </button>
{/snippet}

{#snippet tagList(list: Tag[], showScope: boolean, clearLabel: string)}
  <ul class="tags">
    {#each list as tag (tag.slug)}
      <li class:positive={tag.polarity > 0} class:negative={tag.polarity < 0}>
        <span class="sign">{sign(tag)}</span>
        <span class="tag-label">{tag.label}</span>
        {#if showScope}<span class="scope">{t(`scope.${tag.scope}`)}</span>{/if}
        <button type="button" class="x" onclick={() => removeTrait(tag.slug)}
                disabled={disabled || busy} aria-label={clearLabel} title={clearLabel}>×</button>
      </li>
    {/each}
  </ul>
{/snippet}

<!-- One panel for what a character IS: their face, their name, and the tags the engine
     actually reads. Prose about them is a field of the description below, which is where the
     notes compose into, and it folds away because nothing on it is mechanical. -->
<div class="card identity">
  {#if characterId}
    <PortraitPicker
      {characterId}
      name={draft.name}
      version={portraitVersion}
      hasPortrait={hasPortrait}
      onchange={(v) => onportrait?.(v)}
    />
  {/if}

  <label class="field">
    <span class="label">{t('sheet.name')}</span>
    <input bind:value={draft.name} placeholder={t('sheet.namePlaceholder')} {disabled} required />
  </label>

  <hr />

  <h3>{t('sheet.traits')}</h3>
  <p class="hint">{t('sheet.traitsHint')}</p>

  {#if traits.length === 0}
    <p class="empty">{t('sheet.noTraits')}</p>
  {:else}
    {@render tagList(traits, false, t('sheet.remove'))}
  {/if}

  <!-- A div and an Enter handler rather than a <form>: this panel is rendered inside the cast
       editor's form, and a form inside a form is invalid. Every button here is type="button"
       for the same reason — a bare one would submit that editor. -->
  <div class="add">
    <input
      bind:value={newTrait}
      placeholder={t('sheet.traitPlaceholder')}
      disabled={disabled || !characterId}
      onkeydown={(e) => {
        if (e.key !== 'Enter') return;
        e.preventDefault();
        void addTrait();
      }}
    />
    <select bind:value={newPolarity} disabled={disabled || !characterId}>
      <option value={1}>{t('sheet.positive')}</option>
      <option value={-1}>{t('sheet.negative')}</option>
    </select>
    <button type="button" onclick={addTrait} disabled={disabled || busy || !characterId || !newTrait.trim()}>
      {t('sheet.addTrait')}
    </button>
  </div>

  {#if !characterId}
    <!-- Said rather than left to be inferred: a row of disabled controls with no explanation
         reads as broken, and the reason is not guessable — a trait is a row keyed on a
         character that does not exist yet. -->
    <p class="hint">{t('sheet.traitsNeedSaving')}</p>
  {/if}

  <hr />

  <h3>{t('sheet.conditions')}</h3>
  <p class="hint">{t('sheet.conditionsHint')}</p>

  {#if conditions.length === 0}
    <p class="empty">{t('sheet.noConditions')}</p>
  {:else}
    {@render tagList(conditions, true, t('sheet.clearCondition'))}
  {/if}
</div>

{#key cardKey}
  <div class="card">
    {@render head(t('card.title'), t('sheet.ofCount', { n: written, m: cardFields.length }),
                  openDescription, () => (openDescription = !openDescription))}

    <div class="body" class:folded={!openDescription}>
      <CharacterCard
        heading={false}
        {campaignId}
        {characterId}
        name={draft.name}
        {card}
        {notes}
        {kind}
        disabled={disabled || busy}
        onchange={oncard}
        onnotes={onnotes}
        onmeta={onmeta}
        onpending={onpending}
        onaccepted={onaccepted}
      />
    </div>
  </div>
{/key}

<!-- Gear is its own section rather than more tags above: an item's mechanical arm is derived
     at read time, so what it grants is shown against the thing that grants it rather than in a
     conditions list with a clear button that could not work. Hidden entirely without a row to
     own anything, the same way the portrait picker waits. -->
{#if characterId}
  <div class="card">
    {@render head(t('items.title'), String(gearCount), openGear, () => (openGear = !openGear))}

    <div class="body" class:folded={!openGear}>
      <Inventory
        {campaignId}
        ownerId={characterId}
        heading={false}
        oncount={(n) => (gearCount = n)}
      />
    </div>
  </div>
{/if}

{#if kind === 'npc'}
  <!-- The four things the player genuinely cannot have. Each would be a row nothing reads:
       standing comes from the TARGET's faction, a disposition on the player is their feeling
       about themselves, and the world tick only ever advances an NPC's goals. -->
  <div class="card">
    {@render head(t('cast.standing'), t(`disposition.${draft.disposition ?? 0}`),
                  openStanding, () => (openStanding = !openStanding))}

    <div class="body" class:folded={!openStanding}>
      <div class="grid">
        <label class="field grow">
          <span class="label">{t('cast.faction')}</span>
          <select bind:value={draft.factionId} {disabled}>
            <option value="">{t('cast.noFaction')}</option>
            {#each factions as f (f.id)}
              <option value={f.id}>{f.name}</option>
            {/each}
          </select>
        </label>
        {#if draft.factionId}
          <label class="field">
            <span class="label">{t('cast.rank')}</span>
            <input bind:value={draft.rank} placeholder={t('cast.rankPlaceholder')} {disabled} />
          </label>
        {/if}
      </div>

      <div class="grid">
        <label class="field grow">
          <span class="label">{t('cast.shortTermGoal')}</span>
          <input bind:value={draft.shortTermGoal}
                 placeholder={t('cast.shortTermGoalPlaceholder')} {disabled} />
        </label>
        <label class="field">
          <span class="label">{t('cast.goalStatus')}</span>
          <select bind:value={draft.goalStatus} {disabled}>
            {#each goalStatuses as g (g)}
              <option value={g}>{t(`goal.${g}`)}</option>
            {/each}
          </select>
        </label>
      </div>

      <label class="field">
        <span class="label">{t('cast.nextStep')}</span>
        <input bind:value={draft.nextStep} placeholder={t('cast.nextStepPlaceholder')} {disabled} />
      </label>

      <div class="grid">
        <label class="field">
          <span class="label">{t('cast.disposition')}</span>
          <select bind:value={draft.disposition} {disabled}>
            {#each [3, 2, 1, 0, -1, -2, -3] as v (v)}
              <option value={v}>{t(`disposition.${v}`)}</option>
            {/each}
          </select>
        </label>
        <!-- A second axis, beside the feeling rather than folded into it: somebody can
             distrust the player and still be close to them, and that is the interesting row
             rather than a contradiction. It has no "why" field because nothing writes one —
             Go raises it a rung on a clean advance and the episodes carry the history. -->
        <label class="field">
          <span class="label">{t('cast.closeness')}</span>
          <select bind:value={draft.closeness} {disabled}>
            {#each [0, 1, 2, 3] as v (v)}
              <option value={v}>{t(`closeness.${v}`)}</option>
            {/each}
          </select>
        </label>
        <label class="field grow">
          <span class="label">{t('cast.dispositionReason')}</span>
          <input bind:value={draft.dispositionReason}
                 placeholder={t('cast.dispositionReasonPlaceholder')} {disabled} />
        </label>
      </div>
    </div>
  </div>
{/if}

<!-- One Save, below everything it writes. Traits, conditions, gear and the portrait are not
     under it: each is its own call the moment it is made, which is why the button says what
     it covers rather than just "Save". -->
<div class="save-row">
  {@render actions()}
  <span class="hint">{t('sheet.saveHint')}</span>
</div>

<style>
  h3 { margin: 0; font-size: 1rem; font-weight: 600; }

  /* Divides the one panel into what this character is called, what they are, and what has
     happened to them, without splitting it into three cards again. */
  hr { inline-size: 100%; border: 0; border-block-start: 1px solid var(--border); margin: 0; }

  .card {
    display: flex;
    flex-direction: column;
    gap: 0.85rem;
    padding: 1.15rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .identity { gap: 1rem; }
  .field.grow { flex: 1; min-inline-size: 0; }
  .save-row { display: flex; align-items: center; gap: 0.7rem; flex-wrap: wrap; }
  .grid { display: flex; flex-wrap: wrap; gap: 0.7rem; align-items: flex-end; }

  input, select {
    inline-size: 100%;
    padding-block: 0.5rem;
    padding-inline: 0.7rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
  }

  /* Folded rather than unmounted: the description editor holds a draft and the gear panel
     holds a half-filled add form, and collapsing a section must not discard either. */
  .body { display: flex; flex-direction: column; gap: 0.85rem; }
  .body.folded { display: none; }

  .disclose {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0;
    border: 0;
    background: transparent;
    color: var(--fg);
    font: inherit;
    text-align: start;
    cursor: pointer;
  }

  .caret { display: inline-block; font-size: 0.7rem; transition: transform 120ms ease; }
  .caret.open { transform: rotate(90deg); }
  .section { font-size: 1rem; font-weight: 600; }
  .count {
    margin-inline-start: auto;
    font-size: 0.8rem;
    color: var(--fg-faint);
    font-variant-numeric: tabular-nums;
  }

  button {
    padding-block: 0.5rem;
    padding-inline: 0.9rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: var(--accent);
    color: var(--accent-fg);
    font: inherit;
    font-weight: 600;
    cursor: pointer;
  }

  button:disabled { opacity: 0.55; cursor: default; }

  .tags { list-style: none; margin: 0; padding: 0; display: flex; flex-wrap: wrap; gap: 0.45rem; }

  .tags li {
    display: inline-flex;
    align-items: center;
    gap: 0.45rem;
    padding-block: 0.3rem;
    padding-inline: 0.6rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    font-size: 0.88rem;
    background: var(--bg-input);
  }

  .tags li.positive { border-color: color-mix(in srgb, var(--ok) 45%, var(--border)); }
  .tags li.negative { border-color: color-mix(in srgb, var(--bad) 45%, var(--border)); }

  .sign { font-variant-numeric: tabular-nums; font-weight: 700; font-size: 0.8rem; color: var(--fg-muted); }
  .tag-label { color: var(--fg); }
  .scope { font-size: 0.75rem; color: var(--fg-faint); }

  .x {
    padding: 0;
    inline-size: 1.1rem;
    block-size: 1.1rem;
    line-height: 1;
    border-radius: 50%;
    background: transparent;
    color: var(--fg-faint);
    font-size: 1rem;
  }

  .x:hover:not(:disabled) { color: var(--bad); }

  .add { display: flex; gap: 0.5rem; }
  .add input { flex: 1; }
  .add select { inline-size: auto; }
</style>
