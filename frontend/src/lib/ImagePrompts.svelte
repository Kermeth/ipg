<script lang="ts">
  // A character's image prompts, in their editor: how they look as image tags (drafted by the
  // model once, then theirs to edit), and prompts to copy into an image tool such as InvokeAI.
  // The prompts are put together in Go from app state with no model call, so they can be
  // copied while the story model is unloaded. The story prompts never see any of it.
  import { ChatService, ImageService } from '../../bindings/ipg/internal/app';
  import type { CharacterImage } from '../../bindings/ipg/internal/app/models';
  import type { Character } from '../../bindings/ipg/internal/store/models';
  import { EXPRESSIONS } from './expression';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import { copyText } from './clipboard';

  let {
    character,
    appearance = $bindable(),
    dirty,
    ondrafted,
    readable = false,
    reading = false,
    readDone = false,
    readBlocked = false,
    onread,
  }: {
    character: Character;
    appearance: string;
    /** The appearance has unsaved edits: the prompts read the stored one. */
    dirty: boolean;
    /** A field of the image prompts was stored on its own (appearance or outfit). */
    ondrafted: (c: Character) => void;
    /** The model reads images and they have a portrait: offer reading their look from it. */
    readable?: boolean;
    reading?: boolean;
    /** The last reading stored a new look. */
    readDone?: boolean;
    /** The description has unsaved edits, which a reading would lose. */
    readBlocked?: boolean;
    onread?: () => void;
  } = $props();

  type Kind = 'portrait' | 'sprite' | 'expressions';
  let kind = $state<Kind>('portrait');
  let expression = $state('');
  let dynamic = $state(true);
  let picked = $state<string[]>([...EXPRESSIONS]);
  let made = $state<CharacterImage | null>(null);
  const prompt = $derived(made?.prompt ?? null);
  let drafting = $state(false);
  let draftingOutfit = $state(false);

  // The detailed outfit is stored apart from the card, with its own save. The field follows
  // the stored value only when that changes, so typing is never overwritten by a reload.
  const storedOutfit = $derived(character.outfitTags ?? '');
  let outfit = $state('');
  $effect(() => {
    outfit = storedOutfit;
  });
  let errorCode = $state('');
  let copied = $state(false);

  // Their own labels besides SillyTavern's, so a custom face can be made again.
  const labels = $derived([
    ...EXPRESSIONS,
    ...(character.expressions ?? []).map((e) => e.label).filter((l) => !(EXPRESSIONS as readonly string[]).includes(l)),
  ]);
  const lacking = $derived(labels.filter((l) => !(character.expressions ?? []).some((e) => e.label === l && e.sprite)));

  // Rebuilt whenever what it is made from changes; Go is quick and calls no model.
  $effect(() => {
    const args = [character.id, kind, expression, kind === 'expressions' ? [...picked] : []] as const;
    void character.appearance;
    void character.updatedAt;
    ImageService.CharacterPrompt(...args)
      .then((p) => (made = p))
      .catch((e) => (errorCode = codeOf(e)));
  });

  const positive = $derived(
    !prompt ? '' : kind === 'expressions' && !dynamic ? (prompt.lines ?? []).join('\n') : prompt.positive,
  );

  async function draft() {
    drafting = true;
    errorCode = '';
    try {
      const next = await ChatService.DraftAppearance(character.id);
      appearance = next.appearance;
      ondrafted(next);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      drafting = false;
    }
  }

  // What they wear in their picture: detailed tags here, and the tracker's outfit when nothing
  // tracks it yet. Stored at once, like "Read the portrait".
  let readingOutfit = $state(false);
  async function readOutfit() {
    readingOutfit = true;
    errorCode = '';
    try {
      ondrafted(await ChatService.ReadPortraitOutfit(character.id));
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      readingOutfit = false;
    }
  }

  async function draftOutfit() {
    draftingOutfit = true;
    errorCode = '';
    try {
      ondrafted(await ChatService.DraftOutfit(character.id));
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      draftingOutfit = false;
    }
  }

  async function saveOutfit() {
    errorCode = '';
    try {
      ondrafted(await ImageService.SaveOutfit(character.id, outfit));
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function copy() {
    if (!positive) return;
    copied = await copyText(positive);
    if (copied) setTimeout(() => (copied = false), 1800);
  }

  function toggle(l: string) {
    picked = picked.includes(l) ? picked.filter((x) => x !== l) : [...picked, l];
  }
</script>

<div class="panel">
  <h3>{t('img.section')}</h3>
  <label class="field">
    <span class="label">{t('img.appearance')}</span>
    <textarea class="input grows" rows="2" bind:value={appearance} placeholder={t('img.appearance.placeholder')}></textarea>
    <span class="hint">{t('img.appearance.hint')}</span>
  </label>
  <div class="row">
    <button class="btn small ghost" disabled={drafting || !character.description.trim()} onclick={draft}>
      {drafting ? t('img.drafting') : t('img.draft')}
    </button>
    {#if readable}
      <button
        class="btn small ghost"
        disabled={reading || readBlocked}
        title={readBlocked ? t('img.read.blocked') : t('img.read.hint')}
        onclick={() => onread?.()}
      >
        {reading ? t('img.reading') : t('img.read')}
      </button>
      {#if readDone && !reading}<span class="hint">{t('img.read.done')}</span>{/if}
    {/if}
  </div>

  <label class="field">
    <span class="label">{t('img.outfit')}</span>
    <textarea class="input grows" rows="2" bind:value={outfit} placeholder={t('img.outfit.placeholder')}></textarea>
    <span class="hint">
      {made?.wearing ? t('img.outfit.wearing', { outfit: made.wearing }) : t('img.outfit.notTracked')}
      {t('img.outfit.hint')}
    </span>
  </label>
  {#if made?.stale}<p class="hint warn">{t('img.outfit.stale')}</p>{/if}
  <div class="row">
    <button
      class="btn small ghost"
      disabled={draftingOutfit || (!made?.wearing && !character.description.trim())}
      onclick={draftOutfit}
    >
      {draftingOutfit ? t('img.drafting') : t('img.outfit.draft')}
    </button>
    {#if readable}
      <button class="btn small ghost" disabled={readingOutfit || reading} onclick={readOutfit} title={t('img.outfit.readHint')}>
        {readingOutfit ? t('img.reading') : t('img.outfit.read')}
      </button>
    {/if}
    {#if outfit.trim() !== storedOutfit}
      <button class="btn small" onclick={saveOutfit}>{t('img.outfit.save')}</button>
    {/if}
    {#if errorCode}<span class="error">{tError(errorCode)}</span>{/if}
  </div>

  <div class="row">
    <div class="seg" role="radiogroup" aria-label={t('img.kind')}>
      {#each ['portrait', 'sprite', 'expressions'] as const as k (k)}
        <button
          class="btn small"
          class:ghost={kind !== k}
          role="radio"
          aria-checked={kind === k}
          title={t(`img.size.${k}`)}
          onclick={() => (kind = k)}
        >
          {t(`img.kind.${k}`)}
        </button>
      {/each}
    </div>
    {#if kind !== 'expressions'}
      <select class="input" bind:value={expression} aria-label={t('img.expression')}>
        <option value="">{t('img.expression.none')}</option>
        {#each labels as l (l)}<option value={l}>{l}</option>{/each}
      </select>
    {/if}
  </div>

  <p class="hint size">{t(`img.size.${kind}`)}</p>

  {#if kind === 'expressions'}
    <div class="row">
      <button class="btn small ghost" onclick={() => (picked = [...labels])}>{t('img.labels.all')}</button>
      <button class="btn small ghost" onclick={() => (picked = [...lacking])}>{t('img.labels.lacking', { n: lacking.length })}</button>
      <button class="btn small ghost" onclick={() => (picked = [])}>{t('img.labels.none')}</button>
      <label class="check">
        <input type="checkbox" bind:checked={dynamic} />
        <span>{t('img.dynamic')}</span>
      </label>
    </div>
    <div class="labels">
      {#each labels as l (l)}
        <label class="chip" class:on={picked.includes(l)}>
          <input type="checkbox" checked={picked.includes(l)} onchange={() => toggle(l)} />
          {l}
        </label>
      {/each}
    </div>
    <p class="hint">{dynamic ? t('img.dynamic.hint') : t('img.lines.hint')}</p>
  {/if}

  {#if !character.appearance}
    <p class="hint warn">{t('img.noAppearance')}</p>
  {:else if dirty}
    <p class="hint warn">{t('img.unsaved')}</p>
  {/if}

  <label class="field">
    <span class="label">{t('img.positive')}</span>
    <textarea class="input mono" rows={kind === 'expressions' && !dynamic ? 8 : 4} readonly value={positive}></textarea>
  </label>
  <div class="row">
    <button class="btn small" disabled={!positive} onclick={copy}>
      {copied ? t('img.copied') : t('img.copy')}
    </button>
    <span class="hint">{t('img.settingsHint')}</span>
  </div>
</div>

<style>
  .panel {
    display: flex;
    flex-direction: column;
    gap: 0.9rem;
    padding: 1rem 1.1rem;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--bg-raised);
  }

  h3 {
    margin: 0;
    font-size: 0.75rem;
    font-weight: 700;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .hint {
    margin: 0;
  }

  .size {
    margin-block-start: -0.5rem;
  }

  .warn {
    color: var(--fg-muted);
    font-style: italic;
  }

  .row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.6rem;
  }

  .seg {
    display: flex;
    gap: 0.25rem;
  }

  .grows {
    field-sizing: content;
    min-block-size: 3.5rem;
    line-height: 1.5;
  }

  .mono {
    font-family: ui-monospace, 'Cascadia Mono', Consolas, monospace;
    font-size: 0.82rem;
    resize: vertical;
  }

  .labels {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
  }

  .chip {
    display: inline-flex;
    align-items: center;
    padding: 0.15rem 0.6rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    font-size: 0.8rem;
    color: var(--fg-muted);
    cursor: pointer;
  }

  .chip.on {
    border-color: color-mix(in srgb, var(--accent) 60%, var(--border));
    background: color-mix(in srgb, var(--accent) 18%, transparent);
    color: var(--fg);
  }

  .chip input {
    position: absolute;
    opacity: 0;
    pointer-events: none;
  }

  .chip:focus-within {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }

  .check {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    font-size: 0.9rem;
  }

  .error {
    color: var(--bad);
    font-size: 0.85rem;
  }
</style>
