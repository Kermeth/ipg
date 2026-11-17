<script lang="ts">
  import { CharacterService, ChatService } from '../../bindings/ipg/internal/app';
  import type { ChatView } from '../../bindings/ipg/internal/app/models';
  import type { CharacterFields } from '../../bindings/ipg/internal/store/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  // Turning somebody the story introduced into a character: name who, let the model draft a
  // card from the transcript, review it, add them to the scene. Nothing is stored until the
  // last step.
  // bringIn adds them to the scene once saved (from the chat); from the Memory screen they may
  // be anywhere, so it is off there and ondone gets null.
  let {
    worldId,
    messageId,
    initialWho = '',
    suggestionId = '',
    roleOnly = false,
    bringIn = true,
    onclose,
    ondone,
  }: {
    worldId: string;
    messageId: string;
    initialWho?: string;
    // suggestionId drafts and adopts somebody the memory suggested; roleOnly says the story
    // knows them only by a role, so the model names them and who cannot be changed.
    suggestionId?: string;
    roleOnly?: boolean;
    bringIn?: boolean;
    onclose: () => void;
    ondone: (view: ChatView | null) => void;
  } = $props();

  // svelte-ignore state_referenced_locally
  let who = $state(initialWho);
  let draft = $state<CharacterFields | null>(null);
  let busy = $state(false);
  let errorCode = $state('');

  async function propose(e?: SubmitEvent) {
    e?.preventDefault();
    if (!who.trim() || busy) return;
    busy = true;
    errorCode = '';
    try {
      draft =
        suggestionId && (roleOnly || who.trim() === initialWho.trim())
          ? await ChatService.DraftSuggested(worldId, suggestionId)
          : await ChatService.DraftCharacter(worldId, messageId, who);
    } catch (err) {
      errorCode = codeOf(err);
    } finally {
      busy = false;
    }
  }

  async function add() {
    if (!draft || busy) return;
    busy = true;
    errorCode = '';
    try {
      if (suggestionId) {
        // A role-only person is placed at their own place; they join only if the scene is there.
        const c = await ChatService.AdoptSuggested(worldId, suggestionId, draft, bringIn && roleOnly);
        if (!bringIn) ondone(null);
        else if (roleOnly) ondone(await ChatService.View(worldId));
        else ondone(await ChatService.SetPresent(worldId, c.id, true));
        return;
      }
      const c = await CharacterService.Create(worldId, draft);
      ondone(bringIn ? await ChatService.SetPresent(worldId, c.id, true) : null);
    } catch (err) {
      errorCode = codeOf(err);
      busy = false;
    }
  }
</script>

<section class="draft">
  <header>
    <strong>{t('draft.title')}</strong>
    <button class="icon-btn" onclick={onclose} aria-label={t('chat.cancel')}>×</button>
  </header>

  {#if !draft}
    <form class="who" onsubmit={propose}>
      <input class="input" bind:value={who} placeholder={t('draft.whoPlaceholder')} disabled={busy || roleOnly} />
      <button class="btn" type="submit" disabled={busy || !who.trim()}>
        {busy ? t('draft.drafting') : t('draft.propose')}
      </button>
    </form>
    <p class="hint">{roleOnly ? t('draft.roleHint') : t('draft.hint')}</p>
  {:else}
    <label class="field">
      <span class="label">{t('cast.name')}</span>
      <input class="input" bind:value={draft.name} />
    </label>
    {#if draft.role}
      <label class="field">
        <span class="label">{t('cast.role')}</span>
        <input class="input" bind:value={draft.role} />
      </label>
    {/if}
    <label class="field">
      <span class="label">{t('cast.description')}</span>
      <textarea class="input" rows="4" bind:value={draft.description}></textarea>
    </label>
    <label class="field">
      <span class="label">{t('cast.personality')}</span>
      <input class="input" bind:value={draft.personality} />
    </label>
    <div class="actions">
      <button class="btn" onclick={add} disabled={busy || !draft.name.trim()}>{t('draft.add')}</button>
      <button class="btn ghost" onclick={() => propose()} disabled={busy}>{t('draft.again')}</button>
      <span class="hint">{t('draft.reviewHint')}</span>
    </div>
  {/if}
  {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
</section>

<style>
  .draft {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    padding: 0.8rem 0.95rem;
    border: 1px solid var(--accent);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  header {
    display: flex;
    justify-content: space-between;
    align-items: center;
  }

  .who {
    display: flex;
    gap: 0.5rem;
  }

  .actions {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }
</style>
