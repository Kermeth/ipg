<script lang="ts">
  import { CanonService } from '../../bindings/ipg';
  import type { CanonView } from '../../bindings/ipg/models';
  import type { WorldRule, Faction } from '../../bindings/ipg/internal/store/models';
  import RuleEditor from './RuleEditor.svelte';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  let { campaignId }: { campaignId: string } = $props();

  let view = $state<CanonView | null>(null);
  let errorCode = $state('');
  let busy = $state(false);

  // Which rule is open in the editor: an id, or 'new' for an unsaved one.
  let editing = $state('');
  let editingFaction = $state('');
  let newTenet = $state<Record<string, string>>({});

  $effect(() => {
    const id = campaignId;
    void (async () => {
      try {
        view = await CanonService.View(id);
        errorCode = '';
      } catch (e) {
        errorCode = codeOf(e);
      }
    })();
  });

  async function run(fn: () => Promise<CanonView>) {
    busy = true;
    try {
      view = await fn();
      errorCode = '';
      return true;
    } catch (e) {
      errorCode = codeOf(e);
      return false;
    } finally {
      busy = false;
    }
  }

  // A contradiction cites a rule id; show the player the rule's text, not the id.
  function ruleText(ruleId: string): string {
    return (view?.rules ?? []).find((r) => r.id === ruleId)?.text ?? ruleId;
  }

  function blankRule(): WorldRule {
    return {
      id: '', campaignId, kind: 'premise', text: '', weight: 3, active: true,
    } as WorldRule;
  }

  function blankFaction(): Faction {
    return {
      id: '', campaignId, name: '', summary: '', ideology: '',
      longTermGoal: '', shortTermGoal: '', goalStatus: 'active', nextStep: '',
      tenets: [], standing: 0, standingReason: '',
    } as Faction;
  }

  let draftRule = $state<WorldRule>(blankRule());
  let draftFaction = $state<Faction>(blankFaction());

  async function saveRule(r: WorldRule) {
    if (await run(() => CanonService.SaveRule(r))) editing = '';
  }

  async function saveFaction() {
    if (await run(() => CanonService.SaveFaction(draftFaction))) editingFaction = '';
  }

  async function addTenet(factionId: string) {
    const text = (newTenet[factionId] ?? '').trim();
    if (!text) return;
    if (await run(() => CanonService.AddTenet(campaignId, { factionId, text, weight: 3 }))) {
      newTenet = { ...newTenet, [factionId]: '' };
    }
  }
</script>

