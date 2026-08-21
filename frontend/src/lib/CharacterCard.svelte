<script lang="ts">
  // The eight-field description, shared by the player's sheet and the cast editor.
  //
  // One component rather than two forms: the fields, their order, their limits and their
  // placeholders are identical for a player character and an NPC, and two copies of an
  // eight-field form drift within a week.
  import { untrack } from 'svelte';
  import type { Card } from '../../bindings/ipg/internal/store/models';
  import { t } from './i18n/index.svelte';

  let {
    card,
    kind = 'npc',
    disabled = false,
    onchange,
  }: {
    card: Card;
    /** A player character is never given their own secrets in the Narrator's prompt. */
    kind?: string;
    disabled?: boolean;
    onchange: (card: Card) => void;
  } = $props();

  // Matches store.MaxCardField. Duplicated rather than fetched: it is a number in a label,
  // and the store trims to it whatever the form allows through.
  const MAX = 600;

  // A local copy seeded once, following RuleEditor: the parent owns the saved card, and
  // typing here must not mutate it until the caller asks for the change.
  let draft = $state<Card>(untrack(() => ({ ...card })));

  // Authoring order, deliberately not the order the prompt ranks them in. This is the list
  // the user thinks in; the model's priorities are internal/memory's business.
  const fields = $derived([
    { key: 'appearance' as const, label: t('card.appearance'), hint: '' },
    { key: 'manner' as const, label: t('card.manner'), hint: '' },
    { key: 'background' as const, label: t('card.background'), hint: '' },
    { key: 'beliefs' as const, label: t('card.beliefs'), hint: '' },
    { key: 'fears' as const, label: t('card.fears'), hint: '' },
    { key: 'relationships' as const, label: t('card.relationships'), hint: '' },
    {
      key: 'secrets' as const,
      label: t('card.secrets'),
      hint: kind === 'pc' ? t('card.secretsHint') : '',
    },
    { key: 'speech' as const, label: t('card.speech'), hint: '' },
  ]);

  function edited() {
    onchange({ ...draft });
  }
</script>

<div class="card-fields">
  <div class="head">
    <span class="label">{t('card.title')}</span>
  </div>
  <span class="hint">{t('card.hint')}</span>

  <div class="grid">
    {#each fields as field (field.key)}
      <label class="field">
        <span class="row">
          <span class="name">{field.label}</span>
          <span class="count" class:full={(draft[field.key] ?? '').length >= MAX}>
            {t('card.count', { n: (draft[field.key] ?? '').length, max: MAX })}
          </span>
        </span>
        <textarea
          bind:value={draft[field.key]}
          oninput={edited}
          placeholder={t(`card.${field.key}Placeholder`)}
          maxlength={MAX}
          rows="2"
          {disabled}
        ></textarea>
        {#if field.hint}
          <span class="hint">{field.hint}</span>
        {/if}
      </label>
    {/each}
  </div>
</div>

<style>
  .card-fields {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
  }

  .label {
    font-size: 0.85rem;
    font-weight: 600;
    color: var(--fg-muted);
  }

  .hint {
    font-size: 0.8rem;
    color: var(--fg-faint);
    line-height: 1.45;
  }

  /* Two columns so eight fields read as four rows rather than a wall. Collapses to one on a
     narrow window, where a two-column textarea is unusable. */
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(16rem, 1fr));
    gap: 0.75rem;
    margin-block-start: 0.25rem;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    min-inline-size: 0;
  }

  .row {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 0.5rem;
  }

  .name {
    font-size: 0.82rem;
    font-weight: 600;
    color: var(--fg-muted);
  }

  .count {
    font-size: 0.72rem;
    color: var(--fg-faint);
    font-variant-numeric: tabular-nums;
  }

  .count.full {
    color: var(--bad);
  }

  textarea {
    inline-size: 100%;
    padding-block: 0.5rem;
    padding-inline: 0.65rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
    font-size: 0.92rem;
    resize: vertical;
  }

  textarea:disabled {
    opacity: 0.6;
  }
</style>
