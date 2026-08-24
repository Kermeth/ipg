<script lang="ts">
  import { CampaignService, CharacterService } from '../../bindings/ipg';
  import type { Sheet } from '../../bindings/ipg/models';
  import type { Card } from '../../bindings/ipg/internal/store/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import CharacterPanel from './CharacterPanel.svelte';

  let { campaignId }: { campaignId: string } = $props();

  let sheet = $state<Sheet | null>(null);
  let errorCode = $state('');
  let busy = $state(false);
  let savedAt = $state(0);

  // The card is loaded and saved on its own, by character id, exactly as the backend holds
  // it. Keeping it off the Sheet payload is what stops SaveCharacter blanking it.
  let card = $state<Card | null>(null);
  let cardDirty = $state(false);
  let cardSavedAt = $state(0);

  // The notes the card was composed from. Stored beside it and never inside it: the card is
  // what the agents read every turn, and these are only the source it was filed from.
  let notes = $state('');
  let notesDirty = $state(false);

  $effect(() => {
    // Re-runs if the caller switches campaigns without unmounting.
    const id = campaignId;
    void (async () => {
      try {
        const loaded = await CampaignService.Sheet(id);
        // Fetched before anything is assigned. CharacterCard seeds its local draft once, so a
        // card rendered before its notes arrived would show an empty notes box for good.
        const loadedCard = await CharacterService.Card(id, loaded.character.id);
        notes = await CharacterService.Notes(id, loaded.character.id);
        sheet = loaded;
        card = loadedCard;
        cardDirty = false;
        notesDirty = false;
        errorCode = '';
      } catch (e) {
        errorCode = codeOf(e);
      }
    })();
  });

  async function refreshTags() {
    if (!sheet) return;
    try {
      sheet = await CampaignService.Sheet(campaignId);
      errorCode = '';
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function save() {
    if (!sheet) return;
    busy = true;
    try {
      // The whole character row, so the persona and voice the composer wrote are saved with
      // the name. Neither has an input any more; this is what persists them.
      await CampaignService.SaveCharacter(sheet.character);
      savedAt = Date.now();
      errorCode = '';
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  async function saveCard() {
    if (!sheet || !card) return;
    busy = true;
    try {
      await CharacterService.SaveCard(campaignId, sheet.character.id, card);
      // Saved together: the notes and the card they were filed into are one edit, and a
      // button that saved half of it would be the surprise.
      if (notesDirty) await CharacterService.SaveNotes(campaignId, sheet.character.id, notes);
      cardDirty = false;
      notesDirty = false;
      cardSavedAt = Date.now();
      errorCode = '';
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }
</script>

<section class="panel">
  <h2>{t('sheet.title')}</h2>

  {#if errorCode}
    <p class="error">{tError(errorCode)}</p>
  {/if}

  {#if sheet && card}
    <CharacterPanel
      {campaignId}
      characterId={sheet.character.id}
      kind="pc"
      draft={sheet.character}
      portraitVersion={sheet.character.portraitVersion}
      hasPortrait={sheet.character.hasPortrait}
      {card}
      {notes}
      tags={sheet.tags ?? []}
      cardKey={sheet.character.id}
      disabled={busy}
      oncard={(next) => { card = next; cardDirty = true; }}
      onnotes={(next) => { notes = next; notesDirty = true; }}
      onmeta={(patch) => {
        // The only path that writes persona and voice: there is no input for either, so they
        // arrive by accepting a composition and are persisted by Save. A player character has
        // no disposition toward themselves, so that half of the patch is not theirs to apply.
        if (!sheet) return;
        const character = { ...sheet.character };
        if (patch.name) character.name = patch.name;
        if (patch.persona) character.persona = patch.persona;
        if (patch.voice) character.voice = patch.voice;
        sheet = { ...sheet, character };
      }}
      onaccepted={(result) => { sheet = { ...sheet!, tags: result.tags ?? [] }; }}
      ontags={refreshTags}
      onportrait={(v) => {
        if (!sheet) return;
        sheet.character.portraitVersion = v;
        sheet.character.hasPortrait = v > 0;
      }}
      onerror={(code) => (errorCode = code)}
    >
      {#snippet actions()}
        <button onclick={save} disabled={busy}>{t('sheet.save')}</button>
        {#if savedAt}<span class="saved">{t('sheet.saved')}</span>{/if}
      {/snippet}
    </CharacterPanel>

    <div class="actions">
      <button onclick={saveCard} disabled={busy || (!cardDirty && !notesDirty)}>
        {t('card.save')}
      </button>
      {#if cardSavedAt && !cardDirty && !notesDirty}<span class="saved">{t('card.saved')}</span>{/if}
    </div>
  {/if}
</section>

<style>
  .panel {
    display: flex;
    flex-direction: column;
    gap: 1.25rem;
    max-inline-size: 48rem;
  }

  h2 { margin: 0; font-size: 1.4rem; font-weight: 700; }

  .actions { display: flex; align-items: center; gap: 0.7rem; }
  .saved { font-size: 0.85rem; color: var(--ok); }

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
</style>
