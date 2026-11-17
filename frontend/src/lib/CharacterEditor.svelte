<script lang="ts">
  import { ask, askCheck } from './asking.svelte';
  import { untrack } from 'svelte';
  import { ArcService, CharacterService, ChatService, LoreService, SettingsService } from '../../bindings/ipg/internal/app';
  import { Events } from '@wailsio/runtime';
  import type { BondOpinion, Conceived } from '../../bindings/ipg/internal/app/models';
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
      role: c.role ?? '',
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
  const signed = (n: number) => (n > 0 ? `+${n}` : String(n));

  // What the story has made of each bond: the live opinions (arc rows, kept beside the card and
  // never written into it), each under the bond with that person. Go matches them to the stored
  // bonds; a bond typed but not saved yet matches by the person's exact name.
  let opinions = $state<BondOpinion[]>([]);
  async function loadOpinions(id = character.id) {
    try {
      opinions = (await ArcService.BondOpinions(worldId, id)) ?? [];
    } catch {
      opinions = [];
    }
  }
  $effect(() => {
    const id = character.id;
    void loadOpinions(id);
    return Events.On('arc.updated', (e: any) => {
      if (e.data?.worldId === worldId) void loadOpinions(id);
    });
  });
  function opinionOf(with_: string): BondOpinion | undefined {
    const w = with_.trim();
    if (!w) return undefined;
    return opinions.find((o) => (o.with !== '' && o.with === w) || o.about.toLowerCase() === w.toLowerCase());
  }
  /** Opinions keep {{user}}; show the player's name. */
  const shown = (s: string) => (playerName ? s.replaceAll('{{user}}', playerName) : s);
  const unbonded = $derived(opinions.filter((o) => !(draft.bonds ?? []).some((b) => opinionOf(b.with) === o)));
  /** A hand edit, like any bond typed in: it is the card's from now on and the story never undoes it. */
  function makeBond(o: BondOpinion) {
    draft.bonds = [...(draft.bonds ?? []), { with: o.about, bond: o.text, closeness: o.closeness }];
  }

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
      void loadOpinions();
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

  // Deleting asks beside the button, with the lorebook their card added, if it still exists.
  async function askDelete() {
    errorCode = '';
    try {
      const book = await CharacterService.CardLore(character.id);
      const answer = await askCheck(
        t('cast.confirmDelete', { name: character.name }),
        { label: book ? t('cast.deleteLore', { book }) : '', value: true },
        { ok: t('cast.delete'), danger: true },
      );
      if (!answer.ok) return;
      await CharacterService.Delete(character.id, !!book && answer.checked);
      markUnsaved(false);
      ondeleted();
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function restore() {
    if (!(await ask(t('cast.restoreConfirm', { name: character.name })))) return;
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
  <!-- On a wide window the card and what grows around it stand side by side. -->
  <div class="col">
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
        <label class="field">
          <span class="label">{t('cast.role')}</span>
          <input class="input" bind:value={draft.role} placeholder={t('cast.role.placeholder')} />
          <span class="hint">{t('cast.role.hint')}</span>
        </label>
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
        <span class="tokens">{t(cardTokens === 1 ? 'cast.tokens.one' : 'cast.tokens', { n: cardTokens })}</span>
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
  </div>

  <div class="col">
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
      {@const op = opinionOf(b.with)}
      {#if op}
        <p class="opinion" title={t('cast.bonds.storyHint')}>
          <span class="now">{t('cast.bonds.now', { n: signed(op.closeness) })}</span>
          {shown(op.text)}
        </p>
      {/if}
    {/each}
    {#if unbonded.length > 0}
      <p class="hint">{t('cast.bonds.storyOnly')}</p>
      {#each unbonded as o (o.id)}
        <div class="opinion story">
          <span class="who">{o.about}</span>
          <span class="now">{signed(o.closeness)}</span>
          <span class="grow">{shown(o.text)}</span>
          <button class="btn small ghost" onclick={() => makeBond(o)} disabled={(draft.bonds?.length ?? 0) >= 8}
            title={t('cast.bonds.makeHint')}>{t('cast.bonds.make')}</button>
        </div>
      {/each}
    {/if}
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

  <ArcPanel {character} {worldId} {playerName} onchange={() => void loadOpinions()} />

  {#if character.hasCharacterBook}
    <div class="panel row">
      <span class="hint">{t('cast.hasLore')}</span>
      <button class="btn small ghost" onclick={importLore}>{t('cast.importLore')}</button>
      {#if loreDone}<span class="hint">{loreDone}</span>{/if}
    </div>
  {/if}

  <details class="panel more">
    <summary>{t('cast.section.more')}</summary>
    {#if character.hasOriginal}
      <div class="row">
        <span class="hint">{t('cast.tidied')}</span>
        <button class="btn small ghost" onclick={restore}>{t('cast.restore')}</button>
      </div>
    {/if}
    <div class="row">
      <button class="btn small danger" onclick={askDelete}>{t('cast.delete')}</button>
    </div>
  </details>
  </div>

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

  .col {
    display: contents;
  }

  @media (min-width: 1500px) {
    .editor {
      display: grid;
      grid-template-columns: repeat(2, minmax(0, 46rem));
      align-items: start;
      max-inline-size: none;
    }

    .col {
      display: flex;
      flex-direction: column;
      gap: 1rem;
      min-inline-size: 0;
    }

    .savebar {
      grid-column: 1 / -1;
    }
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

  .opinion {
    margin: -0.2rem 0 0.2rem;
    padding-inline-start: 0.6rem;
    border-inline-start: 2px solid var(--border);
    font-size: 0.85rem;
    color: var(--fg-muted);
  }

  .opinion.story {
    display: flex;
    gap: 0.5rem;
    align-items: center;
    margin: 0;
  }

  .opinion .who {
    color: var(--fg);
  }

  .opinion .now {
    font-variant-numeric: tabular-nums;
    margin-inline-end: 0.3rem;
  }

  .opinion .grow {
    flex: 1;
    min-inline-size: 0;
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
