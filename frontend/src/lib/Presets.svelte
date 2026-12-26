<script lang="ts">
  import { ask } from './asking.svelte';
  import { untrack } from 'svelte';
  import { PresetService, SettingsService } from '../../bindings/ipg/internal/app';
  import type { PresetSummary, PresetView } from '../../bindings/ipg/internal/app/models';
  import type { Preset, Prompt, Warning } from '../../bindings/ipg/internal/preset/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import { estimateTokens } from './tokens';
  import { markUnsaved } from './unsaved.svelte';

  let list = $state<PresetSummary[]>([]);
  let current = $state<PresetView | null>(null);
  let draft = $state<Preset | null>(null);
  let saved = $state('');
  let open = $state<Record<string, boolean>>({});
  let warnings = $state<Warning[]>([]);
  let errorCode = $state('');
  let busy = $state(false);
  // null until the server has answered; 0 when it does not say.
  let serverContext = $state<number | null>(null);
  let fileInput: HTMLInputElement | undefined = $state();

  const dirty = $derived(draft !== null && JSON.stringify(draft) !== saved);
  $effect(() => {
    markUnsaved(dirty);
    return () => markUnsaved(false);
  });

  $effect(() => {
    untrack(() => void load());
  });

  async function load(id = '') {
    errorCode = '';
    try {
      list = (await PresetService.List()) ?? [];
      const pick = id || list.find((p) => p.active)?.id || list[0]?.id;
      if (pick) await select(pick, true);
      const st = await SettingsService.CheckConnection();
      serverContext = st.server.maxContext ?? 0;
    } catch (e) {
      errorCode = codeOf(e);
      serverContext ??= 0;
    }
  }

  async function select(id: string, force = false) {
    if (!force && dirty && !(await ask(t('nav.discard'), { ok: t('confirm.discard'), danger: true }))) return;
    const v = await PresetService.Get(id);
    show(v);
  }

  function show(v: PresetView) {
    current = v;
    draft = structuredClone(v.preset);
    saved = JSON.stringify(v.preset);
  }

  /** Runs a call that returns a view, refreshing the list after. */
  async function act(call: () => Promise<PresetView | void>) {
    busy = true;
    errorCode = '';
    try {
      const v = await call();
      list = (await PresetService.List()) ?? [];
      if (v) show(v);
      else await load();
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  const save = () => act(() => PresetService.Save(current!.id, draft!));
  const activate = () =>
    act(async () => {
      await PresetService.SetActive(current!.id);
      return PresetService.Get(current!.id);
    });
  const duplicate = () => act(() => PresetService.Duplicate(current!.id));
  const fresh = () => act(() => PresetService.NewFromBuiltin());
  const reset = async () => {
    if (await ask(t('preset.confirmReset'))) act(() => PresetService.ResetToBuiltin(current!.id));
  };
  const remove = async () => {
    if (await ask(t('preset.confirmDelete', { name: current!.name }), { ok: t('confirm.delete'), danger: true }))
      act(async () => {
        await PresetService.Delete(current!.id);
      });
  };

  async function importFile(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    busy = true;
    errorCode = '';
    try {
      const res = await PresetService.Import(await file.text(), file.name);
      warnings = res.warnings ?? [];
      list = (await PresetService.List()) ?? [];
      show(res.view);
    } catch (err) {
      errorCode = codeOf(err);
    } finally {
      busy = false;
    }
  }

  // ---- structure -------------------------------------------------------------------------

  type Row = { kind: 'block'; index: number } | { kind: 'group'; group: string; indexes: number[] };
  type Section = { name: string; rows: Row[] };

  /** Sections in first-appearance order; a pick-one group is one row at its first member. */
  const sections = $derived.by<Section[]>(() => {
    if (!draft) return [];
    const out: Section[] = [];
    const bySection = new Map<string, Section>();
    const groupRow = new Map<string, Row & { kind: 'group' }>();
    draft.prompts!.forEach((p, index) => {
      const name = p.section || t('preset.other');
      let sec = bySection.get(name);
      if (!sec) {
        sec = { name, rows: [] };
        bySection.set(name, sec);
        out.push(sec);
      }
      if (p.group) {
        const key = name + '\u0000' + p.group;
        const g = groupRow.get(key);
        if (g) g.indexes.push(index);
        else {
          const row = { kind: 'group' as const, group: p.group, indexes: [index] };
          groupRow.set(key, row);
          sec.rows.push(row);
        }
      } else {
        sec.rows.push({ kind: 'block', index });
      }
    });
    return out;
  });

  function cost(p: Prompt): number {
    return p.marker ? 0 : estimateTokens(p.content ?? '');
  }

  const instructionTokens = $derived(
    (draft?.prompts ?? []).filter((p) => p.enabled && !p.marker).reduce((n, p) => n + cost(p) + 4, 0),
  );
  // 8192 is what Go assumes when neither says (preset.DefaultContext); 0 is not known yet.
  const contextSize = $derived(draft?.samplers.contextSize || (serverContext === null ? 0 : serverContext || 8192));
  const replyTokens = $derived(draft?.samplers.maxTokens || 400);
  const share = $derived(contextSize ? Math.min(100, Math.round((instructionTokens / contextSize) * 100)) : 0);

  function pickOne(indexes: number[], chosen: number) {
    for (const i of indexes) draft!.prompts![i].enabled = i === chosen;
  }

  function move(index: number, by: number) {
    const ps = draft!.prompts!;
    const to = index + by;
    if (to < 0 || to >= ps.length) return;
    [ps[index], ps[to]] = [ps[to], ps[index]];
  }

  function num(v: string): number | null {
    if (v.trim() === '') return null;
    const n = Number(v);
    return Number.isFinite(n) ? n : null;
  }
</script>

<div class="presets">
  <div class="bar">
    <select class="input picker" value={current?.id ?? ''} onchange={(e) => select((e.currentTarget as HTMLSelectElement).value)}>
      {#each list as p (p.id)}
        <option value={p.id}>{p.name}{p.active ? ` · ${t('preset.inUse')}` : ''}</option>
      {/each}
    </select>
    {#if current && !current.active}
      <button class="btn small" onclick={activate} disabled={busy || dirty}>{t('preset.use')}</button>
    {/if}
    <button class="btn small ghost" onclick={fresh} disabled={busy}>{t('preset.new')}</button>
    <button class="btn small ghost" onclick={duplicate} disabled={busy || !current}>{t('preset.duplicate')}</button>
    <button class="btn small ghost" onclick={() => fileInput?.click()} disabled={busy}>{t('preset.import')}</button>
    <input bind:this={fileInput} type="file" accept=".json,application/json" hidden onchange={importFile} />
    <button class="btn small ghost" onclick={reset} disabled={busy || !current}>{t('preset.reset')}</button>
    <button class="btn small danger" onclick={remove} disabled={busy || list.length < 2}>{t('preset.delete')}</button>
  </div>

  {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
  {#if warnings.length}
    <div class="warnings">
      {#each warnings as w (w.code)}
        <p>{t('presetWarn.' + w.code, { detail: w.detail })}</p>
      {/each}
      <button class="icon-btn" onclick={() => (warnings = [])}>×</button>
    </div>
  {/if}
  {#if current?.outdated}
    <p class="hint">
      {t('preset.outdated')}
      <button class="btn small ghost" disabled={busy} onclick={() => act(() => PresetService.AddBuiltinBlocks(current!.id))}>
        {t('preset.addBuiltin')}
      </button>
    </p>
  {/if}

  {#if draft}
    <div class="editor">
      <div class="meter">
        <div class="meter-text">
          <strong>{contextSize ? t('preset.meter', { n: instructionTokens, ctx: contextSize }) : t('preset.meterWaiting', { n: instructionTokens })}</strong>
          <span class="hint">{t('preset.meterHint', { reply: replyTokens })}</span>
        </div>
        <div class="track"><div class="fill" class:warn={share > 25} style={`inline-size: ${share}%`}></div></div>
      </div>

      <label class="field">
        <span class="label">{t('preset.name')}</span>
        <input class="input" bind:value={draft.name} />
      </label>

      {#each sections as sec (sec.name)}
        <section class="sec">
          <h3>{sec.name}</h3>
          {#each sec.rows as row, ri (ri)}
            {#if row.kind === 'group'}
              <div class="group">
                {#each row.indexes as i (draft.prompts![i].identifier)}
                  {@const p = draft.prompts![i]}
                  <div class="row">
                    <label class="ctl">
                      <input type="radio" name={sec.name + row.group} checked={p.enabled} onchange={() => pickOne(row.indexes, i)} />
                      <span class="name">{p.name}</span>
                    </label>
                    <span class="hint inline">{p.hint}</span>
                    <span class="cost">{cost(p)}</span>
                    <button class="icon-btn" onclick={() => (open[p.identifier] = !open[p.identifier])}>{open[p.identifier] ? '▾' : '▸'}</button>
                  </div>
                  {#if open[p.identifier]}{@render editBlock(i)}{/if}
                {/each}
              </div>
            {:else}
              {@const p = draft.prompts![row.index]}
              <div class="row" class:marker={p.marker}>
                <label class="ctl">
                  <input type="checkbox" bind:checked={draft.prompts![row.index].enabled}
                    disabled={p.identifier === 'chatHistory'} />
                  <span class="name">{p.name}</span>
                </label>
                <span class="hint inline">{p.marker ? t('preset.markerHint') : p.hint}</span>
                <span class="cost">{p.marker ? '' : cost(p)}</span>
                <button class="icon-btn" onclick={() => (open[p.identifier] = !open[p.identifier])}>{open[p.identifier] ? '▾' : '▸'}</button>
              </div>
              {#if open[p.identifier]}{@render editBlock(row.index)}{/if}
            {/if}
          {/each}
        </section>
      {/each}

      <section class="sec">
        <h3>{t('preset.samplers')}</h3>
        <div class="grid">
          <label class="field"><span class="label">{t('preset.temperature')}</span>
            <input class="input" type="number" step="0.05" min="0" max="3" value={draft.samplers.temperature ?? ''}
              oninput={(e) => (draft!.samplers.temperature = num((e.currentTarget as HTMLInputElement).value))} /></label>
          <label class="field"><span class="label">Min P</span>
            <input class="input" type="number" step="0.01" min="0" max="1" value={draft.samplers.minP ?? ''}
              oninput={(e) => (draft!.samplers.minP = num((e.currentTarget as HTMLInputElement).value))} /></label>
          <label class="field"><span class="label">Top P</span>
            <input class="input" type="number" step="0.01" min="0" max="1" value={draft.samplers.topP ?? ''}
              oninput={(e) => (draft!.samplers.topP = num((e.currentTarget as HTMLInputElement).value))} /></label>
          <label class="field"><span class="label">Top K</span>
            <input class="input" type="number" step="1" min="0" value={draft.samplers.topK ?? ''}
              oninput={(e) => (draft!.samplers.topK = num((e.currentTarget as HTMLInputElement).value))} /></label>
          <label class="field"><span class="label">{t('preset.repPen')}</span>
            <input class="input" type="number" step="0.01" min="0" value={draft.samplers.repetitionPenalty ?? ''}
              oninput={(e) => (draft!.samplers.repetitionPenalty = num((e.currentTarget as HTMLInputElement).value))} /></label>
          <label class="field"><span class="label">{t('preset.maxTokens')}</span>
            <input class="input" type="number" step="50" min="0" bind:value={draft.samplers.maxTokens} /></label>
          <label class="field"><span class="label">{t('preset.contextSize')}</span>
            <input class="input" type="number" step="1024" min="0" bind:value={draft.samplers.contextSize} />
            <span class="hint">{t('preset.contextHint', { n: serverContext || '?' })}</span></label>
        </div>
        <p class="hint">{t('preset.samplersHint')}</p>
      </section>

      <section class="sec">
        <h3>{t('preset.sidePrompts')}</h3>
        <label class="field"><span class="label">{t('preset.continueNudge')}</span>
          <textarea class="input" rows="2" bind:value={draft.continueNudge}></textarea></label>
        <label class="check"><input type="checkbox" bind:checked={draft.continuePrefill} /> {t('preset.continuePrefill')}</label>
        <label class="field"><span class="label">{t('preset.impersonation')}</span>
          <textarea class="input" rows="3" bind:value={draft.impersonationPrompt}></textarea></label>
      </section>

      <div class="actions">
        <button class="btn" onclick={save} disabled={busy || !dirty || !draft.name.trim()}>{t('preset.save')}</button>
        {#if dirty}<button class="btn ghost" onclick={() => current && show(current)}>{t('preset.revert')}</button>{/if}
      </div>
    </div>
  {/if}
</div>

{#snippet editBlock(i: number)}
  {@const p = draft!.prompts![i]}
  <div class="block-edit">
    {#if !p.marker}
      <textarea class="input mono" rows="5" bind:value={draft!.prompts![i].content}></textarea>
    {/if}
    <div class="block-meta">
      <label>{t('preset.role')}
        <select class="input slim" bind:value={draft!.prompts![i].role}>
          <option value="system">system</option><option value="user">user</option><option value="assistant">assistant</option>
        </select>
      </label>
      <label>{t('preset.position')}
        <select class="input slim" bind:value={draft!.prompts![i].position}>
          <option value={0}>{t('preset.inOrder')}</option><option value={1}>{t('preset.inChat')}</option>
        </select>
      </label>
      {#if p.position === 1}
        <label>{t('preset.depth')}
          <input class="input slim" type="number" min="0" max="50" bind:value={draft!.prompts![i].depth} />
        </label>
      {/if}
      <span class="spacer"></span>
      <button class="icon-btn" onclick={() => move(i, -1)} title={t('preset.moveUp')}>↑</button>
      <button class="icon-btn" onclick={() => move(i, 1)} title={t('preset.moveDown')}>↓</button>
    </div>
  </div>
{/snippet}

<style>
  .presets {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 0.8rem;
    min-block-size: 0;
    overflow-y: auto;
  }

  .bar {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
    align-items: center;
  }

  .picker {
    inline-size: auto;
    min-inline-size: 16rem;
  }

  .warnings {
    position: relative;
    padding: 0.6rem 2rem 0.6rem 0.9rem;
    border: 1px solid color-mix(in srgb, var(--bad) 40%, var(--border));
    border-radius: 8px;
    font-size: 0.88rem;
  }

  .warnings p {
    margin: 0.15rem 0;
  }

  .warnings .icon-btn {
    position: absolute;
    inset-block-start: 0.3rem;
    inset-inline-end: 0.3rem;
  }

  .editor {
    display: flex;
    flex-direction: column;
    gap: 1rem;
    max-inline-size: 52rem;
  }

  .meter {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    padding: 0.7rem 0.9rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .meter-text {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 0.75rem;
    font-size: 0.9rem;
  }

  .track {
    block-size: 6px;
    border-radius: 3px;
    background: var(--bg-input);
    overflow: hidden;
  }

  .fill {
    block-size: 100%;
    background: var(--accent);
  }

  .fill.warn {
    background: var(--bad);
  }

  .sec {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
  }

  .sec h3 {
    margin: 0.4rem 0 0.2rem;
    font-size: 0.78rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--fg-faint);
  }

  .group {
    display: flex;
    flex-direction: column;
    padding-inline-start: 0.6rem;
    border-inline-start: 2px solid var(--border);
    margin-block: 0.15rem;
  }

  .row {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    padding-block: 0.2rem;
    min-block-size: 1.9rem;
  }

  .row.marker .name {
    color: var(--fg-muted);
  }

  .ctl {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    min-inline-size: 13rem;
    cursor: pointer;
  }

  .name {
    font-size: 0.92rem;
  }

  .inline {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .cost {
    min-inline-size: 2.5rem;
    text-align: end;
    font-size: 0.8rem;
    color: var(--fg-faint);
    font-variant-numeric: tabular-nums;
  }

  .block-edit {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    margin: 0.2rem 0 0.6rem 1.6rem;
  }

  .block-meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.75rem;
    font-size: 0.85rem;
    color: var(--fg-muted);
  }

  .block-meta label {
    display: flex;
    align-items: center;
    gap: 0.35rem;
  }

  .slim {
    inline-size: auto;
    padding-block: 0.2rem;
  }

  .spacer {
    flex: 1;
  }

  .mono {
    font-family: ui-monospace, 'Cascadia Mono', Consolas, monospace;
    font-size: 0.85rem;
  }

  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(10rem, 1fr));
    gap: 0.75rem;
  }

  .check {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 0.9rem;
  }

  .actions {
    display: flex;
    gap: 0.5rem;
    position: sticky;
    inset-block-end: 0;
    padding-block: 0.6rem;
    background: var(--bg);
  }
</style>
