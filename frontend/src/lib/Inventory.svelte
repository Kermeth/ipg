<script lang="ts">
  import { ItemService } from '../../bindings/ipg/internal/app';
  import type { InventoryView, ItemEntry } from '../../bindings/ipg/internal/app/models';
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
  // Defaults to true so adding a sword the way it was always added behaves the way it always
  // did. Unticking it is the deliberate act that says this is worn rather than carried.
  let held = $state(true);
  let notes = $state('');

  const items = $derived(view?.items ?? []);
  const granted = $derived(view?.granted ?? []);
  const kinds = $derived(view?.kinds ?? []);
  const grants = $derived(view?.grants ?? []);
  const states = $derived(view?.states ?? []);
  // Which states silence the thing they are on. Straight from the catalog, like the labels —
  // the frontend keeps no copy of that judgement.
  const suppressing = $derived(new Set(states.filter((s) => s.suppresses).map((s) => s.slug)));
  const stateLabels = $derived(new Map(states.map((s) => [s.slug, s.label])));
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
    held = true;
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
        held: needsEquipped && held,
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

  // A thing is silenced by any one of its states that the catalog says silences. The panel
  // still shows what it WOULD grant, struck through — an item that quietly grants nothing and
  // says nothing about why is the derived-tag problem all over again.
  function silenced(item: ItemEntry): boolean {
    return (item.states ?? []).some((s) => suppressing.has(s.slug));
  }

  async function setState(item: ItemEntry, slug: string, on: boolean) {
    if (!slug) return;
    errorCode = '';
    try {
      await ItemService.SetState(campaignId, item.id, slug, on);
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
    onChange?.();
  }

  async function equip(item: ItemEntry, on: boolean) {
    errorCode = '';
    try {
      await ItemService.Equip(campaignId, item.id, on);
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
    onChange?.();
  }

  async function spend(item: ItemEntry, delta: number) {
    errorCode = '';
    try {
      await ItemService.Spend(campaignId, item.id, delta);
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
    onChange?.();
  }

  async function drop(item: ItemEntry) {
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
  function counts(item: ItemEntry): boolean {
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
                <span
                  class:good={item.grantsPolarity > 0 && !silenced(item)}
                  class:bad={item.grantsPolarity < 0 && !silenced(item)}
                  class:silenced={silenced(item)}
                >
                  {item.grantsPolarity > 0 ? '+1' : '−1'} {conditionLabel(item.grantsSlug)}
                </span>
                {#if silenced(item)}
                  <span class="why">{t('items.silenced')}</span>
                {/if}
              {/if}
              {#if item.emptySlug}
                <span class="when-empty">
                  {t('items.whenEmpty', { condition: conditionLabel(item.emptySlug) })}
                </span>
              {/if}
            </p>
          {/if}
          <!-- What has happened to the thing, as opposed to what it does. A state whose slug
               the catalog marks as silencing is drawn hard; the rest are wear that shows. -->
          <p class="states">
            {#each item.states ?? [] as s (s.slug)}
              <button
                type="button"
                class="state"
                class:stops={suppressing.has(s.slug)}
                title={t('items.clearState')}
                onclick={() => setState(item, s.slug, false)}
              >
                {stateLabels.get(s.slug) ?? s.slug} ×
              </button>
            {/each}
            <select
              class="addState"
              value=""
              onchange={(e) => {
                const el = e.currentTarget as HTMLSelectElement;
                const slug = el.value;
                el.value = '';
                void setState(item, slug, true);
              }}
            >
              <option value="">{t('items.addState')}</option>
              {#each states as s (s.slug)}
                <option value={s.slug} disabled={(item.states ?? []).some((h) => h.slug === s.slug)}>
                  {s.label}{s.suppresses ? ` — ${t('items.stopsItWorking')}` : ''}
                </option>
              {/each}
            </select>
          </p>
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
        {#if needsEquipped}
          <!-- Nested, because being disarmed can only take away something the grant already
               depended on being on you. A sword answers both the same way; mail does not. -->
          <label class="inline nested">
            <input type="checkbox" bind:checked={held} />
            {t('items.held')}
          </label>
        {/if}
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
  .grant .silenced { color: var(--fg-faint); text-decoration: line-through; }
  .grant .why { color: var(--fg-faint); font-style: italic; }
  .when-empty { color: var(--fg-faint); }

  .states { margin: 0; display: flex; align-items: center; gap: 0.3rem; flex-wrap: wrap; }

  .state {
    padding: 0.05rem 0.45rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    background: none;
    color: var(--fg-faint);
    font: inherit;
    font-size: 0.72rem;
    font-weight: 400;
    cursor: pointer;
  }
  /* A state that stops the thing working reads harder than one that only shows. */
  .state.stops {
    border-color: color-mix(in srgb, var(--bad) 45%, var(--border));
    color: color-mix(in srgb, var(--bad) 85%, var(--fg-muted));
  }

  .addState {
    inline-size: auto;
    padding-block: 0.1rem;
    padding-inline: 0.3rem;
    font-size: 0.72rem;
    color: var(--fg-faint);
  }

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
  label.nested { margin-inline-start: 1.2rem; color: var(--fg-faint); }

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
