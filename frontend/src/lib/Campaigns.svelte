<script lang="ts">
  import { CampaignService } from '../../bindings/ipg/internal/app';
  import type { Campaign, NewCampaign } from '../../bindings/ipg/internal/store/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import CampaignFields from './CampaignFields.svelte';

  let { onOpen }: { onOpen: (id: string) => void } = $props();

  let campaigns = $state<Campaign[]>([]);
  let creating = $state(false);
  let busy = $state(false);
  let errorCode = $state('');

  // The two note boxes. Deliberately part of the draft rather than separate state: they are
  // saved with the campaign, so the World tab's "compose canon from notes" and the character
  // sheet's "structure from notes" both open already loaded with what was written here.
  let drafting = $state(false);
  let draftErrorCode = $state('');
  let notesOpen = $state(true);

  // Matching store.MaxWorldNotes and store.MaxNotes. The backend trims to the same numbers, so
  // this is a courtesy counter rather than the enforcement.
  const MAX_WORLD_NOTES = 8000;
  const MAX_CHARACTER_NOTES = 4000;

  let draft = $state<NewCampaign>(blank());

  function blank(): NewCampaign {
    return {
      name: '',
      brief: '',
      narrativeLang: 'en',
      register: 'standard',
      characterName: '',
      persona: '',
      worldNotes: '',
      characterNotes: '',
    } as NewCampaign;
  }

  const nothingWritten = $derived(
    !draft.worldNotes?.trim() && !draft.characterNotes?.trim(),
  );

  // Fill the fields below from the notes above. Nothing is saved: every value lands in an input
  // the author is already looking at, which is the review step — the same propose-then-accept
  // the card reader and the loremaster get from their panels.
  async function draftFromNotes() {
    drafting = true;
    draftErrorCode = '';
    try {
      const got = await CampaignService.Draft({
        narrativeLang: draft.narrativeLang,
        worldNotes: draft.worldNotes ?? '',
        characterNotes: draft.characterNotes ?? '',
      } as any);
      if (got.errorCode) {
        draftErrorCode = got.errorCode;
        return;
      }
      // Only what came back. A blank field means the notes did not support one — the model is
      // told to leave it rather than invent it — and overwriting something the author typed
      // with an empty string would throw their own work away.
      if (got.name) draft.name = got.name;
      if (got.characterName) draft.characterName = got.characterName;
      if (got.brief) draft.brief = got.brief;
      if (got.persona) draft.persona = got.persona;
    } catch (e) {
      draftErrorCode = codeOf(e);
    } finally {
      drafting = false;
    }
  }

  $effect(() => {
    void refresh();
  });

  async function refresh() {
    try {
      campaigns = (await CampaignService.List()) ?? [];
      errorCode = '';
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function create(event: Event) {
    event.preventDefault();
    busy = true;
    try {
      const sheet = await CampaignService.Create(draft);
      draft = blank();
      creating = false;
      draftErrorCode = '';
      await refresh();
      onOpen(sheet.campaign.id);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  // --- editing an existing campaign ------------------------------------------------------
  //
  // The same three fields the World tab edits, through the same SaveCampaign call. The create
  // form is deliberately NOT reused: it also asks for a character and the notes a campaign is
  // drafted from, and neither is this call's to write — the notes are edited in the World and
  // Character tabs once a campaign exists.

  let editing = $state('');
  let editDraft = $state<Campaign | null>(null);

  function startEdit(c: Campaign) {
    // A copy, so the row goes on showing what is stored until a save actually lands.
    editDraft = { ...c };
    editing = c.id;
  }

  function cancelEdit() {
    editing = '';
    editDraft = null;
  }

  async function saveEdit(event: Event) {
    event.preventDefault();
    if (!editDraft) return;
    busy = true;
    try {
      await CampaignService.SaveCampaign(editDraft);
      cancelEdit();
      await refresh();
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  async function remove(id: string) {
    if (!confirm(t('campaigns.confirmDelete'))) return;
    busy = true;
    try {
      await CampaignService.Delete(id);
      await refresh();
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }
</script>

<section class="panel">
  <header class="head">
    <h2>{t('campaigns.title')}</h2>
    {#if !creating}
      <button onclick={() => (creating = true)}>{t('campaigns.new')}</button>
    {/if}
  </header>

  {#if errorCode}
    <p class="error">{tError(errorCode)}</p>
  {/if}

  {#if creating}
    <form class="form" onsubmit={create}>
      <section class="group notes">
        <button
          type="button"
          class="disclose"
          aria-expanded={notesOpen}
          onclick={() => (notesOpen = !notesOpen)}
        >
          <span class="caret" class:open={notesOpen}>&#9656;</span>
          {t('campaigns.notesTitle')}
        </button>

        {#if notesOpen}
          <p class="hint">{t('campaigns.notesHint')}</p>

          <label class="field">
            <span class="label">{t('campaigns.worldNotes')}</span>
            <textarea
              bind:value={draft.worldNotes}
              rows="6"
              maxlength={MAX_WORLD_NOTES}
              placeholder={t('campaigns.worldNotesPlaceholder')}
              disabled={busy || drafting}
            ></textarea>
          </label>

          <label class="field">
            <span class="label">{t('campaigns.characterNotes')}</span>
            <textarea
              bind:value={draft.characterNotes}
              rows="5"
              maxlength={MAX_CHARACTER_NOTES}
              placeholder={t('campaigns.characterNotesPlaceholder')}
              disabled={busy || drafting}
            ></textarea>
          </label>

          <div class="row">
            <button type="button" onclick={draftFromNotes} disabled={busy || drafting || nothingWritten}>
              {drafting ? t('campaigns.drafting') : t('campaigns.draftFromNotes')}
            </button>
            <span class="hint">{t('campaigns.draftHint')}</span>
          </div>

          {#if draftErrorCode}
            <!-- An unreachable model or a reading already running. States, not exceptions:
                 every field this button fills can be typed. -->
            <p class="error">{tError(draftErrorCode)}</p>
          {/if}
        {/if}
      </section>

      <hr />

      <CampaignFields fields={draft} disabled={busy || drafting} />

      <hr />

      <label class="field">
        <span class="label">{t('campaigns.characterName')}</span>
        <input bind:value={draft.characterName}
               placeholder={t('campaigns.characterNamePlaceholder')} required />
      </label>

      <label class="field">
        <span class="label">{t('campaigns.persona')}</span>
        <textarea bind:value={draft.persona} rows="2"
                  placeholder={t('campaigns.personaPlaceholder')}></textarea>
      </label>

      <div class="actions">
        <button type="submit" disabled={busy}>{t('campaigns.create')}</button>
        <button type="button" class="ghost" onclick={() => { creating = false; draft = blank(); }}>
          {t('campaigns.cancel')}
        </button>
      </div>
    </form>
  {:else if campaigns.length === 0}
    <p class="empty">{t('campaigns.empty')}</p>
  {:else}
    <ul class="list">
      {#each campaigns as c (c.id)}
        <li class:editing={editing === c.id}>
          {#if editing === c.id && editDraft}
            <form class="edit" onsubmit={saveEdit}>
              <CampaignFields fields={editDraft} existing disabled={busy} />

              <div class="actions">
                <button type="submit" disabled={busy}>{t('campaigns.save')}</button>
                <button type="button" class="ghost" onclick={cancelEdit} disabled={busy}>
                  {t('campaigns.cancel')}
                </button>
              </div>
            </form>
          {:else}
            <div class="meta">
              <strong>{c.name}</strong>
              {#if c.brief}<p class="brief">{c.brief}</p>{/if}
              <p class="sub">
                <span class="badge">{t(`lang.${c.narrativeLang}`)}</span>
                <span>{t('campaigns.turns', { n: c.turnCounter })}</span>
              </p>
            </div>
            <div class="row">
              <button onclick={() => onOpen(c.id)}>{t('campaigns.open')}</button>
              <button class="ghost" onclick={() => startEdit(c)} disabled={busy}>
                {t('campaigns.edit')}
              </button>
              <button class="ghost danger" onclick={() => remove(c.id)} disabled={busy}>
                {t('campaigns.delete')}
              </button>
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  .panel {
    display: flex;
    flex-direction: column;
    gap: 1.25rem;
    max-inline-size: 48rem;
  }

  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
  }

  h2 { margin: 0; font-size: 1.25rem; font-weight: 600; }

  .form {
    display: flex;
    flex-direction: column;
    gap: 1rem;
    padding: 1.25rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  hr { inline-size: 100%; border: 0; border-block-start: 1px solid var(--border); margin: 0; }

  input, textarea {
    inline-size: 100%;
    padding-block: 0.55rem;
    padding-inline: 0.7rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
    resize: vertical;
  }

  .actions, .row { display: flex; gap: 0.5rem; }

  /* The notes disclosure, matching the World tab's "compose canon from notes" panel. The two
     are the same gesture at two moments — write prose, let the model file it — so they should
     not look like two different features. */
  .group { display: flex; flex-direction: column; gap: 0.7rem; }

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

  .caret { display: inline-block; font-size: 0.7rem; transition: transform 120ms ease; }
  .caret.open { transform: rotate(90deg); }

  .row { align-items: center; flex-wrap: wrap; }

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

  button.ghost {
    background: transparent;
    border-color: var(--border);
    color: var(--fg);
  }

  button.ghost.danger:hover:not(:disabled) {
    border-color: var(--bad);
    color: var(--bad);
  }

  .list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.6rem; }

  .list li {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 1rem;
    padding: 0.9rem 1rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .list li.editing { flex-direction: column; align-items: stretch; }
  .edit { display: flex; flex-direction: column; gap: 0.7rem; }

  .meta { display: flex; flex-direction: column; gap: 0.3rem; min-inline-size: 0; }
  .brief { margin: 0; font-size: 0.88rem; color: var(--fg-muted); }
  .sub { margin: 0; display: flex; gap: 0.6rem; align-items: center; font-size: 0.8rem; color: var(--fg-faint); }

  .badge {
    padding-block: 0.1rem;
    padding-inline: 0.4rem;
    border: 1px solid var(--border);
    border-radius: 5px;
  }

</style>
