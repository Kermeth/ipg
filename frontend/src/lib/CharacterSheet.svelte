<script lang="ts">
  import { CampaignService, CharacterService } from '../../bindings/ipg';
  import type { Sheet } from '../../bindings/ipg/models';
  import type { Card } from '../../bindings/ipg/internal/store/models';
  import type { Tag } from '../../bindings/ipg/internal/rules/models';
  import { Scope } from '../../bindings/ipg/internal/rules/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import PortraitPicker from './PortraitPicker.svelte';
  import CharacterCard from './CharacterCard.svelte';
  import Inventory from './Inventory.svelte';

  let { campaignId, onBack }: { campaignId: string; onBack: () => void } = $props();

  let sheet = $state<Sheet | null>(null);
  let errorCode = $state('');
  let busy = $state(false);
  let savedAt = $state(0);

  let newTrait = $state('');
  let newPolarity = $state(1);

  let languages = $state<string[]>([]);
  let campaignSavedAt = $state(0);

  // The card is loaded and saved on its own, by character id, exactly as the backend holds
  // it. Keeping it off the Sheet payload is what stops SaveCharacter blanking it.
  let card = $state<Card | null>(null);
  let cardDirty = $state(false);
  let cardSavedAt = $state(0);

  // The notes the card was composed from. Stored beside it and never inside it: the card is
  // what the agents read every turn, and these are only the source it was filed from.
  let notes = $state('');
  let notesDirty = $state(false);

  // The player's long-term drive. Stored beside an NPC's goals — one home for "what this
  // character is ultimately after" — but authored only here: play never writes it.
  let longTermGoal = $state('');
  let goalSavedAt = $state(0);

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
        longTermGoal = (await CharacterService.Goal(id, loaded.character.id)).longTermGoal;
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

  // Stats are permanent tags, so the sheet splits on scope: what the character IS versus
  // what has happened to them.
  const traits = $derived((sheet?.tags ?? []).filter((tg) => tg.scope === Scope.ScopePermanent));
  const conditions = $derived((sheet?.tags ?? []).filter((tg) => tg.scope !== Scope.ScopePermanent));

  $effect(() => {
    void (async () => {
      try {
        languages = (await CampaignService.Languages()) ?? [];
      } catch {
        // The selector falls back to whatever the campaign already uses.
      }
    })();
  });

  async function saveCampaign() {
    if (!sheet) return;
    busy = true;
    try {
      await CampaignService.SaveCampaign(sheet.campaign);
      campaignSavedAt = Date.now();
      errorCode = '';
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  async function save() {
    if (!sheet) return;
    busy = true;
    try {
      await CampaignService.SaveCharacter(sheet.character);
      savedAt = Date.now();
      errorCode = '';
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  async function addTrait(event: Event) {
    event.preventDefault();
    if (!sheet || !newTrait.trim()) return;
    busy = true;
    try {
      const tags = (await CharacterService.AddTrait({
        campaignId,
        characterId: sheet.character.id,
        slug: newTrait,
        label: newTrait,
        polarity: newPolarity,
      })) ?? [];
      sheet = { ...sheet, tags };
      newTrait = '';
      errorCode = '';
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  async function removeTrait(slug: string) {
    if (!sheet) return;
    busy = true;
    try {
      const tags =
        (await CharacterService.RemoveTrait(campaignId, sheet.character.id, slug)) ?? [];
      sheet = { ...sheet, tags };
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  async function saveGoal() {
    if (!sheet) return;
    busy = true;
    try {
      await CharacterService.SetLongTermGoal(campaignId, sheet.character.id, longTermGoal);
      goalSavedAt = Date.now();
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

  function sign(tag: Tag): string {
    return tag.polarity > 0 ? '+1' : '−1';
  }
</script>

<section class="panel">
  <header class="head">
    <button class="ghost" onclick={onBack}>{t('nav.back')}</button>
    {#if sheet}
      <span class="badge">{t(`lang.${sheet.campaign.narrativeLang}`)}</span>
    {/if}
  </header>

  {#if errorCode}
    <p class="error">{tError(errorCode)}</p>
  {/if}

  {#if sheet}
    <h2>{sheet.campaign.name}</h2>

    <div class="card">
      <h3>{t('sheet.campaign')}</h3>

      <label class="field">
        <span class="label">{t('sheet.campaignName')}</span>
        <input bind:value={sheet.campaign.name} />
      </label>

      <label class="field">
        <span class="label">{t('sheet.brief')}</span>
        <textarea bind:value={sheet.campaign.brief} rows="3"></textarea>
      </label>
      <p class="hint">{t('sheet.briefHint')}</p>

      <label class="field">
        <span class="label">{t('sheet.narrativeLang')}</span>
        <select bind:value={sheet.campaign.narrativeLang}>
          {#each languages as code (code)}
            <option value={code}>{t(`lang.${code}`)}</option>
          {/each}
        </select>
      </label>
      <!-- Said plainly rather than prevented: the memory store is written in this language
           and is never rewritten, so switching leaves it bilingual. -->
      <p class="hint warn">{t('sheet.narrativeLangWarning')}</p>

      <div class="actions">
        <button onclick={saveCampaign} disabled={busy}>{t('sheet.saveCampaign')}</button>
        {#if campaignSavedAt}<span class="saved">{t('sheet.saved')}</span>{/if}
      </div>
    </div>

    <div class="card">
      <h3>{t('sheet.title')}</h3>

      <PortraitPicker
        characterId={sheet.character.id}
        name={sheet.character.name}
        version={sheet.character.portraitVersion}
        hasPortrait={sheet.character.hasPortrait}
        onchange={(v) => {
          if (!sheet) return;
          sheet.character.portraitVersion = v;
          sheet.character.hasPortrait = v > 0;
        }}
      />

      <label class="field">
        <span class="label">{t('sheet.name')}</span>
        <input bind:value={sheet.character.name} />
      </label>

      <label class="field">
        <span class="label">{t('sheet.persona')}</span>
        <textarea bind:value={sheet.character.persona} rows="2"></textarea>
      </label>

      <label class="field">
        <span class="label">{t('sheet.voice')}</span>
        <input bind:value={sheet.character.voice} placeholder={t('sheet.voicePlaceholder')} />
      </label>

      <label class="field">
        <span class="label">{t('sheet.longTermGoal')}</span>
        <input bind:value={longTermGoal} placeholder={t('sheet.longTermGoalPlaceholder')} />
        <span class="hint">{t('sheet.longTermGoalHint')}</span>
      </label>

      <div class="actions">
        <button onclick={save} disabled={busy}>{t('sheet.save')}</button>
        <button class="ghost" onclick={saveGoal} disabled={busy}>{t('card.save')}</button>
        {#if savedAt || goalSavedAt}<span class="saved">{t('sheet.saved')}</span>{/if}
      </div>
    </div>

    {#if card}
      <!-- Keyed on the character, so switching campaigns without unmounting reseeds the
           editor: CharacterCard seeds its local draft once, with untrack. -->
      {#key sheet.character.id}
      <div class="card">
        <CharacterCard
          {campaignId}
          characterId={sheet.character.id}
          name={sheet.character.name}
          {card}
          {notes}
          kind="pc"
          disabled={busy}
          onchange={(next) => {
            card = next;
            cardDirty = true;
          }}
          onnotes={(next) => {
            notes = next;
            notesDirty = true;
          }}
          onmeta={(patch) => {
            // The sheet owns the name and the summary; a player character has no disposition
            // toward themselves, so that half of the patch is simply not theirs to apply.
            if (!sheet) return;
            const character = { ...sheet.character };
            if (patch.name) character.name = patch.name;
            if (patch.persona) character.persona = patch.persona;
            if (patch.voice) character.voice = patch.voice;
            sheet = { ...sheet, character };
          }}
          onaccepted={(result) => {
            sheet = { ...sheet!, tags: result.tags ?? [] };
            longTermGoal = result.state.longTermGoal;
          }}
        />
        <div class="actions">
          <button onclick={saveCard} disabled={busy || (!cardDirty && !notesDirty)}>
            {t('card.save')}
          </button>
          {#if cardSavedAt && !cardDirty && !notesDirty}<span class="saved">{t('card.saved')}</span>{/if}
        </div>
      </div>
      {/key}
    {/if}

    <div class="card">
      <h3>{t('sheet.traits')}</h3>
      <p class="hint">{t('sheet.traitsHint')}</p>

      {#if traits.length === 0}
        <p class="empty">{t('sheet.noTraits')}</p>
      {:else}
        <ul class="tags">
          {#each traits as tag (tag.slug)}
            <li class:positive={tag.polarity > 0} class:negative={tag.polarity < 0}>
              <span class="sign">{sign(tag)}</span>
              <span class="tag-label">{tag.label}</span>
              <button class="x" onclick={() => removeTrait(tag.slug)} disabled={busy}
                      aria-label={t('sheet.remove')}>×</button>
            </li>
          {/each}
        </ul>
      {/if}

      <form class="add" onsubmit={addTrait}>
        <input bind:value={newTrait} placeholder={t('sheet.traitPlaceholder')} />
        <select bind:value={newPolarity}>
          <option value={1}>{t('sheet.positive')}</option>
          <option value={-1}>{t('sheet.negative')}</option>
        </select>
        <button type="submit" disabled={busy || !newTrait.trim()}>{t('sheet.addTrait')}</button>
      </form>
    </div>

    <!-- Gear sits between what a character IS and what has happened to them, which is where
         it belongs: an item's mechanical arm is derived at read time, so what it grants is
         shown against the thing rather than in a conditions list with a clear button that
         could not work. -->
    <Inventory {campaignId} ownerId={sheet.character.id} />

    {#if conditions.length > 0}
      <div class="card">
        <h3>{t('sheet.conditions')}</h3>
        <p class="hint">{t('sheet.conditionsHint')}</p>
        <ul class="tags">
          {#each conditions as tag (tag.slug)}
            <li class:positive={tag.polarity > 0} class:negative={tag.polarity < 0}>
              <span class="sign">{sign(tag)}</span>
              <span class="tag-label">{tag.label}</span>
              <span class="scope">{t(`scope.${tag.scope}`)}</span>
              <button class="x" onclick={() => removeTrait(tag.slug)} disabled={busy}
                      aria-label={t('sheet.clearCondition')}
                      title={t('sheet.clearCondition')}>×</button>
            </li>
          {/each}
        </ul>
      </div>
    {/if}
  {/if}
</section>

<style>
  .panel {
    display: flex;
    flex-direction: column;
    gap: 1.25rem;
    max-inline-size: 48rem;
  }

  .head { display: flex; align-items: center; justify-content: space-between; gap: 1rem; }

  h2 { margin: 0; font-size: 1.4rem; font-weight: 700; }
  h3 { margin: 0; font-size: 1rem; font-weight: 600; }

  .card {
    display: flex;
    flex-direction: column;
    gap: 0.85rem;
    padding: 1.15rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .field { display: flex; flex-direction: column; gap: 0.4rem; }
  .label { font-size: 0.85rem; font-weight: 600; color: var(--fg-muted); }
  .hint { margin: 0; font-size: 0.82rem; color: var(--fg-faint); line-height: 1.45; }
  /* A consequence the player cannot undo deserves more than the usual grey. */
  .hint.warn { color: color-mix(in srgb, var(--bad) 55%, var(--fg-muted)); }
  .empty { margin: 0; color: var(--fg-muted); font-size: 0.9rem; }

  input, textarea, select {
    inline-size: 100%;
    padding-block: 0.5rem;
    padding-inline: 0.7rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
    resize: vertical;
  }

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

  button.ghost {
    background: transparent;
    border-color: var(--border);
    color: var(--fg);
  }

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

  .badge {
    padding-block: 0.15rem;
    padding-inline: 0.45rem;
    border: 1px solid var(--border);
    border-radius: 5px;
    font-size: 0.78rem;
    color: var(--fg-muted);
  }

  .error { margin: 0; color: var(--bad); font-size: 0.9rem; }
</style>
