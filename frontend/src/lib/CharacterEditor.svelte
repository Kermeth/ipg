<script lang="ts">
  import { untrack } from 'svelte';
  import { CharacterService, LoreService } from '../../bindings/ipg/internal/app';
  import type { Character, CharacterFields } from '../../bindings/ipg/internal/store/models';
  import PortraitPicker from './PortraitPicker.svelte';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import { markUnsaved } from './unsaved.svelte';
  import { estimateTokens } from './tokens';

  let {
    character,
    worldId,
    onsaved,
    ondeleted,
  }: {
    character: Character;
    worldId: string;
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

  function splitTags(s: string): string[] {
    return s.split(',').map((x) => x.trim()).filter(Boolean);
  }

  function fieldsOf(c: Character): CharacterFields {
    return {
      name: c.name,
      description: c.description,
      personality: c.personality,
      core: c.core ?? '',
      scenario: c.scenario,
      firstMes: c.firstMes,
      alternateGreetings: [...(c.alternateGreetings ?? [])],
      mesExample: c.mesExample,
      systemPrompt: c.systemPrompt,
      postHistory: c.postHistory,
      honourCardPrompts: c.honourCardPrompts,
      strengths: [...(c.strengths ?? [])],
      weaknesses: [...(c.weaknesses ?? [])],
    };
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

  // What the card costs each time they speak. Information only: detailed characters are fine.
  const cardTokens = $derived(
    estimateTokens([draft.description, draft.personality, draft.mesExample].join(' ')),
  );

  const hasCardPrompts = $derived(!!(draft.systemPrompt?.trim() || draft.postHistory?.trim()));
</script>

<section class="editor">
  <div class="top">
    <PortraitPicker
      characterId={character.id}
      name={character.name}
      version={character.portraitVersion}
      hasPortrait={character.hasPortrait}
      onchange={(v) => onsaved({ ...character, portraitVersion: v, hasPortrait: v > 0 })}
    />
    <div class="ident">
      <label class="field">
        <span class="label">{t('cast.name')}</span>
        <input class="input" bind:value={draft.name} />
      </label>
      <div class="badges">
        {#if character.isPlayer}
          <span class="badge">{t('cast.player')}</span>
        {:else}
          <button class="btn small ghost" onclick={makePlayer}>{t('cast.makePlayer')}</button>
        {/if}
      </div>
    </div>
  </div>

  <label class="field">
    <span class="label">{t('cast.description')}</span>
    <textarea class="input" rows="7" bind:value={draft.description}></textarea>
    <span class="hint">
      {character.isPlayer ? t('cast.description.playerHint') : t('cast.description.hint')}
      {t('cast.tokens', { n: cardTokens })}
    </span>
  </label>

  {#if character.hasOriginal}
    <div class="lore-row">
      <span class="hint">{t('cast.tidied')}</span>
      <button class="btn small ghost" onclick={restore}>{t('cast.restore')}</button>
    </div>
  {/if}

  <div class="tags">
    <label class="field">
      <span class="label">{t('cast.strengths')}</span>
      <input class="input" value={(draft.strengths ?? []).join(', ')} placeholder={t('cast.strengthsHint')}
        onchange={(e) => (draft.strengths = splitTags(e.currentTarget.value))} />
    </label>
    <label class="field">
      <span class="label">{t('cast.weaknesses')}</span>
      <input class="input" value={(draft.weaknesses ?? []).join(', ')} placeholder={t('cast.weaknessesHint')}
        onchange={(e) => (draft.weaknesses = splitTags(e.currentTarget.value))} />
    </label>
  </div>
  <span class="hint">{t('cast.tagsHint')}</span>

  {#if !character.isPlayer}
    <label class="field">
      <span class="label">{t('cast.core')}</span>
      <input class="input" bind:value={draft.core} placeholder={t('cast.core.placeholder')} />
      <span class="hint">{t('cast.core.hint')}</span>
    </label>
    <label class="field">
      <span class="label">{t('cast.personality')}</span>
      <textarea class="input" rows="2" bind:value={draft.personality}></textarea>
    </label>
    <label class="field">
      <span class="label">{t('cast.mesExample')}</span>
      <textarea class="input mono" rows="5" bind:value={draft.mesExample}></textarea>
      <span class="hint">{t('cast.mesExample.hint')}</span>
    </label>

    <details class="card-prompts" open={hasCardPrompts}>
      <summary>{t('cast.cardPrompts')}</summary>
      <p class="hint">{t('cast.cardPrompts.hint')}</p>
      <label class="check">
        <input type="checkbox" bind:checked={draft.honourCardPrompts} />
        <span>{t('cast.honour')}</span>
      </label>
      <label class="field">
        <span class="label">{t('cast.systemPrompt')}</span>
        <textarea class="input mono" rows="3" bind:value={draft.systemPrompt}></textarea>
      </label>
      <label class="field">
        <span class="label">{t('cast.postHistory')}</span>
        <textarea class="input mono" rows="2" bind:value={draft.postHistory}></textarea>
      </label>
    </details>
  {/if}

  {#if character.hasCharacterBook}
    <div class="lore-row">
      <span class="hint">{t('cast.hasLore')}</span>
      <button class="btn small ghost" onclick={importLore}>{t('cast.importLore')}</button>
      {#if loreDone}<span class="hint">{loreDone}</span>{/if}
    </div>
  {/if}

  <div class="actions">
    <button class="btn" onclick={save} disabled={busy || !dirty || !draft.name.trim()}>{t('cast.save')}</button>
    <button class="btn danger" onclick={askDelete} disabled={!!deleting}>{t('cast.delete')}</button>
    {#if errorCode}<span class="error">{tError(errorCode)}</span>{/if}
  </div>

  {#if deleting}
    <div class="confirm-delete">
      <p>{t('cast.confirmDelete', { name: character.name })}</p>
      {#if deleting.book}
        <label class="check">
          <input type="checkbox" bind:checked={withLore} />
          <span>{t('cast.deleteLore', { book: deleting.book })}</span>
        </label>
      {/if}
      <div class="actions">
        <button class="btn danger" onclick={remove}>{t('cast.delete')}</button>
        <button class="btn ghost" onclick={() => (deleting = null)}>{t('chat.cancel')}</button>
      </div>
    </div>
  {/if}
</section>

<style>
  .editor {
    display: flex;
    flex-direction: column;
    gap: 1rem;
    max-inline-size: 44rem;
  }

  .top {
    display: flex;
    gap: 1rem;
    align-items: flex-start;
  }

  .ident {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .badge {
    display: inline-block;
    padding: 0.15rem 0.55rem;
    border-radius: 999px;
    background: color-mix(in srgb, var(--accent) 18%, transparent);
    color: var(--fg);
    font-size: 0.8rem;
  }

  .mono {
    font-family: ui-monospace, 'Cascadia Mono', Consolas, monospace;
    font-size: 0.85rem;
  }

  .card-prompts {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    padding: 0.75rem 0.9rem;
    border: 1px solid var(--border);
    border-radius: 10px;
  }

  .card-prompts[open] {
    display: flex;
  }

  summary {
    cursor: pointer;
    font-weight: 600;
    font-size: 0.9rem;
  }

  .check {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 0.9rem;
  }

  .actions {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }

  .tags {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0.75rem;
  }

  .lore-row {
    display: flex;
    align-items: center;
    gap: 0.6rem;
  }

  .confirm-delete {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    padding: 0.75rem 0.9rem;
    border: 1px solid var(--border);
    border-radius: 10px;
  }

  .confirm-delete p {
    margin: 0;
  }
</style>
