<script lang="ts">
  import Avatar from './Avatar.svelte';
  import Prose from './Prose.svelte';
  import { splitRolls, bandOf, rollText } from './dice';
  import { t } from './i18n/index.svelte';
  import type { Voice } from './voices';
  import FlagCapture from './FlagCapture.svelte';

  // Flat props rather than a store.Message, because the reply being streamed is not a message
  // yet: it has a speaker and text and nothing else.
  let {
    id = '',
    role,
    speakerId = '',
    speakerName = '',
    portraitVersion = 0,
    expressions = [],
    mood = '',
    colour = '',
    voices = [],
    content,
    reasoning = '',
    live = false,
    pending = false,
    readonly = false,
    swipeIndex = 0,
    swipeCount = 1,
    isLast = false,
    busy = false,
    onswipe,
    onregenerate,
    onedit,
    ondelete,
    oncast,
    onflag,
  }: {
    // The stored message, so the chat can scroll to it.
    id?: string;
    role: string;
    speakerId?: string;
    speakerName?: string;
    portraitVersion?: number;
    expressions?: { label: string; version: number }[] | null;
    mood?: string;
    // The speaker's colour (#rrggbb), for their name; '' leaves it plain.
    colour?: string;
    // The cast's colours, so a narrator's quotes can take their speakers'.
    voices?: Voice[];
    content: string;
    // What a thinking model wrote before replying. Shown collapsed; never part of the story.
    reasoning?: string;
    live?: boolean;
    // The player's line just sent, shown before the transcript has it: no tools, no caret.
    pending?: boolean;
    // A past scene's message in the scene reader: no tools.
    readonly?: boolean;
    swipeIndex?: number;
    swipeCount?: number;
    isLast?: boolean;
    busy?: boolean;
    onswipe?: (index: number) => void;
    onregenerate?: () => void;
    onedit?: (text: string) => void;
    ondelete?: () => void;
    // Offered on replies: draft a card for somebody this message introduced.
    oncast?: () => void;
    // Offered on replies while model answers are kept: flag the answer behind it as wrong.
    onflag?: (note: string) => Promise<void>;
  } = $props();

  let editing = $state(false);
  let draft = $state('');

  const narrator = $derived(role === 'narrator');
  const isReply = $derived(role === 'character' || role === 'narrator');
  const name = $derived(narrator ? t('portrait.narrator') : speakerName);

  /** Opens the editor (also from the chat's ↑ shortcut), focused at the end of the text. */
  export function startEdit() {
    draft = content;
    editing = true;
  }

  function focusEnd(node: HTMLTextAreaElement) {
    node.focus();
    node.setSelectionRange(node.value.length, node.value.length);
  }

  function save() {
    if (draft.trim()) onedit?.(draft);
    editing = false;
  }

  function keydown(e: KeyboardEvent) {
    if (e.key === 'Escape') editing = false;
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) save();
  }

  // Swiping right past the last swipe of the last reply writes a new one, as in SillyTavern.
  function next() {
    if (swipeIndex < swipeCount - 1) onswipe?.(swipeIndex + 1);
    else if (isLast) onregenerate?.();
  }
</script>

<article class="msg" data-message={id || undefined} class:player={role === 'player'} class:system={role === 'system'}>
  <Avatar characterId={speakerId} version={portraitVersion} name={speakerName} {narrator} {expressions} {mood} size="md" />
  <div class="body">
    <header>
      <span class="name" style:color={narrator ? undefined : colour || undefined}>{name}</span>
      {#if !live && !pending && !readonly && !editing}
        <span class="tools">
          {#if isReply && (swipeCount > 1 || isLast)}
            <button class="icon-btn" disabled={busy || swipeIndex === 0} onclick={() => onswipe?.(swipeIndex - 1)}
              aria-label={t('chat.swipePrev')}>‹</button>
            <span class="count">{swipeIndex + 1}/{swipeCount}</span>
            <button class="icon-btn" disabled={busy || (!isLast && swipeIndex >= swipeCount - 1)} onclick={next}
              aria-label={t('chat.swipeNext')}>›</button>
          {/if}
          {#if isReply && oncast}
            <button class="icon-btn" disabled={busy} onclick={() => oncast?.()}
              title={t('chat.addToCastHint')}>{t('chat.addToCast')}</button>
          {/if}
          <button class="icon-btn" disabled={busy} onclick={startEdit}>{t('chat.edit')}</button>
          <button class="icon-btn" disabled={busy} onclick={() => ondelete?.()}>{t('chat.delete')}</button>
          {#if isReply && onflag}<FlagCapture flag={onflag} label={t('capture.flagReply')} />{/if}
        </span>
      {/if}
    </header>
    {#if editing}
      <textarea class="input" rows="5" bind:value={draft} onkeydown={keydown} use:focusEnd></textarea>
      <div class="edit-actions">
        <button class="btn small" onclick={save}>{t('chat.saveEdit')}</button>
        <button class="btn small ghost" onclick={() => (editing = false)}>{t('chat.cancel')}</button>
        <span class="hint">{t('chat.editHint')}</span>
      </div>
    {:else}
      {#if reasoning}
        <details class="thoughts">
          <summary>{t('chat.thoughts')}</summary>
          <p>{reasoning}</p>
        </details>
      {/if}
      {#each splitRolls(content) as seg, i (i)}
        {#if seg.kind === 'roll'}
          <div class="roll {bandOf(seg.text)}">🎲 {rollText(seg.text, t)}</div>
        {:else}
          <Prose text={seg.text} {live} voice={narrator ? '' : colour} voices={narrator ? voices : []} />
        {/if}
      {/each}
    {/if}
  </div>
</article>

<style>
  .msg {
    display: flex;
    gap: 0.8rem;
    padding-block: 0.7rem;
    padding-inline: 0.9rem;
    border-radius: 10px;
  }

  .msg.player {
    background: color-mix(in srgb, var(--accent) 7%, transparent);
  }

  .msg.system {
    opacity: 0.8;
    font-style: italic;
  }

  .body {
    flex: 1;
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }

  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
    min-block-size: 1.6rem;
  }

  .name {
    font-weight: 600;
    font-size: 0.9rem;
  }

  .tools {
    display: flex;
    align-items: center;
    gap: 0.1rem;
    opacity: 0;
    transition: opacity 0.12s;
  }

  .msg:hover .tools,
  .msg:focus-within .tools {
    opacity: 1;
  }

  .count {
    font-size: 0.8rem;
    color: var(--fg-faint);
    font-variant-numeric: tabular-nums;
    min-inline-size: 2.2rem;
    text-align: center;
  }

  .thoughts {
    font-size: 0.85rem;
    color: var(--fg-faint);
  }

  .thoughts summary {
    cursor: pointer;
  }

  .thoughts p {
    margin: 0.3rem 0 0.4rem;
    white-space: pre-wrap;
  }

  .roll {
    align-self: flex-start;
    margin-block: 0.2rem;
    padding: 0.25rem 0.65rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-raised);
    font-size: 0.86rem;
    font-variant-numeric: tabular-nums;
  }

  .roll.hit {
    border-color: var(--ok);
  }

  .roll.partial {
    border-color: color-mix(in srgb, var(--ok) 50%, var(--bad));
  }

  .roll.miss {
    border-color: var(--bad);
  }

  .edit-actions {
    display: flex;
    align-items: center;
    gap: 0.4rem;
  }
</style>
