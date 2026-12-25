<script lang="ts">
  // "Begin the story": shown while the world has no message. While the player still has the
  // name a world starts them with it asks for a name (every prompt names the player, and "You"
  // pulled the story into second person) and an optional line about them.
  import type { CastEntry } from '../../bindings/ipg/internal/app/models';
  import ConnectCard from './ConnectCard.svelte';
  import { connection } from './connection.svelte';
  import { t } from './i18n/index.svelte';

  let {
    busy,
    mustName,
    keptHint,
    npcs,
    draft = $bindable(),
    onbegin,
  }: {
    busy: boolean;
    /** The player still has the default name. */
    mustName: boolean;
    /** The opening wish the world keeps (an example world ships one). */
    keptHint: string;
    npcs: CastEntry[];
    /** What is typed, owned by the chat so a failed opening (which hides and shows this panel
     *  again) keeps it. hint is the user's wish for the opening. */
    draft: { name: string; about: string; hint: string };
    onbegin: () => void;
  } = $props();

  // The kept hint fills the box once, while the user has written nothing of their own.
  let hintOffered = '';
  $effect(() => {
    const kept = keptHint;
    if (kept && kept !== hintOffered && !draft.hint.trim()) {
      hintOffered = kept;
      draft.hint = kept;
    }
  });

  const nameTaken = $derived.by(() => {
    const n = draft.name.trim().toLowerCase();
    return n !== '' && npcs.some((c) => c.name.trim().toLowerCase() === n);
  });

  // Only a known "nothing answers" stops the opening: not the first check still being out, nor
  // OpenRouter without a chosen model, which only the status objects to.
  const noModel = $derived(
    !!connection.status && !connection.status.connected && connection.status.errorCode !== 'ERR_CHOOSE_MODEL',
  );

  function begin() {
    if (noModel) return;
    if (mustName && (!draft.name.trim() || nameTaken)) return;
    onbegin();
  }
</script>

<div class="begin">
  <ConnectCard />
  <p class="empty">{t('chat.empty')}</p>
  {#if mustName}
    <label class="who-you">
      <span>{t('chat.playerName')}</span>
      <input class="input" bind:value={draft.name} placeholder={t('chat.playerNameHint')} disabled={busy}
        aria-invalid={nameTaken} />
    </label>
    {#if nameTaken}<p class="hint warn">{t('chat.playerNameTaken')}</p>{/if}
    <textarea class="input" rows="2" bind:value={draft.about} placeholder={t('chat.playerAboutHint')}
      disabled={busy}></textarea>
  {/if}
  <textarea class="input" rows="2" bind:value={draft.hint} placeholder={t('chat.beginHint')}
    disabled={busy}></textarea>
  <button class="btn" disabled={busy || noModel || (mustName && (!draft.name.trim() || nameTaken))} onclick={begin}>
    {t('chat.begin')}
  </button>
  {#if noModel}<p class="hint">{t('chat.beginNoModel')}</p>{/if}
</div>

<style>
  .begin {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    max-inline-size: 36rem;
    margin: 2rem auto;
  }

  .begin .btn {
    align-self: start;
  }

  /* The opening wish an example world offers runs to several lines: show it whole, up to a
     point, rather than two lines and a scrollbar. */
  .begin textarea {
    field-sizing: content;
    min-block-size: 2lh;
    max-block-size: 12lh;
  }

  .who-you {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }

  .who-you span {
    font-size: 0.85rem;
    color: var(--fg-muted);
  }

  .begin .hint {
    margin: 0;
    color: var(--fg-muted);
    font-size: 0.9rem;
  }

  .begin .warn {
    margin: 0;
    color: var(--bad);
  }
</style>
