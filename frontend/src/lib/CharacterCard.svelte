<script lang="ts">
  // The eight-field description, shared by the player's sheet and the cast editor.
  //
  // One component rather than two forms: the fields, their order, their limits and their
  // placeholders are identical for a player character and an NPC, and two copies of an
  // eight-field form drift within a week.
  import { untrack } from 'svelte';
  import { CharacterService } from '../../bindings/ipg/internal/app';
  import type { Card } from '../../bindings/ipg/internal/store/models';
  import type {
    AcceptInput,
    Composition,
    Proposals,
    TraitProposal,
    Accepted,
  } from '../../bindings/ipg/internal/app/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  /** What the composer may set that lives on the parent's form, not on the card. */
  export type MetaPatch = {
    name?: string;
    persona?: string;
    voice?: string;
    disposition?: number;
    dispositionReason?: string;
    /**
     * Set only when the goal rows were actually ticked. Accept writes these server-side, so a
     * parent editing a copy of the state would otherwise send its stale value back on the next
     * Save and undo what was just accepted.
     */
    longTermGoal?: string;
    shortTermGoal?: string;
  };

  let {
    campaignId,
    characterId,
    name,
    card,
    notes = '',
    kind = 'npc',
    heading = true,
    disabled = false,
    onchange,
    onnotes,
    onmeta,
    onpending,
    onaccepted,
  }: {
    campaignId: string;
    /** Empty for a character not saved yet: a trait needs a row to attach to. */
    characterId: string;
    name: string;
    card: Card;
    /** The freeform description the card was composed from. Never reaches a prompt in play. */
    notes?: string;
    /** A player character is never given their own secrets in the Narrator's prompt. */
    kind?: string;
    /** False where the caller already titles the section this sits in, as the sheet does. */
    heading?: boolean;
    disabled?: boolean;
    onchange: (card: Card) => void;
    onnotes?: (notes: string) => void;
    /** Name, summary, voice and disposition belong to the parent's form, not to the card. */
    onmeta?: (patch: MetaPatch) => void;
    /**
     * Traits and goals accepted for a character who has no row yet. The parent commits them
     * once Save has created one — the same deferral the imported card and portrait already use.
     */
    onpending?: (accept: AcceptInput) => void;
    onaccepted?: (result: Accepted) => void;
  } = $props();

  // Matches store.MaxCardField. Duplicated rather than fetched: it is a number in a label,
  // and the store trims to it whatever the form allows through.
  const MAX = 600;
  // Matches store.MaxNotes.
  const MAX_NOTES = 4000;

  // A local copy seeded once, following RuleEditor: the parent owns the saved card, and
  // typing here must not mutate it until the caller asks for the change.
  let draft = $state<Card>(untrack(() => ({ ...card })));
  let notesDraft = $state(untrack(() => notes));

  // Authoring order, deliberately not the order the prompt ranks them in. This is the list
  // the user thinks in; the model's priorities are internal/memory's business.
  const fields = $derived([
    { key: 'appearance' as const, label: t('card.appearance'), hint: '' },
    { key: 'manner' as const, label: t('card.manner'), hint: '' },
    { key: 'background' as const, label: t('card.background'), hint: '' },
    { key: 'beliefs' as const, label: t('card.beliefs'), hint: '' },
    { key: 'fears' as const, label: t('card.fears'), hint: '' },
    { key: 'relationships' as const, label: t('card.relationships'), hint: '' },
    {
      key: 'secrets' as const,
      label: t('card.secrets'),
      hint: kind === 'pc' ? t('card.secretsHint') : '',
    },
    { key: 'speech' as const, label: t('card.speech'), hint: '' },
  ]);

  function edited() {
    onchange({ ...draft });
  }

  // --- composing from notes ------------------------------------------------------------
  //
  // Write the character however you think of them, and have the model file it. The result is
  // a proposal like any other: it lands in a review, not in the fields.

  // Open when there is something to see or nothing else to do — a character with a written
  // card is being edited, not invented, and the notes should not be in the way.
  let notesOpen = $state(
    untrack(() => !!notes.trim() || Object.values(card).every((v) => !String(v ?? '').trim())),
  );
  let composing = $state(false);
  let composition = $state<Composition | null>(null);
  /** Ticked field rows, by key. Everything starts ticked; untick what you disagree with. */
  let takeField = $state<Record<string, boolean>>({});
  let takeDisposition = $state(false);

  // Labels for the rows the composer can fill that are not card fields. The three the parent
  // owns come first, in the order the forms put them.
  const metaLabels = $derived<Record<string, string>>({
    name: t('cast.name'),
    persona: t('cast.persona'),
    voice: t('cast.voice'),
  });
  const fieldLabel = (key: string) => metaLabels[key] ?? t(`card.${key}`);

  const composedFields = $derived(composition?.fields ?? []);
  const pickedFields = $derived(composedFields.filter((f) => takeField[f.key]));

  function notesEdited() {
    onnotes?.(notesDraft);
  }

  async function compose() {
    composing = true;
    inferError = '';
    composition = null;
    proposals = null;
    try {
      const got = await CharacterService.Compose({
        campaignId,
        characterId,
        name,
        kind,
        notes: notesDraft,
        card: draft,
      } as any);
      composition = got;
      takeField = Object.fromEntries((got.fields ?? []).map((f) => [f.key, true]));
      takeDisposition = got.hasDisposition;
      // The trait and goal half renders through the panel that already exists, so a reading
      // looks the same however it was asked for.
      proposals = got.errorCode ? null : got.proposals;
      if (proposals) {
        chosen = Object.fromEntries((proposals.traits ?? []).map((p) => [p.slug, !p.existing]));
        takeLong = !!proposals.longTermGoal;
        takeShort = !!proposals.shortTermGoal;
      }
    } catch (e) {
      inferError = codeOf(e);
    } finally {
      composing = false;
    }
  }

  // --- reading the description -------------------------------------------------------
  //
  // Propose, then accept. Nothing here writes: a wrong trait is not a visible error, it is a
  // silent ±1 on every future roll, so it takes a tick from a person to become real.

  let reading = $state(false);
  let proposals = $state<Proposals | null>(null);
  let inferError = $state('');
  /** Ticked rows, by slug. Everything starts ticked; untick what you disagree with. */
  let chosen = $state<Record<string, boolean>>({});
  let takeLong = $state(false);
  let takeShort = $state(false);

  const busy = $derived(reading || composing);
  const empty = $derived(Object.values(draft).every((v) => !String(v ?? '').trim()));
  const picked = $derived((proposals?.traits ?? []).filter((p) => chosen[p.slug]));
  const nothingProposed = $derived(
    proposals !== null &&
      !proposals.errorCode &&
      (proposals.traits ?? []).length === 0 &&
      !proposals.longTermGoal &&
      !proposals.shortTermGoal,
  );
  /** A composition that filed nothing at all — worth saying so rather than showing a blank panel. */
  const nothingComposed = $derived(
    composition !== null && !composition.errorCode && composedFields.length === 0,
  );
  const selected = $derived(
    pickedFields.length + picked.length + (takeDisposition ? 1 : 0) +
      (takeLong ? 1 : 0) + (takeShort ? 1 : 0),
  );
  const reviewing = $derived(proposals !== null || composition !== null);

  async function infer() {
    reading = true;
    inferError = '';
    proposals = null;
    composition = null;
    try {
      const got = await CharacterService.Infer({
        campaignId,
        characterId,
        name,
        kind,
        card: draft,
      } as any);
      proposals = got;
      // Default every row on, as agreed: the common case is accepting most of a reading.
      // An existing trait is left off — it would change nothing, and offering it ticked
      // makes the count lie about what is about to happen.
      chosen = Object.fromEntries((got.traits ?? []).map((p) => [p.slug, !p.existing]));
      takeLong = !!got.longTermGoal;
      takeShort = !!got.shortTermGoal;
    } catch (e) {
      inferError = codeOf(e);
    } finally {
      reading = false;
    }
  }

  function discard() {
    proposals = null;
    composition = null;
  }

  async function accept() {
    reading = true;
    try {
      // Fields first, and locally: they land in the unsaved draft, so a failure on the trait
      // half cannot cost the author the composition they were looking at.
      if (pickedFields.length > 0 || takeDisposition) {
        const meta: MetaPatch = {};
        for (const f of pickedFields) {
          if (f.key in draft) {
            (draft as any)[f.key] = f.proposed;
          } else {
            (meta as any)[f.key] = f.proposed;
          }
        }
        if (takeDisposition && composition) {
          meta.disposition = composition.disposition;
          meta.dispositionReason = composition.dispositionReason;
        }
        edited();
        if (Object.keys(meta).length > 0) onmeta?.(meta);
      }

      if (proposals && (picked.length > 0 || takeLong || takeShort)) {
        const ticked: AcceptInput = {
          campaignId,
          characterId,
          traits: picked as TraitProposal[],
          setLongTerm: takeLong,
          longTermGoal: proposals.longTermGoal,
          setShortTerm: takeShort,
          shortTermGoal: proposals.shortTermGoal,
        } as AcceptInput;

        // What Accept is about to write, mirrored into whatever the parent is editing. Only
        // the rows that were ticked: assigning the whole state back would clobber a goal the
        // author had already typed into the form.
        const goals: MetaPatch = {};
        if (takeLong) goals.longTermGoal = proposals.longTermGoal;
        if (takeShort) goals.shortTermGoal = proposals.shortTermGoal;
        if (Object.keys(goals).length > 0) onmeta?.(goals);

        if (characterId) {
          onaccepted?.(await CharacterService.Accept(ticked as any));
        } else {
          // No row to attach a trait to yet. The parent commits these the moment Save
          // creates one, exactly as it does for an imported card and portrait.
          onpending?.(ticked);
        }
      }
      discard();
    } catch (e) {
      inferError = codeOf(e);
    } finally {
      reading = false;
    }
  }
