<script lang="ts">
  import { CastService, CharacterService, PortraitService } from '../../bindings/ipg';
  import type { AcceptInput, CastView, CastMember, NPCInput } from '../../bindings/ipg/models';
  import type { Card } from '../../bindings/ipg/internal/store/models';
  import { Scope } from '../../bindings/ipg/internal/rules/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import Avatar from './Avatar.svelte';
  import PortraitPicker from './PortraitPicker.svelte';
  import CharacterCard from './CharacterCard.svelte';

  let { campaignId }: { campaignId: string } = $props();

  let view = $state<CastView | null>(null);
  let errorCode = $state('');
  let busy = $state(false);
  let editing = $state('');
  let inspecting = $state('');

  let draft = $state<NPCInput>(blank());

  // The card travels with the member, so the editor already has it; it is saved by its own
  // button rather than with the rest, because it is loaded and written by character id.
  let card = $state<Card | null>(null);
  let cardDirty = $state(false);

  // The notes the card was composed from, saved with it. Never part of the card itself: the
  // card is what the agents read every turn, the notes are only the source it was filed from.
  let notes = $state('');
  let notesDirty = $state(false);

  // Traits and goals accepted for an NPC who has no row yet. Held until Save creates one,
  // exactly as an imported card and portrait are.
  let pendingAccept = $state<AcceptInput | null>(null);

  // A brand-new NPC has no id, so there is nothing to attach a card or a trait to until they
  // are saved — the same reason the portrait picker waits.
  let newTrait = $state('');
  let newPolarity = $state(1);

  function blankCard(): Card {
    return {
      appearance: '', manner: '', background: '', beliefs: '',
      fears: '', relationships: '', secrets: '', speech: '',
    } as Card;
  }

  function blank(): NPCInput {
    return {
      campaignId, id: '', name: '', persona: '', voice: '',
      longTermGoal: '', shortTermGoal: '', goalStatus: 'active', nextStep: '',
      disposition: 0, dispositionReason: '', factionId: '', rank: '',
    } as NPCInput;
  }

  function fromMember(m: CastMember): NPCInput {
    return {
      campaignId,
      id: m.character.id,
      name: m.character.name,
      persona: m.character.persona,
      voice: m.character.voice,
      longTermGoal: m.state.longTermGoal,
      shortTermGoal: m.state.shortTermGoal,
      goalStatus: m.state.goalStatus || 'active',
      nextStep: m.state.nextStep,
      disposition: m.state.disposition,
      dispositionReason: m.state.dispositionReason,
      factionId: m.factionId,
      rank: m.rank,
    } as NPCInput;
  }

  // The member currently open in the editor. A brand new NPC has no id yet, and therefore
  // nothing to attach a portrait to until they are saved.
  const editingMember = $derived((view?.members ?? []).find((m) => m.character.id === draft.id));

  // Same split as the player's sheet: what the character IS, versus what has happened to
  // them. Only the first is authored; conditions arrive from play and can only be cleared.
  const editingTraits = $derived(
    (editingMember?.tags ?? []).filter((tg) => tg.scope === Scope.ScopePermanent),
  );
  const editingConditions = $derived(
    (editingMember?.tags ?? []).filter((tg) => tg.scope !== Scope.ScopePermanent),
  );

  async function addTrait(event: Event) {
    event.preventDefault();
    if (!draft.id || !newTrait.trim()) return;
    const ok = await run(async () => {
      await CharacterService.AddTrait({
        campaignId,
        characterId: draft.id,
        slug: newTrait,
        label: newTrait,
        polarity: newPolarity,
      });
      return CastService.View(campaignId);
    });
    if (ok) newTrait = '';
  }

  async function removeTrait(slug: string) {
    if (!draft.id) return;
    await run(async () => {
      await CharacterService.RemoveTrait(campaignId, draft.id, slug);
      return CastService.View(campaignId);
    });
  }

  // A card somebody else wrote. It lands as a NEW character and as a DRAFT: the parser drops
  // the fields whose purpose is to override this app's own instructions, but a mapping is
  // still a guess, and nothing is written until the author has looked at it.
  let importShortened = $state<string[]>([]);
  let pendingPortrait = $state('');

  async function importCard(event: Event) {
    const input = event.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    input.value = ''; // so choosing the same file twice fires again
    if (!file) return;

    const dataURL = await new Promise<string>((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(String(reader.result ?? ''));
      reader.onerror = () => reject(reader.error);
      reader.readAsDataURL(file);
    });

    busy = true;
    errorCode = '';
    try {
      const got = await CharacterService.Import(dataURL);
      if (got.errorCode) {
        errorCode = got.errorCode;
        return;
      }
      draft = { ...blank(), name: got.name, persona: got.persona };
      card = got.card;
      cardDirty = false;
      // The card's own prose, ready to be structured. An import fills three of eight fields;
      // one click on Structure fills the rest, and until then the direct mapping stands.
      notes = got.notes;
      notesDirty = !!got.notes;
      pendingAccept = null;
      importShortened = got.shortened ?? [];
      pendingPortrait = got.portraitDataUrl;
      editing = 'new';
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  // Opening an editor. The notes are fetched rather than carried on CastView: they are read
  // by one button on one screen, and putting them on the roster would drag every character's
  // draft text through a view the play screen also refreshes.
  function newMember() {
    draft = blank();
    card = blankCard();
    notes = '';
    cardDirty = false;
    notesDirty = false;
    pendingAccept = null;
    importShortened = [];
    editing = 'new';
  }

  async function openMember(m: CastMember) {
    // Fetched BEFORE the editor opens. CharacterCard seeds its local draft once, so notes
    // arriving a moment after it mounts would never appear in the box.
    let loaded = '';
    try {
      loaded = await CharacterService.Notes(campaignId, m.character.id);
    } catch (e) {
      errorCode = codeOf(e);
    }
    draft = fromMember(m);
    card = { ...m.card };
    notes = loaded;
    cardDirty = false;
    notesDirty = false;
    pendingAccept = null;
    importShortened = [];
    editing = m.character.id;
  }

  async function saveCard() {
    if (!draft.id || !card) return;
    const saving = card;
    const savingNotes = notesDirty ? notes : null;
    const ok = await run(async () => {
      await CharacterService.SaveCard(campaignId, draft.id, saving);
      // One edit: the notes and the card they were filed into are saved together.
      if (savingNotes !== null) await CharacterService.SaveNotes(campaignId, draft.id, savingNotes);
      return CastService.View(campaignId);
    });
    if (ok) {
      cardDirty = false;
      notesDirty = false;
    }
  }

  $effect(() => {
    const id = campaignId;
    void (async () => {
      try {
        view = await CastService.View(id);
        errorCode = '';
      } catch (e) {
        errorCode = codeOf(e);
      }
    })();
  });

  async function run(fn: () => Promise<CastView>) {
    busy = true;
    try {
      view = await fn();
      errorCode = '';
      return true;
    } catch (e) {
      errorCode = codeOf(e);
      return false;
    } finally {
      busy = false;
    }
  }

  // Reload after a portrait changes: the version lives on the character row, and the picker
  // deliberately reports only that it changed rather than rewriting the view itself.
  function refresh() {
    void run(() => CastService.View(campaignId));
  }

  async function save(event: Event) {
    event.preventDefault();
    const drafted = card;
    const draftedNotes = notes;
    const accepting = pendingAccept;
    const portrait = pendingPortrait;
    if (!(await run(() => CastService.Save(draft)))) return;

    // An imported or composed character exists only now, so everything that needs a character
    // id is committed here — together, so the text, the face and the traits never disagree
    // about whether the character was written.
    if (!draft.id && drafted) {
      const created = (view?.members ?? []).find((m) => m.character.name === draft.name);
      if (created) {
        await run(async () => {
          await CharacterService.SaveCard(campaignId, created.character.id, drafted);
          if (draftedNotes.trim()) {
            await CharacterService.SaveNotes(campaignId, created.character.id, draftedNotes);
          }
          if (accepting) {
            await CharacterService.Accept({ ...accepting, characterId: created.character.id } as any);
          }
          if (portrait) await PortraitService.Set(created.character.id, portrait);
          return CastService.View(campaignId);
        });
      }
    }
    pendingAccept = null;
    pendingPortrait = '';
    importShortened = [];
    notesDirty = false;
    editing = '';
  }
</script>

<section class="panel">
  <header class="head">
    <div>
      <h2>{t('cast.title')}</h2>
      <p class="hint">{t('cast.hint')}</p>
    </div>
    {#if editing !== 'new'}
      <div class="head-actions">
        <label class="import ghost">
          {t('cast.import')}
          <input type="file" accept=".json,.png,application/json,image/png" onchange={importCard} />
        </label>
        <button onclick={newMember}>
          {t('cast.new')}
        </button>
      </div>
    {/if}
  </header>

  {#if errorCode}
    <p class="error">{tError(errorCode)}</p>
  {/if}

  {#if editing}
    <form class="editor" onsubmit={save}>
      {#if editingMember}
        <PortraitPicker
          characterId={editingMember.character.id}
          name={editingMember.character.name}
          version={editingMember.character.portraitVersion}
          hasPortrait={editingMember.character.hasPortrait}
          onchange={() => refresh()}
        />
      {/if}

      <div class="grid">
        <label class="field grow">
          <span class="label">{t('cast.name')}</span>
          <input bind:value={draft.name} placeholder={t('cast.namePlaceholder')} required />
        </label>
        <label class="field">
          <span class="label">{t('cast.faction')}</span>
          <select bind:value={draft.factionId}>
            <option value="">{t('cast.noFaction')}</option>
            {#each view?.factions ?? [] as f (f.id)}
              <option value={f.id}>{f.name}</option>
            {/each}
          </select>
        </label>
        {#if draft.factionId}
          <label class="field">
            <span class="label">{t('cast.rank')}</span>
            <input bind:value={draft.rank} placeholder={t('cast.rankPlaceholder')} />
          </label>
        {/if}
      </div>

      <label class="field">
        <span class="label">{t('cast.persona')}</span>
        <textarea bind:value={draft.persona} rows="2" placeholder={t('cast.personaPlaceholder')}></textarea>
      </label>

      <label class="field">
        <span class="label">{t('cast.voice')}</span>
        <input bind:value={draft.voice} placeholder={t('cast.voicePlaceholder')} />
      </label>

      {#if importShortened.length > 0}
        <p class="hint warn">{t('cast.importShortened', { fields: importShortened.join(', ') })}</p>
      {/if}

      {#if card && (draft.id || editing === 'new')}
        <!-- Keyed on who is being edited. The member list stays on screen under the open
             editor, so switching to another one leaves this {#if} true and Svelte reuses the
             component — and CharacterCard seeds its local draft once, with untrack, so
             without a key it would go on showing the previous character's description. -->
        {#key editing}
        <div class="subcard">
          <CharacterCard
            {campaignId}
            characterId={draft.id}
            name={draft.name}
            {card}
            {notes}
            disabled={busy}
            onchange={(next) => { card = next; cardDirty = true; }}
            onnotes={(next) => { notes = next; notesDirty = true; }}
            onmeta={(patch) => {
              // Name, summary, voice and disposition live on this form, not on the card.
              if (patch.name) draft.name = patch.name;
              if (patch.persona) draft.persona = patch.persona;
              if (patch.voice) draft.voice = patch.voice;
              if (patch.disposition !== undefined) draft.disposition = patch.disposition;
              if (patch.dispositionReason !== undefined) {
                draft.dispositionReason = patch.dispositionReason;
              }
            }}
            onpending={(accept) => { pendingAccept = accept; }}
            onaccepted={() => { void run(() => CastService.View(campaignId)); }}
          />
          <div class="row">
            <button
              type="button"
              onclick={saveCard}
              disabled={busy || !draft.id || (!cardDirty && !notesDirty)}
            >
              {t('card.save')}
            </button>
          </div>
        </div>
        {/key}

        <div class="subcard">
          <span class="label">{t('sheet.traits')}</span>
          <span class="hint">{t('sheet.traitsHint')}</span>
          {#if editingTraits.length === 0}
            <span class="hint">{t('sheet.noTraits')}</span>
          {:else}
            <ul class="tags editable">
              {#each editingTraits as tag (tag.slug)}
                <li class:positive={tag.polarity > 0} class:negative={tag.polarity < 0}>
                  <span class="sign">{tag.polarity > 0 ? '+1' : '−1'}</span>
                  {tag.label}
                  <button type="button" class="x" onclick={() => removeTrait(tag.slug)}
                          disabled={busy} aria-label={t('sheet.remove')}>×</button>
                </li>
              {/each}
            </ul>
          {/if}
          <div class="row">
            <input bind:value={newTrait} placeholder={t('sheet.traitPlaceholder')} />
            <select bind:value={newPolarity}>
              <option value={1}>+1</option>
              <option value={-1}>−1</option>
            </select>
            <button type="button" onclick={addTrait} disabled={busy || !newTrait.trim()}>
              {t('sheet.addTrait')}
            </button>
          </div>

          {#if editingConditions.length > 0}
            <span class="hint">{t('sheet.conditions')}</span>
            <ul class="tags">
              {#each editingConditions as tag (tag.slug)}
                <li class:positive={tag.polarity > 0} class:negative={tag.polarity < 0}>
                  {tag.polarity > 0 ? '+' : '−'}{tag.label}
                  <span class="scope">{t(`scope.${tag.scope}`)}</span>
                </li>
              {/each}
            </ul>
          {/if}
        </div>
      {/if}

      <div class="grid">
        <label class="field grow">
          <span class="label">{t('cast.longTermGoal')}</span>
          <input bind:value={draft.longTermGoal} placeholder={t('cast.longTermGoalPlaceholder')} />
        </label>
      </div>

      <div class="grid">
        <label class="field grow">
          <span class="label">{t('cast.shortTermGoal')}</span>
          <input bind:value={draft.shortTermGoal} placeholder={t('cast.shortTermGoalPlaceholder')} />
        </label>
        <label class="field">
          <span class="label">{t('cast.goalStatus')}</span>
          <select bind:value={draft.goalStatus}>
            {#each view?.goalStatuses ?? [] as g (g)}
              <option value={g}>{t(`goal.${g}`)}</option>
            {/each}
          </select>
        </label>
      </div>

      <label class="field">
        <span class="label">{t('cast.nextStep')}</span>
        <input bind:value={draft.nextStep} placeholder={t('cast.nextStepPlaceholder')} />
      </label>

      <div class="grid">
        <label class="field">
          <span class="label">{t('cast.disposition')}</span>
          <select bind:value={draft.disposition}>
            {#each [3, 2, 1, 0, -1, -2, -3] as v (v)}
              <option value={v}>{t(`disposition.${v}`)}</option>
            {/each}
          </select>
        </label>
        <label class="field grow">
          <span class="label">{t('cast.dispositionReason')}</span>
          <input bind:value={draft.dispositionReason}
                 placeholder={t('cast.dispositionReasonPlaceholder')} />
        </label>
      </div>

      <div class="actions">
        <button type="submit" disabled={busy}>{t('cast.save')}</button>
        <button type="button" class="ghost" onclick={() => (editing = '')}>{t('cast.cancel')}</button>
      </div>
    </form>
  {/if}

  {#if (view?.members ?? []).length === 0 && !editing}
    <p class="empty">{t('cast.empty')}</p>
  {/if}

  {#each view?.members ?? [] as m (m.character.id)}
    <article class="card">
      <div class="meta">
        <Avatar
          characterId={m.character.id}
          version={m.character.portraitVersion}
          name={m.character.name}
        />
        <strong>{m.character.name}</strong>
        {#if m.character.ephemeral}
          <span class="badge walk-on" title={t('cast.walkOnHint')}>{t('cast.walkOn')}</span>
        {/if}
        <span class="badge feel" class:pos={m.state.disposition > 0} class:neg={m.state.disposition < 0}>
          {t(`disposition.${m.state.disposition}`)}
        </span>
        {#if m.state.shortTermGoal}
          <span class="badge">{t(`goal.${m.state.goalStatus || 'active'}`)}</span>
        {/if}
      </div>

      {#if m.character.persona}<p class="text">{m.character.persona}</p>{/if}
      {#if m.state.shortTermGoal}<p class="goal">→ {m.state.shortTermGoal}</p>{/if}

      {#if (m.tags ?? []).length > 0}
        <ul class="tags">
          {#each m.tags ?? [] as tag (tag.slug)}
            <li class:positive={tag.polarity > 0} class:negative={tag.polarity < 0}>
              {tag.polarity > 0 ? '+' : '−'}{tag.label}
            </li>
          {/each}
        </ul>
      {/if}

      <div class="row">
        <button class="ghost small" onclick={() => void openMember(m)}>
          {t('cast.edit')}
        </button>
        <button class="ghost small"
                onclick={() => (inspecting = inspecting === m.character.id ? '' : m.character.id)}>
          {inspecting === m.character.id ? t('cast.hideDigest') : t('cast.showDigest')}
        </button>
        {#if m.character.ephemeral}
          <button class="ghost small" disabled={busy} title={t('cast.walkOnHint')}
                  onclick={() => run(() => CastService.Keep(campaignId, m.character.id))}>
            {t('cast.keep')}
          </button>
        {/if}
        <button class="ghost small danger" disabled={busy}
                onclick={() => confirm(t('cast.confirmDelete')) && run(() => CastService.Delete(campaignId, m.character.id))}>
          {t('cast.delete')}
        </button>
      </div>

      {#if inspecting === m.character.id}
        <!-- The literal prompt this character receives. Showing it is the fastest way to
             tell whether memory works, rather than guessing from their dialogue. -->
        <div class="digest">
          <span class="label">{t('cast.digest')}</span>
          <p class="hint">{t('cast.digestHint')}</p>
          <pre>{m.digest}</pre>
          <span class="hint">{t('cast.digestTokens', { n: m.digestTokens })}</span>
          {#if m.digestOmitted > 0}
            <!-- The one thing about a budget worth telling an author: text they wrote that
                 the model will never see. Counted with the estimator, never the tokeniser —
                 this view is rebuilt after every edit, and a real token count would be one
                 HTTP round trip per field per character. -->
            <span class="hint warn">{t('cast.digestOverflow', { n: m.digestOmitted })}</span>
          {/if}
        </div>
      {/if}
    </article>
  {/each}
</section>

<style>
  .hint.warn { color: var(--bad); }

  .head-actions { display: flex; align-items: center; gap: 0.5rem; }

  /* A file input styled as a button: no Wails dialog, nothing platform-specific. The label
     carries the button styling because a label is what a hidden file input needs. */
  .import {
    padding-block: 0.5rem;
    padding-inline: 1rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: transparent;
    color: var(--fg);
    font-size: 0.9rem;
    font-weight: 600;
    cursor: pointer;
  }
  .import input { display: none; }

  /* A block inside the editor form, set off from the plain fields around it. */
  .subcard {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    padding: 0.8rem 0.9rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-input);
  }

  .subcard .row { display: flex; gap: 0.5rem; align-items: center; }
  .subcard .row input { flex: 1; }

  .tags.editable li { padding-inline-end: 0.3rem; }
  .tags .sign { font-variant-numeric: tabular-nums; opacity: 0.8; }
  .tags .scope { margin-inline-start: 0.35rem; font-size: 0.7rem; opacity: 0.7; }

  .x {
    margin-inline-start: 0.35rem;
    padding: 0 0.25rem;
    border: 0;
    background: none;
    color: inherit;
    font: inherit;
    line-height: 1;
    cursor: pointer;
    opacity: 0.7;
  }
  .x:hover { opacity: 1; }

  .panel { display: flex; flex-direction: column; gap: 0.9rem; max-inline-size: 52rem; }

  /* A walk-on is real but provisional, so it reads as a note rather than a status. */
  .badge.walk-on {
    font-style: italic;
    color: var(--fg-faint);
    border-color: color-mix(in srgb, var(--fg-faint) 40%, var(--border));
  }

  .head { display: flex; align-items: flex-start; justify-content: space-between; gap: 1rem; }
  h2 { margin: 0; font-size: 1.25rem; font-weight: 600; }
  .hint { margin: 0.15rem 0 0; font-size: 0.8rem; color: var(--fg-faint); line-height: 1.45; max-inline-size: 34rem; }
  .empty { margin: 0; color: var(--fg-muted); font-size: 0.9rem; }
  .error { margin: 0; color: var(--bad); font-size: 0.9rem; }

  .editor, .card {
    display: flex;
    flex-direction: column;
    gap: 0.7rem;
    padding: 1rem 1.1rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .editor { border-color: var(--accent); }

  .grid { display: flex; flex-wrap: wrap; gap: 0.7rem; align-items: flex-end; }
  .field { display: flex; flex-direction: column; gap: 0.35rem; }
  .field.grow { flex: 1; min-inline-size: 12rem; }
  .label { font-size: 0.8rem; font-weight: 600; color: var(--fg-muted); }

  input, textarea, select {
    inline-size: 100%;
    padding-block: 0.45rem;
    padding-inline: 0.6rem;
    border: 1px solid var(--border);
    border-radius: 7px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
    resize: vertical;
  }

  .meta { display: flex; align-items: center; gap: 0.5rem; flex-wrap: wrap; }
  .badge {
    padding-block: 0.1rem; padding-inline: 0.4rem;
    border: 1px solid var(--border); border-radius: 5px;
    font-size: 0.75rem; color: var(--fg-muted);
  }
  .badge.feel.pos { border-color: color-mix(in srgb, var(--ok) 45%, var(--border)); color: var(--ok); }
  .badge.feel.neg { border-color: color-mix(in srgb, var(--bad) 45%, var(--border)); color: var(--bad); }

  .text { margin: 0; font-size: 0.9rem; line-height: 1.5; }
  .goal { margin: 0; font-size: 0.85rem; color: var(--fg-muted); }

  .tags { list-style: none; margin: 0; padding: 0; display: flex; flex-wrap: wrap; gap: 0.35rem; }
  .tags li {
    padding-block: 0.15rem; padding-inline: 0.5rem;
    border: 1px solid var(--border); border-radius: 999px;
    font-size: 0.8rem; background: var(--bg-input);
  }
  .tags li.positive { border-color: color-mix(in srgb, var(--ok) 45%, var(--border)); }
  .tags li.negative { border-color: color-mix(in srgb, var(--bad) 45%, var(--border)); }

  .row, .actions { display: flex; gap: 0.4rem; flex-wrap: wrap; }

  button {
    padding-block: 0.45rem; padding-inline: 0.85rem;
    border: 1px solid transparent; border-radius: 7px;
    background: var(--accent); color: var(--accent-fg);
    font: inherit; font-weight: 600; cursor: pointer; white-space: nowrap;
  }
  button:disabled { opacity: 0.55; cursor: default; }
  button.ghost { background: transparent; border-color: var(--border); color: var(--fg); }
  button.small { font-size: 0.82rem; padding-block: 0.3rem; }
  button.danger:hover:not(:disabled) { border-color: var(--bad); color: var(--bad); }

  .digest { display: flex; flex-direction: column; gap: 0.3rem; }
  .digest pre {
    margin: 0;
    padding: 0.8rem 0.9rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-input);
    color: var(--fg-muted);
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 0.8rem;
    line-height: 1.55;
    white-space: pre-wrap;
    overflow-x: auto;
  }
</style>
