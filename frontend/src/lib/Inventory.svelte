<script lang="ts">
  import { ItemService } from '../../bindings/ipg';
  import type { InventoryView } from '../../bindings/ipg/models';
  import type { Item } from '../../bindings/ipg/internal/store/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  let {
    campaignId,
    ownerId,
    heading = true,
    onChange = undefined,
    oncount = undefined,
  }: {
    campaignId: string;
    ownerId: string;
    /** False where the caller already titles the section this sits in, as the sheet does. */
    heading?: boolean;
    // The sheet's tag lists do not change when gear does — a granted tag is derived and is
    // shown here rather than there — but the caller may still want to know.
    onChange?: (() => void) | undefined;
    // How many things are carried, reported after every load so a caller that folds this
    // panel away can say so in its header without fetching the same list again.
    oncount?: ((n: number) => void) | undefined;
  } = $props();

  let view = $state<InventoryView | null>(null);
  let errorCode = $state('');
  let adding = $state(false);

  let name = $state('');
  let kind = $state('gear');
  let qty = $state(1);
  let grantsSlug = $state('');
  let emptySlug = $state('');
  let needsEquipped = $state(true);
  let notes = $state('');

  const items = $derived(view?.items ?? []);
  const granted = $derived(view?.granted ?? []);
  const kinds = $derived(view?.kinds ?? []);
  const grants = $derived(view?.grants ?? []);
  // The tag catalog is the authority on what a condition is called, and it travels with the
  // view already localized — so the label for a slug comes from there rather than from a
  // second copy in the i18n files that would eventually disagree with it.
  const grantLabels = $derived(new Map(grants.map((g) => [g.slug, g.label])));

  $effect(() => {
    const c = campaignId;
    const o = ownerId;
    void refresh(c, o);
  });

  async function refresh(c = campaignId, o = ownerId) {
    if (!o) return;
    try {
      view = await ItemService.Inventory(c, o);
      oncount?.((view.items ?? []).length);
      errorCode = '';
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  function reset() {
    name = '';
    kind = 'gear';
    qty = 1;
    grantsSlug = '';
    emptySlug = '';
    needsEquipped = true;
    notes = '';
  }

  async function add() {
    if (!name.trim()) return;
    errorCode = '';
    try {
      await ItemService.Save({
        campaignId,
        id: '',
        ownerId,
        name,
        kind,
        qty,
        equipped: false,
        grantsSlug,
        emptySlug,
        needsEquipped,
        notes,
      });
      adding = false;
      reset();
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
    onChange?.();
  }

  async function equip(item: Item, on: boolean) {
    errorCode = '';
    try {
      await ItemService.Equip(campaignId, item.id, on);
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
    onChange?.();
  }

  async function spend(item: Item, delta: number) {
    errorCode = '';
    try {
      await ItemService.Spend(campaignId, item.id, delta);
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
    onChange?.();
  }

  async function drop(item: Item) {
    if (!confirm(t('items.confirmDrop', { name: item.name }))) return;
    errorCode = '';
    try {
      await ItemService.Drop(campaignId, item.id);
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
    onChange?.();
  }

  // A supply is the only kind where a count means anything: one sword is one sword, and
  // "40 marks" is the whole point of a purse.
  function counts(item: Item): boolean {
    return item.kind === 'supply' || item.kind === 'money';
  }

  function conditionLabel(slug: string): string {
    return grantLabels.get(slug) ?? slug;
  }
</script>

<div class="card">
  {#if heading}
    <h3>{t('items.title')}</h3>
  {/if}
  <p class="hint">{t('items.hint')}</p>

  {#if errorCode}
    <p class="error">{tError(errorCode)}</p>
  {/if}

  {#if items.length === 0}
    <p class="empty">{t('items.empty')}</p>
  {:else}
    <ul class="items">
      {#each items as item (item.id)}
        <li>
          <div class="row">
            <span class="name">{item.name}</span>
            <span class="kind">{t(`itemKind.${item.kind}`)}</span>
            {#if counts(item)}
              <span class="qty">
                <button type="button" onclick={() => spend(item, -1)} disabled={item.qty === 0}>−</button>
                <b>{item.qty}</b>
                <button type="button" onclick={() => spend(item, 1)}>+</button>
              </span>
            {/if}
            {#if item.needsEquipped}
              <label class="equip">
                <input
                  type="checkbox"
                  checked={item.equipped}
                  onchange={(e) => equip(item, (e.currentTarget as HTMLInputElement).checked)}
                />
                {t('items.equipped')}
              </label>
            {/if}
            <button type="button" class="link" onclick={() => drop(item)}>{t('items.drop')}</button>
          </div>
          {#if item.grantsSlug || item.emptySlug}
            <p class="grant">
              {#if item.grantsSlug}
                <span class:good={item.grantsPolarity > 0} class:bad={item.grantsPolarity < 0}>
                  {item.grantsPolarity > 0 ? '+1' : '−1'} {conditionLabel(item.grantsSlug)}
                </span>
              {/if}
              {#if item.emptySlug}
                <span class="when-empty">
                  {t('items.whenEmpty', { condition: conditionLabel(item.emptySlug) })}
                </span>
              {/if}
            </p>
          {/if}
          {#if item.notes}
            <p class="notes">{item.notes}</p>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}

  {#if granted.length > 0}
    <!-- Derived, not stored. There is no clear button because the way to lose one of these is
         to drop the thing giving it to you. -->
    <p class="granted">
      {t('items.granting')}
      {#each granted as tag (tag.slug)}
        <span class="tag" class:bad={tag.polarity < 0}>{tag.label || tag.slug}</span>
      {/each}
    </p>
  {/if}

  {#if adding}
    <!-- A div rather than a <form>: this panel renders inside the cast editor's form, and a
         form inside a form is invalid. Every button below is type="button" for the same
         reason — a bare one submits whatever form happens to be around it. -->
    <div class="adder">
      <label>
        {t('items.name')}
        <input bind:value={name} placeholder={t('items.namePlaceholder')}
               onkeydown={(e) => { if (e.key === 'Enter') { e.preventDefault(); void add(); } }} />
      </label>
      <div class="fields">
        <label>
          {t('items.kind')}
          <select bind:value={kind}>
            {#each kinds as k (k)}
              <option value={k}>{t(`itemKind.${k}`)}</option>
            {/each}
          </select>
        </label>
        {#if kind === 'supply' || kind === 'money'}
          <label>
            {t('items.qty')}
            <input type="number" min="0" bind:value={qty} />
          </label>
        {/if}
      </div>

      {#if kind !== 'money'}
        <div class="fields">
          <label>
            {t('items.grants')}
            <select bind:value={grantsSlug}>
              <option value="">{t('items.grantsNothing')}</option>
              {#each grants as g (g.slug)}
                <option value={g.slug}>{g.polarity > 0 ? '+1' : '−1'} {g.label}</option>
              {/each}
            </select>
          </label>
          {#if kind === 'supply'}
            <label>
              {t('items.whenEmptyLabel')}
              <select bind:value={emptySlug}>
                <option value="">{t('items.grantsNothing')}</option>
                {#each grants as g (g.slug)}
                  <option value={g.slug}>{g.polarity > 0 ? '+1' : '−1'} {g.label}</option>
                {/each}
              </select>
            </label>
          {/if}
        </div>
        <label class="inline">
          <input type="checkbox" bind:checked={needsEquipped} />
          {t('items.needsEquipped')}
        </label>
      {/if}

      <label>
        {t('items.notes')}
        <input bind:value={notes} />
      </label>
      <p class="hint">{t('items.grantHint')}</p>
      <div class="actions">
        <button type="button" onclick={add} disabled={!name.trim()}>{t('items.add')}</button>
        <button type="button" class="link" onclick={() => { adding = false; reset(); }}>
          {t('cast.cancel')}
        </button>
      </div>
    </div>
  {:else}
    <button type="button" class="link" onclick={() => (adding = true)}>{t('items.new')}</button>
  {/if}
</div>

<style>
  .card { display: flex; flex-direction: column; gap: 0.5rem; }

  h3 { margin: 0; font-size: 1rem; }

  .items { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 0.5rem; }
  .items > li { display: flex; flex-direction: column; gap: 0.15rem; }

  .row { display: flex; align-items: center; gap: 0.6rem; flex-wrap: wrap; }
  .name { font-weight: 600; font-size: 0.92rem; }

  .kind {
    font-size: 0.68rem;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .qty { display: inline-flex; align-items: center; gap: 0.35rem; font-size: 0.88rem; }
  .qty button {
    padding: 0 0.4rem;
    border: 1px solid var(--border);
    border-radius: 6px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
    cursor: pointer;
  }

  .equip { display: inline-flex; align-items: center; gap: 0.3rem; font-size: 0.78rem; color: var(--fg-muted); }

  .grant { margin: 0; font-size: 0.78rem; color: var(--fg-muted); display: flex; gap: 0.6rem; flex-wrap: wrap; }
  .grant .good { color: var(--good, var(--accent)); }
  .grant .bad { color: var(--bad); }
  .when-empty { color: var(--fg-faint); }

  .notes { margin: 0; font-size: 0.8rem; color: var(--fg-faint); font-style: italic; }

  .granted { margin: 0.25rem 0 0; display: flex; align-items: center; gap: 0.35rem; flex-wrap: wrap; font-size: 0.78rem; color: var(--fg-faint); }

  .tag {
    padding: 0.05rem 0.45rem;
    border: 1px solid color-mix(in srgb, var(--accent) 30%, var(--border));
    border-radius: 999px;
    color: var(--fg-muted);
  }
  .tag.bad {
    border-color: color-mix(in srgb, var(--bad) 40%, var(--border));
    color: color-mix(in srgb, var(--bad) 80%, var(--fg-muted));
  }

  .adder { display: flex; flex-direction: column; gap: 0.5rem; margin-block-start: 0.3rem; }
  .fields { display: flex; gap: 0.7rem; flex-wrap: wrap; }
  .fields label { flex: 1; min-inline-size: 9rem; }

  label { display: flex; flex-direction: column; gap: 0.2rem; font-size: 0.78rem; color: var(--fg-muted); }
  label.inline { flex-direction: row; align-items: center; gap: 0.35rem; }

  .actions { display: flex; align-items: center; gap: 0.6rem; }

  input, select {
    inline-size: 100%;
    padding-block: 0.35rem;
    padding-inline: 0.55rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
    font-size: 0.88rem;
  }
  label.inline input, .equip input { inline-size: auto; }

  button {
    padding-block: 0.4rem;
    padding-inline: 0.9rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: var(--accent);
    color: var(--accent-fg);
    font: inherit;
    font-size: 0.86rem;
    font-weight: 600;
    cursor: pointer;
  }
  button:disabled { opacity: 0.55; cursor: default; }

  button.link {
    align-self: flex-start;
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg-muted);
    font-weight: 400;
    font-size: 0.78rem;
    text-decoration: underline;
  }
</style>
