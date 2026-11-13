<script lang="ts">
  import { untrack } from 'svelte';
  import { CharacterService, ChatService, LoreService, SettingsService } from '../../bindings/ipg/internal/app';
  import type { Conceived } from '../../bindings/ipg/internal/app/models';
  import ConceivedReview from './ConceivedReview.svelte';
  import type { Character, CharacterFields } from '../../bindings/ipg/internal/store/models';
  import PortraitPicker from './PortraitPicker.svelte';
  import TagInput from './TagInput.svelte';
  import Expressions from './Expressions.svelte';
  import ImagePrompts from './ImagePrompts.svelte';
  import ArcPanel from './ArcPanel.svelte';
  import Rework from './Rework.svelte';
  import Interview from './Interview.svelte';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import { markUnsaved } from './unsaved.svelte';
  import { estimateTokens } from './tokens';
  import { colourOf } from './colours.svelte';

  let {
    character,
    worldId,
    others = [],
    playerName = '',
    onsaved,
    ondeleted,
  }: {
    character: Character;
    worldId: string;
    /** The other cast's names, offered for a bond. */
    others?: string[];
    /** The player's name, for the interview. */
    playerName?: string;
    onsaved: (c: Character) => void;
    ondeleted: () => void;
  } = $props();

  let loreDone = $state('');

  async function importLore() {
    errorCode = '';
    try {
      const res = await LoreService.ImportCharacterBook(worldId, character.id);
      loreDone = t('cast.loreImported', { n: res.view.books?.find((b) => b.id === res.bookId)?.entries ?? 0 });
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  function fieldsOf(c: Character): CharacterFields {
    return {
      name: c.name,
      description: c.description,
      personality: c.personality,
      core: c.core ?? '',
      appearance: c.appearance ?? '',
      scenario: c.scenario,
      firstMes: c.firstMes,
      alternateGreetings: [...(c.alternateGreetings ?? [])],
      mesExample: c.mesExample,
      systemPrompt: c.systemPrompt,
      postHistory: c.postHistory,
      honourCardPrompts: c.honourCardPrompts,
      strengths: [...(c.strengths ?? [])],
      weaknesses: [...(c.weaknesses ?? [])],
      bonds: (c.bonds ?? []).map((b) => ({ ...b })),
    };
  }

  // A bond's "with" is a name or {{user}}; the field shows the player as a word instead.
  const PLAYER = '{{user}}';
  function addBond() {
    draft.bonds = [...(draft.bonds ?? []), { with: '', bond: '', closeness: 0 }];
  }
  function removeBond(i: number) {
    draft.bonds = (draft.bonds ?? []).filter((_, j) => j !== i);
  }
  const closenessSteps = [5, 4, 3, 2, 1, 0, -1, -2, -3, -4, -5];

  let draft = $state<CharacterFields>(untrack(() => fieldsOf(character)));
  let saved = $state(untrack(() => JSON.stringify(fieldsOf(character))));
  let busy = $state(false);
  let errorCode = $state('');

  // A different character selected: start over from its stored card. Keyed on the id alone,
  // so a portrait change (which hands down a new object) does not throw away typed edits.
  $effect(() => {
    void character.id;
    untrack(() => {
      draft = fieldsOf(character);
      saved = JSON.stringify(fieldsOf(character));
      errorCode = '';
      deleting = null;
    });
  });

  const dirty = $derived(JSON.stringify(draft) !== saved);
  $effect(() => {
    markUnsaved(dirty);
    return () => markUnsaved(false);
  });

  async function save() {
    busy = true;
    errorCode = '';
    try {
      const next = await CharacterService.Update(character.id, draft);
      saved = JSON.stringify(fieldsOf(next));
      onsaved(next);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  function revert() {
    draft = fieldsOf(character);
    errorCode = '';
  }

  // A drafted appearance is already stored: it counts as saved, the rest of the draft stays.
  function drafted(next: Character) {
    const was = JSON.parse(saved) as CharacterFields;
    was.appearance = next.appearance;
    saved = JSON.stringify(was);
    onsaved(next);
  }

  // Reading their look from the portrait, offered only while the model server reads images.
  // It stores a new Look paragraph and appearance at once, so it waits for unsaved edits to
  // the description (it would splice into the stored text and lose them).
  let canSee = $state(false);
  SettingsService.CanSee()
    .then((v) => (canSee = v))
    .catch(() => (canSee = false));
  let reading = $state(false);
  let readDone = $state(false);
  const descriptionDirty = $derived(draft.description !== (JSON.parse(saved) as CharacterFields).description);

  async function readPortrait() {
    if (reading || !canSee || descriptionDirty) return;
    reading = true;
    readDone = false;
    errorCode = '';
    try {
      const next = await ChatService.ReadPortrait(character.id);
      const was = JSON.parse(saved) as CharacterFields;
      was.description = next.description;
      was.appearance = next.appearance;
      saved = JSON.stringify(was);
      draft.description = next.description;
      draft.appearance = next.appearance;
      readDone = true;
      onsaved(next);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      reading = false;
    }
  }

  // A new portrait is read at once when it can be; a busy model or a failure leaves the card
  // as it was, and the button is there to try again.
  function portraitChanged(v: number) {
    onsaved({ ...character, portraitVersion: v, hasPortrait: v > 0 });
    if (v > 0 && canSee && !descriptionDirty) void readPortrait();
  }

  async function makePlayer() {
    try {
      await CharacterService.SetPlayer(worldId, character.id);
      onsaved({ ...character, isPlayer: true });
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  // The delete being confirmed: book names the lorebook their card added, if it still exists.
  let deleting = $state<{ book: string } | null>(null);
  let withLore = $state(true);

  async function askDelete() {
    errorCode = '';
    try {
      deleting = { book: await CharacterService.CardLore(character.id) };
      withLore = true;
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function remove() {
    if (!deleting) return;
    try {
      await CharacterService.Delete(character.id, !!deleting.book && withLore);
      deleting = null;
      markUnsaved(false);
      ondeleted();
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function restore() {
    if (!confirm(t('cast.restoreConfirm', { name: character.name }))) return;
    errorCode = '';
    try {
      const next = await CharacterService.RestoreCard(character.id);
      draft = fieldsOf(next);
      saved = JSON.stringify(fieldsOf(next));
      onsaved(next);
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  // Fleshing out a thin card: the model proposes a full one from what this card says, which is
  // reviewed here and applied (the old text is kept for "Restore original card").
  let fleshing = $state<Conceived | null>(null);
  let fleshAsk = $state(false);
  let fleshHint = $state('');
  let fleshBusy = $state(false);

  async function fleshOut(e?: SubmitEvent) {
    e?.preventDefault();
    fleshBusy = true;
    errorCode = '';
    try {
      fleshing = await ChatService.FleshOut(worldId, character.id, fleshHint);
      fleshAsk = false;
    } catch (err) {
      const code = codeOf(err);
      if (code !== 'ERR_LLM_ABORTED') errorCode = code;
    } finally {
      fleshBusy = false;
    }
  }

  async function applyFlesh() {
    if (!fleshing) return;
    fleshBusy = true;
    errorCode = '';
    try {
      const next = await ChatService.ApplyFleshOut(worldId, character.id, fleshing);
      draft = fieldsOf(next);
      saved = JSON.stringify(fieldsOf(next));
      fleshing = null;
      fleshHint = '';
      onsaved(next);
    } catch (err) {
      errorCode = codeOf(err);
    } finally {
      fleshBusy = false;
    }
  }

  // The card as it stands, for a rework or the interview.
  const fields = () => draft;

  function keepExample(q: string, a: string) {
    const block = ['<START>', q ? `{{user}}: ${q}` : '', `{{char}}: ${a}`].filter(Boolean).join('\n');
    const now = draft.mesExample.trim();
    draft.mesExample = now ? `${now}\n${block}` : block;
  }

  // What the card costs each time they speak. Information only: detailed characters are fine.
  const cardTokens = $derived(
    estimateTokens([draft.description, draft.personality, draft.mesExample].join(' ')),
  );

  // The colour they are shown in, saved as soon as it is picked: like the portrait, it is not
  // part of the card's text.
  const shownColour = $derived(colourOf(character));
  async function setColour(colour: string) {
    try {
      await CharacterService.SetColour(character.id, colour);
      onsaved({ ...character, colour });
    } catch (e) {
      errorCode = codeOf(e);
    }
  }
</script>

<section class="editor">
  <div class="panel identity">
    <PortraitPicker
      characterId={character.id}
      name={character.name}
      version={character.portraitVersion}
      hasPortrait={character.hasPortrait}
      onchange={portraitChanged}
    />
    <div class="ident">
      <div class="name-row">
        <label class="field grow">
          <span class="label">{t('cast.name')}</span>
          <input class="input name" bind:value={draft.name} style:color={shownColour || undefined} />
        </label>
        <div class="colour">
          <label class="swatch" title={t('cast.colour.pick')} style:background={shownColour || 'var(--fg-faint)'}>
            <input
              type="color"
              value={shownColour || '#a0a0ff'}
              aria-label={t('cast.colour.pick')}
              onchange={(e) => setColour((e.currentTarget as HTMLInputElement).value)}
            />
          </label>
          {#if character.colour}
            <button class="icon-btn" onclick={() => setColour('')} title={t('cast.colour.auto.hint')}>{t('cast.colour.auto')}</button>
          {/if}
        </div>
        {#if character.isPlayer}
          <span class="badge">{t('cast.player')}</span>
        {:else}
          <button class="btn small ghost" onclick={makePlayer}>{t('cast.makePlayer')}</button>
        {/if}
      </div>
      {#if !character.isPlayer}
        <label class="field">
          <span class="label">{t('cast.core')}</span>
          <input class="input" bind:value={draft.core} placeholder={t('cast.core.placeholder')} />
          <span class="hint">{t('cast.core.hint')}</span>
        </label>
        <Rework {worldId} {fields} field="core" onresult={(v) => (draft.core = v)} />
      {/if}
    </div>
  </div>

  <div class="panel flesh">
    {#if fleshing}
      <h3>{t('flesh.title', { name: character.name })}</h3>
      <p class="hint">{t('flesh.reviewHint')}</p>
      <ConceivedReview
        {worldId}
        bind:conceived={fleshing}
        locations={[]}
        hereId=""
        {others}
        {playerName}
        busy={fleshBusy}
        existing
        player={character.isPlayer}
        onadopt={applyFlesh}
        onagain={() => fleshOut()}
        onback={() => (fleshing = null)}
      />
    {:else if fleshAsk}
      <form class="row" onsubmit={fleshOut}>
        <input class="input grow" bind:value={fleshHint} placeholder={t('flesh.hint')} disabled={fleshBusy} />
        {#if fleshBusy}
          <span class="hint">{t('newchar.conceiving')}</span>
          <button class="btn small danger" type="button" onclick={() => ChatService.Abort()}>{t('chat.stop')}</button>
        {:else}
          <button class="btn small" type="submit">{t('flesh.go')}</button>
          <button class="btn small ghost" type="button" onclick={() => (fleshAsk = false)}>{t('chat.cancel')}</button>
        {/if}
      </form>
    {:else}
      <div class="row">
        <button class="btn small ghost" onclick={() => (fleshAsk = true)} disabled={dirty} title={dirty ? t('flesh.saveFirst') : ''}>✨ {t('flesh.open')}</button>
        <span class="hint">{dirty ? t('flesh.saveFirst') : t('flesh.about')}</span>
      </div>
    {/if}
  </div>

  <div class="panel">
    <h3>{t('cast.section.character')}</h3>
    <label class="field">
      <span class="label">{t('cast.description')}</span>
      <textarea class="input grows" rows="7" bind:value={draft.description}></textarea>
      <span class="hint split">
        <span>{character.isPlayer ? t('cast.description.playerHint') : t('cast.description.hint')}</span>
        <span class="tokens">{t('cast.tokens', { n: cardTokens })}</span>
      </span>
    </label>
    {#if !character.isPlayer}
      <Rework {worldId} {fields} field="description" onresult={(v) => (draft.description = v)} />
    {/if}
    {#if !character.isPlayer}
      <label class="field">
        <span class="label">{t('cast.personality')}</span>
        <textarea class="input grows short" rows="2" bind:value={draft.personality}></textarea>
      </label>
      <Rework {worldId} {fields} field="personality" onresult={(v) => (draft.personality = v)} />
    {/if}
  </div>

  {#if !character.isPlayer}
    <div class="panel">
      <h3>{t('cast.section.voice')}</h3>
      <label class="field">
        <span class="label">{t('cast.mesExample')}</span>
        <textarea class="input mono grows" rows="6" bind:value={draft.mesExample}></textarea>
        <span class="hint">{t('cast.mesExample.hint')}</span>
      </label>
      <Rework {worldId} {fields} field="examples" onresult={(v) => (draft.mesExample = v)} />
      <details class="interview">
        <summary>{t('interview.title')}</summary>
        <Interview {worldId} {fields} {playerName} onkeep={keepExample} />
      </details>
    </div>
  {/if}

  <Expressions {character} onchange={onsaved} />

  <ImagePrompts
    {character}
    bind:appearance={draft.appearance}
    dirty={draft.appearance !== (character.appearance ?? '')}
    ondrafted={drafted}
    readable={canSee && character.hasPortrait}
    {reading}
    {readDone}
    readBlocked={descriptionDirty}
    onread={readPortrait}
  />

  <div class="panel">
    <h3>{t('cast.section.bonds')}</h3>
    <p class="hint">{t('cast.bonds.hint')}</p>
    {#each draft.bonds ?? [] as b, i (i)}
      <div class="bond">
        <input
          class="input with"
          list="bond-names"
          bind:value={b.with}
          placeholder={t('cast.bonds.with')}
          aria-label={t('cast.bonds.with')}
        />
        <input class="input what" bind:value={b.bond} placeholder={t('cast.bonds.placeholder')} aria-label={t('cast.bonds.what')} />
        <select class="input close" bind:value={b.closeness} aria-label={t('cast.bonds.closeness')} title={t('cast.bonds.closeness')}>
          {#each closenessSteps as n (n)}
            <option value={n}>{n > 0 ? `+${n}` : n}</option>
          {/each}
        </select>
        <button class="icon-btn" onclick={() => removeBond(i)} aria-label={t('cast.bonds.remove')} title={t('cast.bonds.remove')}>×</button>
      </div>
    {/each}
    <datalist id="bond-names">
      {#if !character.isPlayer}<option value={PLAYER}>{t('cast.bonds.player')}</option>{/if}
      {#each others as n (n)}<option value={n}></option>{/each}
    </datalist>
    <div class="row">
      <button class="btn small ghost" onclick={addBond} disabled={(draft.bonds?.length ?? 0) >= 8}>{t('cast.bonds.add')}</button>
    </div>
  </div>

  <div class="panel">
    <h3>{t('cast.section.dice')}</h3>
    <p class="hint">{t('cast.tagsHint')}</p>
    <div class="tags">
      <div class="field">
        <span class="label">{t('cast.strengths')}</span>
        <TagInput bind:tags={draft.strengths} tone="good" label={t('cast.strengths')} placeholder={t('cast.strengthsHint')} />
      </div>
      <div class="field">
        <span class="label">{t('cast.weaknesses')}</span>
        <TagInput bind:tags={draft.weaknesses} tone="bad" label={t('cast.weaknesses')} placeholder={t('cast.weaknessesHint')} />
      </div>
    </div>
  </div>

  <ArcPanel {character} {worldId} {playerName} />

  {#if character.hasCharacterBook}
    <div class="panel row">
      <span class="hint">{t('cast.hasLore')}</span>
      <button class="btn small ghost" onclick={importLore}>{t('cast.importLore')}</button>
      {#if loreDone}<span class="hint">{loreDone}</span>{/if}
    </div>
  {/if}

  <details class="panel more" open={!!deleting}>
    <summary>{t('cast.section.more')}</summary>
    {#if character.hasOriginal}
      <div class="row">
        <span class="hint">{t('cast.tidied')}</span>
        <button class="btn small ghost" onclick={restore}>{t('cast.restore')}</button>
      </div>
    {/if}
    {#if deleting}
      <div class="confirm-delete">
        <p>{t('cast.confirmDelete', { name: character.name })}</p>
        {#if deleting.book}
          <label class="check">
            <input type="checkbox" bind:checked={withLore} />
            <span>{t('cast.deleteLore', { book: deleting.book })}</span>
          </label>
        {/if}
        <div class="row">
          <button class="btn danger" onclick={remove}>{t('cast.delete')}</button>
          <button class="btn ghost" onclick={() => (deleting = null)}>{t('chat.cancel')}</button>
        </div>
      </div>
    {:else}
      <div class="row">
        <button class="btn small danger" onclick={askDelete}>{t('cast.delete')}</button>
      </div>
    {/if}
  </details>

  <div class="savebar">
    {#if errorCode}
      <span class="error">{tError(errorCode)}</span>
    {:else if dirty}
      <span class="unsaved">{t('cast.unsaved')}</span>
    {/if}
    <span class="spacer"></span>
    <button class="btn ghost" onclick={revert} disabled={busy || !dirty}>{t('cast.revert')}</button>
    <button class="btn" onclick={save} disabled={busy || !dirty || !draft.name.trim()}>{t('cast.save')}</button>
  </div>
</section>

<style>
  .editor {
    display: flex;
    flex-direction: column;
    gap: 1rem;
    max-inline-size: 48rem;
  }

  .panel {
    display: flex;
    flex-direction: column;
    gap: 0.9rem;
    padding: 1rem 1.1rem;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--bg-raised);
  }

  .flesh .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
  }

  .flesh .grow {
    flex: 1;
    min-inline-size: 14rem;
  }

  .interview summary {
    cursor: pointer;
    font-size: 0.85rem;
    color: var(--fg-muted);
  }

  .interview[open] summary {
    margin-block-end: 0.6rem;
  }

  .panel.row {
    flex-direction: row;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.6rem;
  }

  h3 {
    margin: 0;
    font-size: 0.75rem;
    font-weight: 700;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .identity {
    flex-direction: row;
    align-items: flex-start;
    gap: 1.25rem;
  }

  .colour {
    display: flex;
    align-items: center;
    gap: 0.2rem;
    align-self: flex-end;
    margin-block-end: 0.35rem;
  }

  .swatch {
    position: relative;
    inline-size: 1.5rem;
    block-size: 1.5rem;
    border-radius: 50%;
    border: 2px solid var(--border);
    cursor: pointer;
  }

  .swatch:focus-within {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }

  .swatch input {
    position: absolute;
    inset: 0;
    opacity: 0;
    inline-size: 100%;
    block-size: 100%;
    cursor: pointer;
  }

  .ident {
    flex: 1;
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
    gap: 0.9rem;
  }

  .name-row {
    display: flex;
    align-items: flex-end;
    gap: 0.75rem;
  }

  .grow {
    flex: 1;
    min-inline-size: 0;
  }

  .name {
    font-size: 1.15rem;
    font-weight: 600;
  }

  /* Lined up with the name input rather than its label. */
  .name-row .badge,
  .name-row .btn {
    margin-block-end: 0.45rem;
    white-space: nowrap;
  }

  .badge {
    padding: 0.2rem 0.65rem;
    border-radius: 999px;
    border: 1px solid color-mix(in srgb, var(--accent) 45%, transparent);
    background: color-mix(in srgb, var(--accent) 22%, transparent);
    color: var(--fg);
    font-size: 0.8rem;
  }

  /* Text areas follow their content, within reason, so a tidied card reads without an inner
     scrollbar. Where field-sizing is unsupported, rows and the resize handle still apply. */
  .grows {
    field-sizing: content;
    min-block-size: 9rem;
    max-block-size: 60vh;
    line-height: 1.5;
  }

  .grows.short {
    min-block-size: 3.5rem;
  }

  .mono {
    font-family: ui-monospace, 'Cascadia Mono', Consolas, monospace;
    font-size: 0.85rem;
  }

  .split {
    display: flex;
    justify-content: space-between;
    gap: 1rem;
  }

  .tokens {
    flex: none;
    font-variant-numeric: tabular-nums;
  }

  .tags {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0.75rem;
  }

  @media (max-width: 700px) {
    .tags {
      grid-template-columns: 1fr;
    }
  }

  .bond {
    display: grid;
    grid-template-columns: minmax(7rem, 1fr) 3fr auto auto;
    gap: 0.5rem;
    align-items: center;
  }

  .close {
    inline-size: 4.2rem;
    font-variant-numeric: tabular-nums;
  }

  @media (max-width: 700px) {
    .bond {
      grid-template-columns: 1fr auto auto;
    }
    .bond .with {
      grid-column: 1 / -1;
    }
  }

  .more {
    background: transparent;
  }

  .more:not([open]) {
    padding-block: 0.6rem;
  }

  summary {
    cursor: pointer;
    font-size: 0.85rem;
    color: var(--fg-muted);
  }

  .row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.6rem;
  }

  .check {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 0.9rem;
  }

  .confirm-delete {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    padding: 0.75rem 0.9rem;
    border: 1px solid color-mix(in srgb, var(--bad) 45%, var(--border));
    border-radius: 10px;
  }

  .confirm-delete p {
    margin: 0;
  }

  /* Stays at the bottom of the scrolling pane, so Save is never a scroll away. */
  .savebar {
    position: sticky;
    inset-block-end: 0;
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding-block: 0.75rem;
    border-block-start: 1px solid var(--border);
    background: var(--bg);
  }

  .spacer {
    flex: 1;
  }

  .unsaved {
    display: inline-flex;
    align-items: center;
    gap: 0.45rem;
    font-size: 0.85rem;
    color: var(--fg-muted);
  }

  .unsaved::before {
    content: '';
    inline-size: 0.5rem;
    block-size: 0.5rem;
    border-radius: 50%;
    background: var(--accent);
  }
</style>
