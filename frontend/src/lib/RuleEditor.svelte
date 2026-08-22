<script lang="ts">
  import { untrack } from 'svelte';
  import type { WorldRule } from '../../bindings/ipg/internal/store/models';
  import type { Rider, Tag, TagOp } from '../../bindings/ipg/internal/rules/models';
  import { Scope } from '../../bindings/ipg/internal/rules/models';
  import { t } from './i18n/index.svelte';

  let {
    rule,
    kinds,
    actionKinds,
    onSave,
    onCancel,
  }: {
    rule: WorldRule;
    kinds: string[];
    // The engine's own action-kind vocabulary. A picker rather than free text because the
    // engine matches these keys exactly: a typo here used to save, show as active, and never
    // fire once.
    actionKinds: string[];
    onSave: (r: WorldRule) => void;
    onCancel: () => void;
  } = $props();

  // A local working copy, seeded once, so cancelling leaves the stored rule untouched.
  // untrack makes the one-shot read explicit: the editor is remounted per rule, so it must
  // NOT follow later changes to the prop.
  let draft = $state<WorldRule>(untrack(() => structuredClone($state.snapshot(rule))));
  let hasRider = $state(untrack(() => rule.rider != null));

  // Comma-separated mirrors of the predicate lists, far easier to type than add/remove rows
  // for what is usually one or two words.
  let anyTagText = $state(untrack(() => (rule.rider?.when?.any_tag ?? []).join(', ')));
  let pickedKinds = $state<string[]>(untrack(() => [...(rule.rider?.when?.action_kind ?? [])]));

  function toggleKind(kind: string) {
    pickedKinds = pickedKinds.includes(kind)
      ? pickedKinds.filter((k) => k !== kind)
      : [...pickedKinds, kind];
  }

  const OWNERS = ['actor', 'target', 'scene'];
  const SCOPES = [Scope.ScopeExchange, Scope.ScopeScene, Scope.ScopeUntilHealed, Scope.ScopeCampaign];

  function splitList(s: string): string[] {
    return s.split(',').map((v) => v.trim()).filter(Boolean);
  }

  function emptyModifier(): Tag {
    return { slug: '', label: '', polarity: -1, scope: Scope.ScopeExchange, ownerId: '', createdTurn: 0 } as Tag;
  }

  function emptyOp(): TagOp {
    return { op: 'add', owner: 'actor', slug: '', label: '', polarity: -1, scope: Scope.ScopeScene } as TagOp;
  }

  function ensureRider(): Rider {
    draft.rider ??= { when: { always: false }, apply: [], on_miss: [], on_partial: [], on_full: [] } as Rider;
    return draft.rider;
  }

  function addModifier() {
    const r = ensureRider();
    r.apply = [...(r.apply ?? []), emptyModifier()];
  }

  function addConsequence(band: 'on_miss' | 'on_partial' | 'on_full') {
    const r = ensureRider();
    r[band] = [...(r[band] ?? []), emptyOp()];
  }

  function removeAt(list: unknown[] | null | undefined, i: number): any[] {
    return (list ?? []).filter((_, idx) => idx !== i);
  }

  // A rider with no conditions never fires and one with no effects does nothing; Go rejects
  // both, so warn before the round trip rather than after.
  const riderInert = $derived.by(() => {
    if (!hasRider) return false;
    const r = draft.rider;
    if (!r) return true;
    const noConditions = !r.when?.always && splitList(anyTagText).length === 0 && pickedKinds.length === 0;
    const noEffects =
      (r.apply?.length ?? 0) === 0 &&
      (r.on_miss?.length ?? 0) === 0 &&
      (r.on_partial?.length ?? 0) === 0 &&
      (r.on_full?.length ?? 0) === 0;
    return noConditions || noEffects;
  });

  function save() {
    const out = structuredClone($state.snapshot(draft)) as WorldRule;
    if (!hasRider) {
      out.rider = undefined;
    } else if (out.rider) {
      out.rider.when = {
        always: out.rider.when?.always ?? false,
        any_tag: splitList(anyTagText),
        action_kind: [...pickedKinds],
      };
      // Labels default to the tag name so a chip never renders blank.
      for (const m of out.rider.apply ?? []) m.label ||= m.slug;
      for (const band of ['on_miss', 'on_partial', 'on_full'] as const) {
        for (const op of out.rider[band] ?? []) op.label ||= op.slug;
      }
    }
    onSave(out);
  }
</script>

