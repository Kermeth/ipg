<script lang="ts">
  import { CastService, CharacterService, PortraitService } from '../../bindings/ipg/internal/app';
  import type { AcceptInput, CastView, CastMember, NPCInput } from '../../bindings/ipg/internal/app/models';
  import type { Card } from '../../bindings/ipg/internal/store/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import Avatar from './Avatar.svelte';
  import CharacterPanel from './CharacterPanel.svelte';
  import { markUnsaved } from './unsaved.svelte';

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

  // The draft as it was when the editor opened. Compared rather than flagged: the panel binds
  // straight into this object and the composer patches it, so there is no single edit event to
  // hang a flag on — the same reason the player's sheet keeps a copy of its three fields.
  let opened = $state('');
  const draftDirty = $derived(!!editing && JSON.stringify(draft) !== opened);
  const dirty = $derived(draftDirty || cardDirty || notesDirty);

  // What the tab bar checks before letting the screen go. An unsaved NPC counts: their name,
  // their description and any traits ticked for them all live in this draft until Save.
  $effect(() => {
    markUnsaved(dirty);
    return () => markUnsaved(false);
  });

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
      disposition: 0, dispositionReason: '', closeness: 0, factionId: '', rank: '',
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
      closeness: m.state.closeness,
      factionId: m.factionId,
      rank: m.rank,
    } as NPCInput;
  }

  // The member currently open in the editor. A brand new NPC has no id yet, and therefore
  // nothing to attach a portrait to until they are saved.
  const editingMember = $derived((view?.members ?? []).find((m) => m.character.id === draft.id));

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
    opened = JSON.stringify(draft);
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
    opened = JSON.stringify(draft);
    editing = m.character.id;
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
    const existing = draft.id;
    if (!(await run(() => CastService.Save(draft)))) return;

    // The description goes with the row it describes. An NPC being created has no id yet, so
    // theirs is written below with everything else that needed one.
    if (existing && drafted && (cardDirty || notesDirty)) {
      const savingNotes = notesDirty ? draftedNotes : null;
      await run(async () => {
        await CharacterService.SaveCard(campaignId, existing, drafted);
        if (savingNotes !== null) await CharacterService.SaveNotes(campaignId, existing, savingNotes);
        return CastService.View(campaignId);
      });
    }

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
    cardDirty = false;
    notesDirty = false;
    opened = '';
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
      {#if importShortened.length > 0}
        <p class="hint warn">{t('cast.importShortened', { fields: importShortened.join(', ') })}</p>
      {/if}

      {#if card}
        <!-- The same panel the player's sheet renders. Everything an NPC has that a player
             cannot — faction, disposition, the short-term goal the world tick advances — is a
             section of it that simply is not drawn for kind="pc". -->
        <CharacterPanel
          {campaignId}
          characterId={draft.id}
          kind="npc"
          {draft}
          portraitVersion={editingMember?.character.portraitVersion ?? 0}
          hasPortrait={editingMember?.character.hasPortrait ?? false}
          {card}
          {notes}
          tags={editingMember?.tags ?? []}
          cardKey={editing}
          factions={view?.factions ?? []}
          goalStatuses={view?.goalStatuses ?? []}
          disabled={busy}
          oncard={(next) => { card = next; cardDirty = true; }}
          onnotes={(next) => { notes = next; notesDirty = true; }}
          onmeta={(patch) => {
            // Name and disposition live on this form; persona and voice have no input at all
            // any more, so this is the only path that writes them and CastService.Save is
            // what persists them, round-tripped through the draft.
            if (patch.name) draft.name = patch.name;
            if (patch.persona) draft.persona = patch.persona;
            if (patch.voice) draft.voice = patch.voice;
            if (patch.disposition !== undefined) draft.disposition = patch.disposition;
            if (patch.dispositionReason !== undefined) {
              draft.dispositionReason = patch.dispositionReason;
            }
            // Accept writes the goals server-side. Mirroring them here is what stops the next
            // Save posting the value this editor opened with back over them.
            if (patch.longTermGoal !== undefined) draft.longTermGoal = patch.longTermGoal;
            if (patch.shortTermGoal !== undefined) draft.shortTermGoal = patch.shortTermGoal;
          }}
          onpending={(accept) => { pendingAccept = accept; }}
          onaccepted={() => { void run(() => CastService.View(campaignId)); }}
          ontags={(tags) => {
            // Patched in place rather than re-read: the roster row shows the same tags, and
            // reloading every member to move one chip redraws the list under the editor.
            if (!view) return;
            view = {
              ...view,
              members: (view.members ?? []).map((m) =>
                m.character.id === draft.id ? { ...m, tags } : m),
            };
          }}
          onportrait={() => refresh()}
          onerror={(code) => (errorCode = code)}
        >
          {#snippet actions()}
            <button type="submit" disabled={busy}>{t('cast.save')}</button>
            <button type="button" class="ghost" onclick={() => (editing = '')}>
              {t('cast.cancel')}
            </button>
          {/snippet}
        </CharacterPanel>
      {/if}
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

  .panel { display: flex; flex-direction: column; gap: 0.9rem; max-inline-size: 52rem; }

  /* A walk-on is real but provisional, so it reads as a note rather than a status. */
  .badge.walk-on {
    font-style: italic;
    color: var(--fg-faint);
    border-color: color-mix(in srgb, var(--fg-faint) 40%, var(--border));
  }

  .head { display: flex; align-items: flex-start; justify-content: space-between; gap: 1rem; }
  h2 { margin: 0; font-size: 1.25rem; font-weight: 600; }
  /* A reading-width cap on top of the global hint. */
  .hint { margin-block-start: 0.15rem; max-inline-size: 34rem; }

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

  .row { display: flex; gap: 0.4rem; flex-wrap: wrap; }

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