</script>

<div class="card-fields">
  {#if heading}
    <div class="head">
      <span class="label">{t('card.title')}</span>
    </div>
  {/if}
  <span class="hint">{t('card.hint')}</span>

  <div class="notes">
    <button
      type="button"
      class="disclose"
      aria-expanded={notesOpen}
      onclick={() => (notesOpen = !notesOpen)}
    >
      <span class="caret" class:open={notesOpen}>▸</span>
      {t('compose.title')}
    </button>

    {#if notesOpen}
      <span class="hint">{t('compose.hint')}</span>
      <textarea
        bind:value={notesDraft}
        oninput={notesEdited}
        placeholder={t('compose.placeholder')}
        maxlength={MAX_NOTES}
        rows="6"
        {disabled}
      ></textarea>
      <div class="read">
        <button
          type="button"
          onclick={compose}
          disabled={disabled || busy || !notesDraft.trim()}
        >
          {composing ? t('compose.working') : t('compose.button')}
        </button>
        <span class="count" class:full={notesDraft.length >= MAX_NOTES}>
          {t('card.count', { n: notesDraft.length, max: MAX_NOTES })}
        </span>
        <!-- The one thing an author needs to know about this box: it is a source, not a
             description. The card below is what the agents read. -->
        <span class="hint">{t('compose.private')}</span>
      </div>
    {/if}
  </div>

  <div class="grid">
    {#each fields as field (field.key)}
      <label class="field">
        <span class="row">
          <span class="name">{field.label}</span>
          <span class="count" class:full={(draft[field.key] ?? '').length >= MAX}>
            {t('card.count', { n: (draft[field.key] ?? '').length, max: MAX })}
          </span>
        </span>
        <textarea
          bind:value={draft[field.key]}
          oninput={edited}
          placeholder={t(`card.${field.key}Placeholder`)}
          maxlength={MAX}
          rows="2"
          {disabled}
        ></textarea>
        {#if field.hint}
          <span class="hint">{field.hint}</span>
        {/if}
      </label>
    {/each}
  </div>

  <div class="read">
    <button type="button" class="ghost" onclick={infer} disabled={disabled || busy || empty || !characterId}>
      {reading && !composition ? t('infer.working') : t('infer.button')}
    </button>
    <span class="hint">{characterId ? t('infer.hint') : t('infer.saveFirst')}</span>
  </div>

  {#if inferError}
    <p class="error">{tError(inferError)}</p>
  {/if}

  {#if composition?.errorCode}
    <!-- A turn in progress or an unreachable model. States, not exceptions. -->
    <p class="error">{tError(composition.errorCode)}</p>
  {:else if reviewing}
    {#if proposals?.errorCode && !composition}
      <p class="error">{tError(proposals.errorCode)}</p>
    {:else if nothingComposed && !proposals}
      <p class="hint">{t('compose.none')}</p>
    {:else if nothingProposed && !composition}
      <p class="hint">{t('infer.none')}</p>
    {:else}
      <div class="proposals">
        {#if composedFields.length > 0}
          <span class="label">{t('compose.fields')}</span>
          <ul class="rows">
            {#each composedFields as f (f.key)}
              <li>
                <label>
                  <input type="checkbox" bind:checked={takeField[f.key]} disabled={busy} />
                  <span class="slug">{fieldLabel(f.key)}</span>
                  <span class="why">{f.proposed}</span>
                  {#if f.current}
                    <!-- What would be replaced, spelled out: overwriting something the author
                         wrote by hand without saying so is the one thing this panel prevents. -->
                    <span class="badge dim">{t('infer.replaces', { current: f.current })}</span>
                  {/if}
                </label>
              </li>
            {/each}
            {#if composition?.hasDisposition}
              <li>
                <label>
                  <input type="checkbox" bind:checked={takeDisposition} disabled={busy} />
                  <span class="slug">{t('compose.disposition')}</span>
                  <!-- A feeling in words, never a number: "distrusts you" drives behaviour
                       and "-2" does not. -->
                  <span class="why">
                    {t(`disposition.${composition.disposition}`)}
                    {#if composition.dispositionReason}— {composition.dispositionReason}{/if}
                  </span>
                </label>
              </li>
            {/if}
          </ul>
        {/if}

        {#if composition && (composition.shortened ?? []).length > 0}
          <span class="hint warn">
            {t('compose.shortened', { fields: (composition.shortened ?? []).join(', ') })}
          </span>
        {/if}

        {#if composition && proposals?.errorCode}
          <!-- The composition survived and only the reading failed. Saying which half went
               wrong is the difference between "try again" and "the fields are fine". -->
          <span class="hint warn">{tError(proposals.errorCode)}</span>
        {/if}

        {#if (proposals?.traits ?? []).length > 0}
          <span class="label">{t('infer.traits')}</span>
          <ul class="rows">
            {#each proposals?.traits ?? [] as p (p.slug)}
              <li class:muted={p.existing}>
                <label>
                  <input type="checkbox" bind:checked={chosen[p.slug]} disabled={busy} />
                  <span class="sign" class:positive={p.polarity > 0} class:negative={p.polarity < 0}>
                    {p.polarity > 0 ? '+1' : '−1'}
                  </span>
                  <span class="slug">{p.label || p.slug}</span>
                  <!-- The reason is what makes review possible: a proposal nobody can check
                       is a proposal nobody should accept. -->
                  <span class="why">{p.why}</span>
                  {#if p.known}<span class="badge">{t('infer.known')}</span>{/if}
                  {#if p.existing}<span class="badge dim">{t('infer.existing')}</span>{/if}
                </label>
              </li>
            {/each}
          </ul>
        {/if}

        {#if proposals?.longTermGoal || proposals?.shortTermGoal}
          <span class="label">{t('infer.goals')}</span>
          <ul class="rows">
            {#if proposals?.longTermGoal}
              <li>
                <label>
                  <input type="checkbox" bind:checked={takeLong} disabled={busy} />
                  <span class="slug">{t('infer.longTermGoal')}</span>
                  <span class="why">{proposals.longTermGoal}</span>
                  {#if proposals.currentLongTermGoal}
                    <span class="badge dim">
                      {t('infer.replaces', { current: proposals.currentLongTermGoal })}
                    </span>
                  {/if}
                </label>
              </li>
            {/if}
            {#if proposals?.shortTermGoal}
              <li>
                <label>
                  <input type="checkbox" bind:checked={takeShort} disabled={busy} />
                  <span class="slug">{t('infer.shortTermGoal')}</span>
                  <span class="why">{proposals.shortTermGoal}</span>
                  {#if proposals.currentShortTermGoal}
                    <span class="badge dim">
                      {t('infer.replaces', { current: proposals.currentShortTermGoal })}
                    </span>
                  {/if}
                </label>
              </li>
            {/if}
          </ul>
        {/if}

        {#if !characterId && ((proposals?.traits ?? []).length > 0 || proposals?.longTermGoal)}
          <span class="hint">{t('compose.traitsAfterSave')}</span>
        {/if}

        <div class="row">
          <button type="button" onclick={accept} disabled={busy || selected === 0}>
            {selected > 0 ? t('infer.accept', { n: selected }) : t('infer.acceptNothing')}
          </button>
          <button type="button" class="ghost" onclick={discard} disabled={busy}>
            {t('infer.discard')}
          </button>
        </div>
      </div>
    {/if}
  {/if}
</div>

<style>
  .card-fields {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
  }

  .hint.warn { color: var(--bad); }

  .notes {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    padding: 0.6rem 0.75rem;
    border: 1px dashed var(--border);
    border-radius: 10px;
  }

  .disclose {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    align-self: flex-start;
    padding: 0;
    border: none;
    background: transparent;
    color: var(--fg-muted);
    font: inherit;
    font-size: 0.85rem;
    font-weight: 600;
    cursor: pointer;
  }

  .caret {
    display: inline-block;
    font-size: 0.7rem;
    transition: transform 120ms ease;
  }

  .caret.open { transform: rotate(90deg); }

  /* Two columns so eight fields read as four rows rather than a wall. Collapses to one on a
     narrow window, where a two-column textarea is unusable. */
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(16rem, 1fr));
    gap: 0.75rem;
    margin-block-start: 0.25rem;
  }

  /* Tighter than the global, and shrinkable inside the two-column grid. */
  .field {
    gap: 0.3rem;
    min-inline-size: 0;
  }

  .row {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 0.5rem;
  }

  .name {
    font-size: 0.82rem;
    font-weight: 600;
    color: var(--fg-muted);
  }

  .count {
    font-size: 0.72rem;
    color: var(--fg-faint);
    font-variant-numeric: tabular-nums;
  }

  .count.full {
    color: var(--bad);
  }

  textarea {
    inline-size: 100%;
    padding-block: 0.5rem;
    padding-inline: 0.65rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
    font-size: 0.92rem;
    resize: vertical;
  }

  textarea:disabled {
    opacity: 0.6;
  }

  .read {
    display: flex;
    align-items: center;
    gap: 0.7rem;
    flex-wrap: wrap;
    margin-block-start: 0.35rem;
  }

  .proposals {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    padding: 0.75rem 0.85rem;
    border: 1px solid color-mix(in srgb, var(--accent) 35%, var(--border));
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .rows {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .rows label {
    display: flex;
    align-items: baseline;
    gap: 0.5rem;
    flex-wrap: wrap;
    padding-block: 0.2rem;
    cursor: pointer;
  }

  .rows li.muted { opacity: 0.55; }

  .sign {
    font-variant-numeric: tabular-nums;
    font-size: 0.78rem;
    font-weight: 700;
  }
  .sign.positive { color: var(--ok); }
  .sign.negative { color: var(--bad); }

  .slug { font-weight: 600; }

  .why {
    flex: 1;
    min-inline-size: 10rem;
    font-size: 0.85rem;
    color: var(--fg-muted);
  }

  .badge {
    padding-block: 0.05rem;
    padding-inline: 0.4rem;
    border-radius: 999px;
    background: color-mix(in srgb, var(--accent) 20%, transparent);
    color: var(--accent);
    font-size: 0.68rem;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }

  .badge.dim {
    background: color-mix(in srgb, var(--fg-faint) 20%, transparent);
    color: var(--fg-faint);
    text-transform: none;
    letter-spacing: 0;
    font-weight: 500;
  }

  .row { display: flex; gap: 0.5rem; margin-block-start: 0.3rem; }

  button {
    padding-block: 0.45rem;
    padding-inline: 0.9rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: var(--accent);
    color: var(--accent-fg);
    font: inherit;
    font-size: 0.9rem;
    font-weight: 600;
    cursor: pointer;
  }

  button:disabled { opacity: 0.55; cursor: default; }
  button.ghost { background: transparent; border-color: var(--border); color: var(--fg); }
</style>
