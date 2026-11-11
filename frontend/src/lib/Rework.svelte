<script lang="ts">
  import { ChatService } from '../../bindings/ipg/internal/app';
  import type { CharacterFields } from '../../bindings/ipg/internal/store/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  // One field rewritten by the model to the user's instruction ("more sarcastic"). The answer
  // replaces the field's text unsaved; the card is saved, or the edit reverted, as usual.
  let {
    worldId,
    fields,
    field,
    onresult,
  }: {
    worldId: string;
    /** The card as it stands, unsaved edits included. */
    fields: () => CharacterFields;
    field: 'description' | 'personality' | 'core' | 'examples';
    onresult: (text: string) => void;
  } = $props();

  let open = $state(false);
  let instruction = $state('');
  let busy = $state(false);
  let errorCode = $state('');

  async function run(e: SubmitEvent) {
    e.preventDefault();
    if (!instruction.trim() || busy) return;
    busy = true;
    errorCode = '';
    try {
      onresult(await ChatService.Rework(worldId, { fields: fields(), field, instruction }));
      open = false;
      instruction = '';
    } catch (err) {
      errorCode = codeOf(err);
    } finally {
      busy = false;
    }
  }
</script>

{#if open}
  <form class="rework" onsubmit={run}>
    <!-- svelte-ignore a11y_autofocus -->
    <input class="input" bind:value={instruction} placeholder={t('rework.placeholder')} disabled={busy} autofocus />
    <button class="btn small" type="submit" disabled={busy || !instruction.trim()}>
      {busy ? t('rework.working') : t('rework.go')}
    </button>
    <button class="icon-btn" type="button" onclick={() => (open = false)} aria-label={t('chat.cancel')}>×</button>
    {#if errorCode}<span class="error">{tError(errorCode)}</span>{/if}
  </form>
{:else}
  <button class="link" type="button" onclick={() => (open = true)} title={t('rework.hint')}>✎ {t('rework.open')}</button>
{/if}

<style>
  .rework {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem;
  }

  .rework .input {
    flex: 1;
    min-inline-size: 12rem;
  }

  .link {
    align-self: flex-start;
    padding: 0;
    border: none;
    background: none;
    font-size: 0.78rem;
    color: var(--fg-muted);
    cursor: pointer;
  }

  .link:hover {
    color: var(--accent);
  }
</style>