<section class="panel">
  <h2>{t('world.title')}</h2>

  {#if errorCode}
    <p class="error">{tError(errorCode)}</p>
  {/if}

  {#if view}
    <!-- The budget meter is the whole point of weighting: canon that does not fit never
         reaches the model, and the author must see that while writing. -->
    <div class="budget" class:over={view.preview.omitted > 0}>
      <div class="bar">
        <div class="fill" style="inline-size: {Math.min(100, (view.preview.tokens / Math.max(1, view.preview.budget)) * 100)}%"></div>
      </div>
      <span class="usage">
        {t('world.budget', { used: view.preview.tokens, budget: view.preview.budget })}
      </span>
      {#if view.preview.omitted > 0}
        <p class="warn">{t('world.overBudget', { n: view.preview.omitted })}</p>
      {/if}
    </div>

    <section class="group">
      <header class="head">
        <div>
          <h3>{t('world.rules')}</h3>
          <p class="hint">{t('world.rulesHint')}</p>
        </div>
        {#if editing !== 'new'}
          <button onclick={() => { draftRule = blankRule(); editing = 'new'; }}>{t('rule.new')}</button>
        {/if}
      </header>

      {#if editing === 'new'}
        <RuleEditor rule={draftRule} kinds={view.ruleKinds ?? []}
                    actionKinds={view.actionKinds ?? []}
                    onSave={saveRule} onCancel={() => (editing = '')} />
      {/if}

      {#each view.rules ?? [] as rule (rule.id)}
        {#if editing === rule.id}
          <RuleEditor {rule} kinds={view.ruleKinds ?? []}
                      actionKinds={view.actionKinds ?? []}
                      onSave={saveRule} onCancel={() => (editing = '')} />
        {:else}
          <article class="card" class:dim={!rule.active}>
            <div class="meta">
              <span class="kind">{t(`rule.kind.${rule.kind}`)}</span>
              <span class="weight">{rule.weight}</span>
              {#if rule.rider}<span class="mech" title={t('rider.enable')}>⚙</span>{/if}
              {#if !rule.active}<span class="off">{t('rule.inactive')}</span>{/if}
            </div>
            <p class="text">{rule.text}</p>
            <div class="row">
              <button class="ghost small" onclick={() => (editing = rule.id)}>{t('rule.edit')}</button>
              <button class="ghost small danger" disabled={busy}
                      onclick={() => confirm(t('rule.confirmDelete')) && run(() => CanonService.DeleteRule(campaignId, rule.id))}>
                {t('rule.delete')}
              </button>
            </div>
          </article>
        {/if}
      {/each}
    </section>

    <section class="group">
      <header class="head">
        <div>
          <h3>{t('world.factions')}</h3>
          <p class="hint">{t('world.factionsHint')}</p>
        </div>
        {#if editingFaction !== 'new'}
          <button onclick={() => { draftFaction = blankFaction(); editingFaction = 'new'; }}>
            {t('faction.new')}
          </button>
        {/if}
      </header>

      {#if editingFaction === 'new' || editingFaction}
        {#if editingFaction === 'new'}
          <form class="editor" onsubmit={(e) => { e.preventDefault(); saveFaction(); }}>
            <label class="field">
              <span class="label">{t('faction.name')}</span>
              <input bind:value={draftFaction.name} placeholder={t('faction.namePlaceholder')} required />
            </label>
            <label class="field">
              <span class="label">{t('faction.ideology')}</span>
              <textarea bind:value={draftFaction.ideology} rows="2"
                        placeholder={t('faction.ideologyPlaceholder')}></textarea>
            </label>
            <div class="grid">
              <label class="field grow">
                <span class="label">{t('faction.longTermGoal')}</span>
                <input bind:value={draftFaction.longTermGoal} />
              </label>
              <label class="field grow">
                <span class="label">{t('faction.shortTermGoal')}</span>
                <input bind:value={draftFaction.shortTermGoal} />
              </label>
              <label class="field">
                <span class="label">{t('faction.goalStatus')}</span>
                <select bind:value={draftFaction.goalStatus}>
                  {#each view.goalStatuses ?? [] as g (g)}
                    <option value={g}>{t(`goal.${g}`)}</option>
                  {/each}
                </select>
              </label>
            </div>
            <div class="actions">
              <button type="submit" disabled={busy}>{t('faction.save')}</button>
              <button type="button" class="ghost" onclick={() => (editingFaction = '')}>{t('rule.cancel')}</button>
            </div>
          </form>
        {/if}
      {/if}

      {#if (view.factions ?? []).length === 0 && editingFaction !== 'new'}
        <p class="empty">{t('faction.empty')}</p>
      {/if}

      {#each view.factions ?? [] as f (f.id)}
        <article class="card">
          <div class="meta">
            <strong>{f.name}</strong>
            <span class="badge">{t(`goal.${f.goalStatus}`)}</span>
            <span class="standing" class:pos={f.standing > 0} class:neg={f.standing < 0}>
              {f.standing > 0 ? '+' : ''}{f.standing}
            </span>
          </div>
          {#if f.ideology}<p class="text">{f.ideology}</p>{/if}
          {#if f.shortTermGoal}<p class="goal">→ {f.shortTermGoal}</p>{/if}

          <div class="tenets">
            <span class="label">{t('faction.tenets')}</span>
            {#each f.tenets ?? [] as tenet (tenet.id)}
              <div class="tenet">
                <span>{tenet.text}</span>
                <button class="x" disabled={busy}
                        onclick={() => run(() => CanonService.DeleteTenet(campaignId, tenet.id))}
                        aria-label={t('rider.remove')}>×</button>
              </div>
            {/each}
            <div class="row">
              <input value={newTenet[f.id] ?? ''}
                     oninput={(e) => (newTenet = { ...newTenet, [f.id]: e.currentTarget.value })}
                     placeholder={t('faction.tenetPlaceholder')} />
              <button class="ghost small" disabled={busy} onclick={() => addTenet(f.id)}>
                {t('faction.addTenet')}
              </button>
            </div>
          </div>

          <div class="row standing-row">
            <span class="label">{t('faction.standing')}</span>
            <select value={f.standing} disabled={busy}
                    onchange={(e) => run(() => CanonService.SetStanding({
                      campaignId, factionId: f.id,
                      value: Number(e.currentTarget.value), reason: f.standingReason,
                    }))}>
              {#each [3, 2, 1, 0, -1, -2, -3] as v (v)}
                <option value={v}>{v > 0 ? `+${v}` : v}</option>
              {/each}
            </select>
            <button class="ghost small danger" disabled={busy}
                    onclick={() => confirm(t('faction.confirmDelete')) && run(() => CanonService.DeleteFaction(campaignId, f.id))}>
              {t('faction.delete')}
            </button>
          </div>
          <p class="hint">{t('faction.standingHint')}</p>
        </article>
      {/each}
    </section>

    {#if (view.contradictions ?? []).length > 0}
      <!-- Suggestions, never actions. A checker that cites canon will sometimes flag a
           legitimate development, so the player decides what to do about it. -->
      <section class="group">
        <h3>{t('world.contradictions')}</h3>
        <p class="hint">{t('world.contradictionsHint')}</p>
        {#each view.contradictions ?? [] as con (con.id)}
          <article class="card flagged">
            <p class="text">{con.detail}</p>
            <div class="meta">
              <span class="kind">{t('world.contradictionRule')}</span>
              <span class="rule-ref">{ruleText(con.ruleId)}</span>
            </div>
            <div class="row">
              <button class="ghost small" disabled={busy}
                      onclick={() => run(() => CanonService.DismissContradiction(campaignId, con.id))}>
                {t('world.dismiss')}
              </button>
            </div>
          </article>
        {/each}
      </section>
    {/if}

    <section class="group">
      <h3>{t('world.story')}</h3>
      <p class="hint">{t('world.storyHint')}</p>
      {#if (view.summaries ?? []).length === 0}
        <p class="empty">{t('world.noStory')}</p>
      {:else}
        <ol class="story">
          {#each view.summaries ?? [] as sum (sum.id)}
            <li>{sum.text}</li>
          {/each}
        </ol>
      {/if}
    </section>

    <section class="group">
      <h3>{t('world.preview')}</h3>
      {#if view.preview.text}
        <pre class="preview">{view.preview.text}</pre>
      {:else}
        <p class="empty">{t('world.empty')}</p>
      {/if}
    </section>
  {/if}
</section>

<style>
  .panel { display: flex; flex-direction: column; gap: 1.5rem; max-inline-size: 52rem; }

  h2 { margin: 0; font-size: 1.25rem; font-weight: 600; }
  h3 { margin: 0; font-size: 1rem; font-weight: 600; }

  .group { display: flex; flex-direction: column; gap: 0.7rem; }
  .head { display: flex; align-items: flex-start; justify-content: space-between; gap: 1rem; }
  .hint { margin: 0.15rem 0 0; font-size: 0.8rem; color: var(--fg-faint); line-height: 1.45; max-inline-size: 34rem; }
  .empty { margin: 0; color: var(--fg-muted); font-size: 0.9rem; }
  .error { margin: 0; color: var(--bad); font-size: 0.9rem; }
  .warn { margin: 0.3rem 0 0; color: var(--bad); font-size: 0.82rem; }

  .budget { display: flex; flex-direction: column; gap: 0.35rem; }
  .bar { block-size: 5px; border-radius: 3px; background: var(--bg-input); overflow: hidden; }
  .fill { block-size: 100%; background: var(--accent); transition: inline-size 150ms ease; }
  .budget.over .fill { background: var(--bad); }
  .usage { font-size: 0.78rem; color: var(--fg-faint); font-variant-numeric: tabular-nums; }

  .card {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    padding: 0.85rem 1rem;
    border: 1px solid var(--border);
    border-radius: 9px;
    background: var(--bg-raised);
  }

  .card.dim { opacity: 0.55; }
  .card.flagged { border-color: color-mix(in srgb, var(--bad) 40%, var(--border)); }
  .rule-ref { color: var(--fg-muted); font-style: italic; }

  .story {
    margin: 0;
    padding-inline-start: 1.1rem;
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    font-size: 0.9rem;
    line-height: 1.55;
    color: var(--fg-muted);
  }

  .meta { display: flex; align-items: center; gap: 0.5rem; font-size: 0.8rem; }
  .kind, .badge, .off {
    padding-block: 0.1rem; padding-inline: 0.4rem;
    border: 1px solid var(--border); border-radius: 5px; color: var(--fg-muted);
  }
  .weight { color: var(--fg-faint); font-variant-numeric: tabular-nums; }
  .mech { color: var(--accent); }
  .standing { margin-inline-start: auto; font-variant-numeric: tabular-nums; font-weight: 700; }
  .standing.pos { color: var(--ok); }
  .standing.neg { color: var(--bad); }

  .text { margin: 0; font-size: 0.92rem; line-height: 1.5; }
  .goal { margin: 0; font-size: 0.85rem; color: var(--fg-muted); }

  .tenets { display: flex; flex-direction: column; gap: 0.35rem; }
  .tenet {
    display: flex; align-items: center; justify-content: space-between; gap: 0.5rem;
    padding-block: 0.25rem; padding-inline: 0.5rem;
    border-inline-start: 2px solid var(--border);
    font-size: 0.88rem;
  }

  .label { font-size: 0.8rem; font-weight: 600; color: var(--fg-muted); }
  .field { display: flex; flex-direction: column; gap: 0.35rem; }
  .field.grow { flex: 1; min-inline-size: 10rem; }
  .grid { display: flex; flex-wrap: wrap; gap: 0.7rem; align-items: flex-end; }

  .editor {
    display: flex; flex-direction: column; gap: 0.8rem;
    padding: 1.1rem; border: 1px solid var(--accent); border-radius: 10px;
    background: var(--bg-raised);
  }

  input, textarea, select {
    inline-size: 100%;
    padding-block: 0.45rem; padding-inline: 0.6rem;
    border: 1px solid var(--border); border-radius: 7px;
    background: var(--bg-input); color: var(--fg); font: inherit; resize: vertical;
  }

  .row { display: flex; gap: 0.4rem; align-items: center; }
  .row input { flex: 1; }
  .standing-row select { inline-size: auto; }
  .actions { display: flex; gap: 0.5rem; }

  button {
    padding-block: 0.45rem; padding-inline: 0.85rem;
    border: 1px solid transparent; border-radius: 7px;
    background: var(--accent); color: var(--accent-fg);
    font: inherit; font-weight: 600; cursor: pointer; white-space: nowrap;
  }

  button:disabled { opacity: 0.55; cursor: default; }
  button.ghost { background: transparent; border-color: var(--border); color: var(--fg); }
  button.small { font-size: 0.82rem; padding-block: 0.3rem; }
  button.danger:hover:not(:disabled) { border-color: var(--bad); color: var(--bad); }

  .x {
    padding: 0; inline-size: 1.1rem; block-size: 1.1rem; line-height: 1;
    border-radius: 50%; background: transparent; color: var(--fg-faint); font-size: 1rem;
  }
  .x:hover:not(:disabled) { color: var(--bad); }

  .preview {
    margin: 0;
    padding: 0.9rem 1rem;
    border: 1px solid var(--border);
    border-radius: 9px;
    background: var(--bg-input);
    color: var(--fg-muted);
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 0.82rem;
    line-height: 1.6;
    white-space: pre-wrap;
    overflow-x: auto;
  }
</style>
