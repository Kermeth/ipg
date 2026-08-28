<script lang="ts">
  import type { CastEntry } from '../../bindings/ipg/internal/app/models';
  import type { Detail } from '../../bindings/ipg/internal/rules/models';
  import { t } from './i18n/index.svelte';
  import Avatar from './Avatar.svelte';
  import Prose from './Prose.svelte';
  import Roll from './Roll.svelte';

  // One entry in the transcript. Flat props rather than a Turn, because the line currently
  // streaming is not a Turn yet — it has a role, a speaker and text, and nothing else — and
  // rendering it through a second copy of this markup is how the two drift apart.
  let {
    role,
    speaker = '',
    who = undefined,
    content,
    roll = null,
    outcome = '',
    live = false,
    editable = false,
    onAim = undefined,
    onEdit = undefined,
    onRemove = undefined,
    onRetry = undefined,
  }: {
    role: string;
    speaker?: string;
    // The character behind the name, when the cast still holds one. A turn stores its
    // speaker as a NAME so the transcript outlives the session, which means a face has to be
    // looked up and may not be there any more.
    who?: CastEntry | undefined;
    content: string;
    roll?: Detail | null;
    outcome?: string;
    live?: boolean;
    // Off for the line still streaming, and while the queue is busy: there is nothing in the
    // database yet to edit, and a turn in flight is reading this transcript to build its
    // prompt.
    editable?: boolean;
    onAim?: ((name: string) => void) | undefined;
    onEdit?: ((text: string) => Promise<void>) | undefined;
    onRemove?: (() => Promise<void>) | undefined;
    /**
     * Have the model write this reply again. Passed only for the LAST reply in the scene,
     * because that is the only one Retry can rewrite — it reuses the roll and the move the
     * turn already recorded, so there is nothing for it to reconstruct further back.
     */
    onRetry?: (() => Promise<void>) | undefined;
  } = $props();

  const isPlayer = $derived(role === 'player');
  const isNPC = $derived(role === 'npc');

  const label = $derived(
    isPlayer ? t('play.you') : isNPC ? speaker || t('play.npc') : t('play.narrator'),
  );

  let editing = $state(false);
  let draft = $state('');
  let saving = $state(false);

  function startEditing() {
    draft = content;
    editing = true;
  }

  async function save() {
    const text = draft.trim();
    if (!text || saving) return;
    saving = true;
    try {
      await onEdit?.(text);
      editing = false;
    } finally {
      saving = false;
    }
  }

  async function remove() {
    if (saving) return;
    // Confirmed, and the confirmation says what it does not undo. A check has already applied
    // its tags; deleting the prose does not un-wound anybody, and the turn counter stays where
    // it is. Pretending otherwise would be worse than the honest sentence.
    if (!confirm(t('play.confirmRemoveTurn'))) return;
    saving = true;
    try {
      await onRemove?.();
    } finally {
      saving = false;
    }
  }

  async function rewrite() {
    if (saving) return;
    saving = true;
    try {
      await onRetry?.();
    } finally {
      saving = false;
    }
  }

  function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault();
      editing = false;
    }
  }
</script>

<article class="turn {role}" class:live>
  <Avatar
    characterId={who?.id ?? ''}
    version={who?.portraitVersion ?? 0}
    name={who?.name ?? (isNPC ? label : '')}
    narrator={!isPlayer && !isNPC}
    onclick={isNPC && who && onAim ? () => onAim(who.name) : undefined}
  />
  <div class="body">
    <span class="who">{label}</span>
    {#if roll}
      <!-- The arithmetic stays attached to the reply it produced, so it is still there when
           the campaign is reopened rather than living only in the live event. -->
      <Roll detail={roll} />
    {:else if outcome}
      <!-- Written before migration 010: the readout line is all this turn ever had, and
           showing it is honest where rebuilding a structure from it would not be. -->
      <code class="outcome">{outcome}</code>
    {/if}
    {#if editing}
      <!-- svelte-ignore a11y_autofocus -->
      <textarea bind:value={draft} onkeydown={onKeydown} rows="4" autofocus></textarea>
      <p class="warn">{t('play.editTurnWarning')}</p>
      <div class="editing">
        <button onclick={save} disabled={saving || !draft.trim()}>{t('play.saveTurn')}</button>
        <button class="link" onclick={() => (editing = false)}>{t('cast.cancel')}</button>
      </div>
    {:else}
      <Prose text={content} {live} />
      {#if editable}
        <div class="tools">
          <button class="link" onclick={startEditing}>{t('play.editTurn')}</button>
          <button class="link" onclick={remove} disabled={saving}>{t('play.removeTurn')}</button>
          {#if onRetry}
            <button class="link" onclick={rewrite} disabled={saving} title={t('play.retryHint')}>
              {t('play.retry')}
            </button>
          {/if}
        </div>
      {/if}
    {/if}
  </div>
</article>

<style>
  /* Face beside the words: the avatar column is fixed, the body takes the rest. minmax(0,1fr)
     rather than 1fr so a long unbroken word cannot push the column wider than the panel. */
  .turn {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    align-items: start;
    gap: 0.7rem;
  }

  .body { display: flex; flex-direction: column; gap: 0.2rem; min-inline-size: 0; }

  .who {
    font-size: 0.72rem;
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .outcome {
    align-self: flex-start;
    font-size: 0.78rem;
    color: color-mix(in srgb, var(--accent) 70%, var(--fg-muted));
  }

  /* Hidden until the turn is hovered or something in it has focus. These are director's
     tools, used rarely; on screen at all times they would compete with the prose, which is
     the thing the panel exists to be read. Focus-within keeps them reachable by keyboard. */
  .tools {
    display: flex;
    gap: 0.6rem;
    margin-block-start: 0.15rem;
    opacity: 0;
    transition: opacity 120ms ease;
  }
  .turn:hover .tools,
  .turn:focus-within .tools { opacity: 1; }

  .editing { display: flex; align-items: center; gap: 0.6rem; margin-block-start: 0.35rem; }

  .warn {
    margin: 0.35rem 0 0;
    font-size: 0.76rem;
    color: var(--fg-faint);
  }

  textarea {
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

  button {
    padding-block: 0.35rem;
    padding-inline: 0.8rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: var(--accent);
    color: var(--accent-fg);
    font: inherit;
    font-size: 0.85rem;
    font-weight: 600;
    cursor: pointer;
  }

  button:disabled { opacity: 0.55; cursor: default; }

  button.link {
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg-muted);
    font-weight: 400;
    font-size: 0.76rem;
    text-decoration: underline;
  }
</style>