<form class="editor" onsubmit={(e) => { e.preventDefault(); save(); }}>
  <div class="grid">
    <label class="field">
      <span class="label">{t('rule.kind')}</span>
      <select bind:value={draft.kind}>
        {#each kinds as k (k)}
          <option value={k}>{t(`rule.kind.${k}`)}</option>
        {/each}
      </select>
    </label>

    <label class="field">
      <span class="label">{t('rule.weight')}</span>
      <select bind:value={draft.weight}>
        {#each [5, 4, 3, 2, 1] as w (w)}
          <option value={w}>{w}</option>
        {/each}
      </select>
      <span class="hint">{t('rule.weightHint')}</span>
    </label>

    <label class="check">
      <input type="checkbox" bind:checked={draft.active} />
      <span>{t('rule.active')}</span>
    </label>
  </div>

  <label class="field">
    <span class="label">{t('rule.text')}</span>
    <textarea bind:value={draft.text} rows="2" placeholder={t('rule.textPlaceholder')} required></textarea>
  </label>

  <label class="check">
    <input type="checkbox" bind:checked={hasRider} onchange={() => hasRider && ensureRider()} />
    <span>{t('rider.enable')}</span>
  </label>
  <p class="hint">{t('rider.enableHint')}</p>

  {#if hasRider && draft.rider}
    <fieldset>
      <legend>{t('rider.when')}</legend>

      <label class="check">
        <input type="checkbox" bind:checked={draft.rider.when.always} />
        <span>{t('rider.always')}</span>
      </label>

      {#if !draft.rider.when.always}
        <label class="field">
          <span class="label">{t('rider.anyTag')}</span>
          <input bind:value={anyTagText} placeholder={t('rider.anyTagHint')} />
        </label>
        <fieldset class="kinds">
          <legend class="label">{t('rider.actionKind')}</legend>
          {#each actionKinds as kind (kind)}
            <label class="check">
              <input
                type="checkbox"
                checked={pickedKinds.includes(kind)}
                onchange={() => toggleKind(kind)}
              />
              <span>{t(`actionKind.${kind}`)}</span>
            </label>
          {/each}
        </fieldset>
      {/if}
    </fieldset>

    <fieldset>
      <legend>{t('rider.apply')}</legend>
      <p class="hint">{t('rider.applyHint')}</p>

      {#each draft.rider.apply ?? [] as mod, i (i)}
        <div class="row">
          <input bind:value={mod.slug} placeholder={t('rider.tagPlaceholder')} />
          <select bind:value={mod.polarity}>
            <option value={1}>+1</option>
            <option value={-1}>−1</option>
          </select>
          <button type="button" class="ghost" onclick={() => (draft.rider!.apply = removeAt(draft.rider!.apply, i))}>
            {t('rider.remove')}
          </button>
        </div>
      {/each}
      <button type="button" class="ghost small" onclick={addModifier}>{t('rider.add')}</button>
    </fieldset>

    <fieldset>
      <legend>{t('rider.consequences')}</legend>

      {#each [['on_miss', 'rider.onMiss'], ['on_partial', 'rider.onPartial'], ['on_full', 'rider.onFull']] as [band, key] (band)}
        <div class="band">
          <span class="label">{t(key)}</span>
          {#each draft.rider[band as 'on_miss'] ?? [] as op, i (i)}
            <div class="row">
              <input bind:value={op.slug} placeholder={t('rider.tagPlaceholder')} />
              <select bind:value={op.polarity}>
                <option value={1}>+1</option>
                <option value={-1}>−1</option>
              </select>
              <select bind:value={op.owner}>
                {#each OWNERS as o (o)}
                  <option value={o}>{t(`rider.owner.${o}`)}</option>
                {/each}
              </select>
              <select bind:value={op.scope}>
                {#each SCOPES as sc (sc)}
                  <option value={sc}>{t(`scope.${sc}`)}</option>
                {/each}
              </select>
              <button type="button" class="ghost"
                      onclick={() => (draft.rider![band as 'on_miss'] = removeAt(draft.rider![band as 'on_miss'], i))}>
                {t('rider.remove')}
              </button>
            </div>
          {/each}
          <button type="button" class="ghost small"
                  onclick={() => addConsequence(band as 'on_miss')}>{t('rider.add')}</button>
        </div>
      {/each}
    </fieldset>

    {#if riderInert}
      <p class="warn">{t('rider.inertWarning')}</p>
    {/if}
  {/if}

  <div class="actions">
    <button type="submit" disabled={riderInert}>{t('rule.save')}</button>
    <button type="button" class="ghost" onclick={onCancel}>{t('rule.cancel')}</button>
  </div>
</form>

<style>
  .editor {
    display: flex;
    flex-direction: column;
    gap: 0.85rem;
    padding: 1.1rem;
    border: 1px solid var(--accent);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .grid { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 0.9rem; }
  .field { display: flex; flex-direction: column; gap: 0.35rem; min-inline-size: 8rem; }
  .label { font-size: 0.8rem; font-weight: 600; color: var(--fg-muted); }
  .hint { margin: 0; font-size: 0.78rem; color: var(--fg-faint); line-height: 1.4; }
  .warn { margin: 0; font-size: 0.82rem; color: var(--bad); }

  .check { display: inline-flex; align-items: center; gap: 0.45rem; font-size: 0.9rem; }
  .check input { inline-size: auto; }

  input, textarea, select {
    inline-size: 100%;
    padding-block: 0.45rem;
    padding-inline: 0.6rem;
    border: 1px solid var(--border);
    border-radius: 7px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
    resize: vertical;
  }

  fieldset {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    margin: 0;
    padding: 0.85rem;
    border: 1px solid var(--border);
    border-radius: 8px;
  }

  legend { padding-inline: 0.4rem; font-size: 0.8rem; font-weight: 600; color: var(--fg-muted); }

  /* Nine short labels: a wrapping row reads as a set of choices, a column reads as a form. */
  .kinds { flex-direction: row; flex-wrap: wrap; gap: 0.35rem 0.9rem; }

  .row { display: flex; gap: 0.4rem; align-items: center; }
  .row input { flex: 2; }
  .row select { flex: 1; min-inline-size: 6rem; }

  .band { display: flex; flex-direction: column; gap: 0.4rem; }

  .actions { display: flex; gap: 0.5rem; }

  button {
    padding-block: 0.45rem;
    padding-inline: 0.85rem;
    border: 1px solid transparent;
    border-radius: 7px;
    background: var(--accent);
    color: var(--accent-fg);
    font: inherit;
    font-weight: 600;
    cursor: pointer;
    white-space: nowrap;
  }

  button:disabled { opacity: 0.55; cursor: default; }
  button.ghost { background: transparent; border-color: var(--border); color: var(--fg); }
  button.small { align-self: flex-start; font-size: 0.82rem; padding-block: 0.3rem; }
</style>
