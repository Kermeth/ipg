<script lang="ts">
  import type { Conceived } from '../../bindings/ipg/internal/app/models';
  import type { Location } from '../../bindings/ipg/internal/store/models';
  import TagInput from './TagInput.svelte';
  import Rework from './Rework.svelte';
  import Interview from './Interview.svelte';
  import { t } from './i18n/index.svelte';

  // A character the model invented, every field editable before anything is stored. Rework
  // rewrites one field by instruction; the interview tries their voice. "Add to cast" stores
  // what is shown.
  let {
    worldId,
    conceived = $bindable(),
    locations,
    hereId,
    others,
    playerName,
    busy,
    existing = false,
    player = false,
    onadopt,
    onagain,
    onback,
  }: {
    worldId: string;
    conceived: Conceived;
    locations: Location[];
    hereId: string;
    /** The cast's names, offered for a bond. */
    others: string[];
    playerName: string;
    busy: boolean;
    /** Fleshing out a character who exists: no place to choose, and the button applies. */
    existing?: boolean;
    /** The player's own character: their card is the description alone. */
    player?: boolean;
    onadopt: (bringIn: boolean) => void;
    onagain: () => void;
    onback: () => void;
  } = $props();

  let bringIn = $state(false);
  const closenessSteps = [5, 4, 3, 2, 1, 0, -1, -2, -3, -4, -5];
  const fields = () => conceived.fields;

  function keepExample(q: string, a: string) {
    const block = ['<START>', q ? `{{user}}: ${q}` : '', `{{char}}: ${a}`].filter(Boolean).join('\n');
    const now = conceived.fields.mesExample.trim();
    conceived.fields.mesExample = now ? `${now}\n${block}` : block;
  }
</script>

