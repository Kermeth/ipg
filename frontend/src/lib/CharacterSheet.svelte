<script lang="ts">
  import { CampaignService, CharacterService } from '../../bindings/ipg/internal/app';
  import type { Sheet } from '../../bindings/ipg/internal/app/models';
  import type { Card } from '../../bindings/ipg/internal/store/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import CharacterPanel from './CharacterPanel.svelte';
  import { markUnsaved } from './unsaved.svelte';

  let { campaignId }: { campaignId: string } = $props();

  let sheet = $state<Sheet | null>(null);
  let errorCode = $state('');
  let busy = $state(false);
  let savedAt = $state(0);

  // What was last written, so the button can say whether there is anything to write. The
  // character's three fields are compared rather than flagged: the name is bound straight
  // into sheet.character by the panel, and persona and voice are written by the composer,
  // so there is no one edit event to hang a flag on.
  let stored = $state({ name: '', persona: '', voice: '' });

  // The card is loaded and saved on its own, by character id, exactly as the backend holds
  // it. Keeping it off the Sheet payload is what stops SaveCharacter blanking it.
  let card = $state<Card | null>(null);
  let cardDirty = $state(false);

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
        stored = {
          name: loaded.character.name,
          persona: loaded.character.persona,
          voice: loaded.character.voice,
        };
        cardDirty = false;
        notesDirty = false;
        savedAt = 0;
        errorCode = '';
      } catch (e) {
        errorCode = codeOf(e);
      }
    })();
  });

  // Everything on this screen that waits for a button. Two service calls, because the row and
  // the card are held apart on purpose — a card on the Sheet payload would let SaveCharacter
  // blank it — but one press, because the author edited one character.
  const characterDirty = $derived(
    !!sheet &&
      (sheet.character.name !== stored.name ||
        sheet.character.persona !== stored.persona ||
        sheet.character.voice !== stored.voice),
  );
  const dirty = $derived(characterDirty || cardDirty || notesDirty);

  // What the tab bar checks before letting the screen go. Cleared on unmount by the effect's
  // own teardown, so a tab that is not on screen can never hold the guard up.
  $effect(() => {
    markUnsaved(dirty);
    return () => markUnsaved(false);
  });

  async function save() {
    if (!sheet || !card) return;
    busy = true;
    try {
      if (characterDirty) {
        // The whole character row, so the persona and voice the composer wrote are saved with
        // the name. Neither has an input any more; this is what persists them.
        await CampaignService.SaveCharacter(sheet.character);
        stored = {
          name: sheet.character.name,
          persona: sheet.character.persona,
          voice: sheet.character.voice,
        };
      }
      if (cardDirty || notesDirty) {
        await CharacterService.SaveCard(campaignId, sheet.character.id, card);
        // Saved together: the notes and the card they were filed into are one edit, and a
        // button that saved half of it would be the surprise.
        if (notesDirty) await CharacterService.SaveNotes(campaignId, sheet.character.id, notes);
        cardDirty = false;
        notesDirty = false;
      }
      savedAt = Date.now();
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
      ontags={(tags) => { if (sheet) sheet = { ...sheet, tags }; }}
      onportrait={(v) => {
        if (!sheet) return;
        sheet.character.portraitVersion = v;
        sheet.character.hasPortrait = v > 0;
      }}
      onerror={(code) => (errorCode = code)}
    >
      {#snippet actions()}
        <button onclick={save} disabled={busy || !dirty}>{t('sheet.save')}</button>
        <!-- Cleared by the next edit rather than left standing: a "Saved" that outlives what
             it described says the opposite of the truth. -->
        {#if savedAt && !dirty}<span class="saved">{t('sheet.saved')}</span>{/if}
      {/snippet}
    </CharacterPanel>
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