<div class="review">
  <label class="field">
    <span class="label">{t('cast.name')}</span>
    <input class="input name" bind:value={conceived.fields.name} placeholder={t('newchar.namePlaceholder')} />
    {#if !conceived.fields.name.trim()}<span class="hint">{t('newchar.nameTaken')}</span>{/if}
  </label>
{#if !player}
  <label class="field">
    <span class="label">{t('cast.core')}</span>
    <input class="input" bind:value={conceived.fields.core} />
  </label>
  <Rework {worldId} {fields} field="core" onresult={(v) => (conceived.fields.core = v)} />
  {/if}

  <label class="field">
    <span class="label">{t('cast.description')}</span>
    <textarea class="input" rows="9" bind:value={conceived.fields.description}></textarea>
  </label>
  <Rework {worldId} {fields} field="description" onresult={(v) => (conceived.fields.description = v)} />

  {#if !player}
  <label class="field">
    <span class="label">{t('cast.personality')}</span>
    <textarea class="input" rows="3" bind:value={conceived.fields.personality}></textarea>
  </label>
  <Rework {worldId} {fields} field="personality" onresult={(v) => (conceived.fields.personality = v)} />

  <label class="field">
    <span class="label">{t('cast.mesExample')}</span>
    <textarea class="input mono" rows="6" bind:value={conceived.fields.mesExample}></textarea>
  </label>
  <Rework {worldId} {fields} field="examples" onresult={(v) => (conceived.fields.mesExample = v)} />

  <details class="box">
    <summary>{t('interview.title')}</summary>
    <Interview {worldId} {fields} {playerName} onkeep={keepExample} />
  </details>
  {/if}

  <div class="tags">
    <div class="field">
      <span class="label">{t('cast.strengths')}</span>
      <TagInput bind:tags={conceived.fields.strengths} tone="good" label={t('cast.strengths')} placeholder={t('cast.strengthsHint')} />
    </div>
    <div class="field">
      <span class="label">{t('cast.weaknesses')}</span>
      <TagInput bind:tags={conceived.fields.weaknesses} tone="bad" label={t('cast.weaknesses')} placeholder={t('cast.weaknessesHint')} />
    </div>
  </div>

  <label class="field">
    <span class="label">{t('newchar.outfit')}</span>
    <input class="input" bind:value={conceived.outfit} />
  </label>
  <div class="field">
    <span class="label">{t('newchar.inventory')}</span>
    <TagInput bind:tags={conceived.inventory} label={t('newchar.inventory')} placeholder={t('newchar.inventoryHint')} />
  </div>

  <div class="field">
    <span class="label">{t('cast.section.bonds')}</span>
    {#each conceived.fields.bonds ?? [] as b, i (i)}
      <div class="bond">
        <input class="input with" list="conceived-names" bind:value={b.with} aria-label={t('cast.bonds.with')} />
        <input class="input what" bind:value={b.bond} aria-label={t('cast.bonds.what')} />
        <select class="input close" bind:value={b.closeness} aria-label={t('cast.bonds.closeness')}>
          {#each closenessSteps as n (n)}<option value={n}>{n > 0 ? `+${n}` : n}</option>{/each}
        </select>
        <button class="icon-btn" onclick={() => (conceived.fields.bonds = (conceived.fields.bonds ?? []).filter((_, j) => j !== i))}
          aria-label={t('cast.bonds.remove')}>×</button>
      </div>
    {/each}
    <datalist id="conceived-names">
      {#if !player}<option value={'{{user}}'}>{t('cast.bonds.player')}</option>{/if}
      {#each others as n (n)}<option value={n}></option>{/each}
    </datalist>
  </div>

  <div class="field">
    <span class="label">{t('newchar.past')}</span>
    <span class="hint">{t('newchar.pastHint')}</span>
    {#each conceived.backstory ?? [] as p, i (i)}
      <div class="past">
        <textarea class="input" rows="2" bind:value={p.text}></textarea>
        <button class="icon-btn" onclick={() => (conceived.backstory = (conceived.backstory ?? []).filter((_, j) => j !== i))}
          aria-label={t('newchar.pastRemove')}>×</button>
      </div>
    {/each}
  </div>

  {#if !existing}
  <label class="field">
    <span class="label">{t('newchar.place')}</span>
    <select class="input" bind:value={conceived.placeId}>
      <option value="">{t('newchar.placeNone')}</option>
      {#each locations as l (l.id)}<option value={l.id}>{l.name}{l.id === hereId ? ` (${t('newchar.here')})` : ''}</option>{/each}
    </select>
  </label>
  {#if conceived.placeId && conceived.placeId === hereId}
    <label class="check">
      <input type="checkbox" bind:checked={bringIn} />
      <span>{t('newchar.bringIn')}</span>
    </label>
  {/if}
  {/if}

  <div class="actions">
    <button class="btn" disabled={busy || !conceived.fields.name.trim()} onclick={() => onadopt(bringIn)}>{existing ? t('flesh.apply') : t('newchar.adopt')}</button>
    <button class="btn ghost" disabled={busy} onclick={onagain}>{t('newchar.again')}</button>
    <button class="btn ghost" disabled={busy} onclick={onback}>{existing ? t('flesh.discard') : t('newchar.back')}</button>
  </div>
</div>

<style>
  .review {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }

  .name {
    font-weight: 600;
  }

  .tags {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0.8rem;
  }

  .bond,
  .past {
    display: flex;
    gap: 0.4rem;
    align-items: flex-start;
  }

  .bond .with {
    inline-size: 9rem;
  }

  .bond .what,
  .past .input {
    flex: 1;
  }

  .bond .close {
    inline-size: auto;
  }

  .box {
    padding: 0.6rem 0.8rem;
    border: 1px solid var(--border);
    border-radius: 10px;
  }

  .box summary {
    cursor: pointer;
    font-weight: 600;
  }

  .box[open] summary {
    margin-block-end: 0.6rem;
  }

  .check {
    display: flex;
    gap: 0.4rem;
    align-items: center;
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    padding-block-start: 0.4rem;
  }
</style>
