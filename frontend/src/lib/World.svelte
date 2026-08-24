<script lang="ts">
  import { untrack } from 'svelte';
  import { CampaignService, CanonService } from '../../bindings/ipg';
  import type { CanonView, WorldComposition } from '../../bindings/ipg/models';
  import type { Campaign, WorldRule, Faction } from '../../bindings/ipg/internal/store/models';
  import RuleEditor from './RuleEditor.svelte';
  import CampaignFields from './CampaignFields.svelte';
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

  // --- the campaign itself ---------------------------------------------------------------
  //
  // Name, pitch and narrative language. The pitch leads every prompt exactly as canon does,
  // which is why it is edited here and not on the character sheet.

  let campaign = $state<Campaign | null>(null);
  let campaignSavedAt = $state(0);

  $effect(() => {
    const id = campaignId;
    void (async () => {
      try {
        campaign = await CampaignService.Campaign(id);
      } catch (e) {
        errorCode = codeOf(e);
      }
    })();
  });

  async function saveCampaign() {
    if (!campaign) return;
    busy = true;
    try {
      await CampaignService.SaveCampaign(campaign);
      campaignSavedAt = Date.now();
      errorCode = '';
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  // --- composing canon from notes ------------------------------------------------------
  //
  // Propose, then accept. Nothing here writes, and the mechanical half of a rule is ticked
  // separately from the sentence: a rider is a standing modifier on every matching roll for
  // the rest of the campaign, so it takes its own deliberate tick.

  const MAX_NOTES = 8000;

  let notes = $state('');
  let notesDirty = $state(false);
  let notesOpen = $state(false);
  let composing = $state(false);
  let composition = $state<WorldComposition | null>(null);
  /** Ticked rows, by index. Rule text starts ticked; its rider does NOT — see takeRider. */
  let takeRule = $state<Record<number, boolean>>({});
  let takeRider = $state<Record<number, boolean>>({});
  let takeFaction = $state<Record<number, boolean>>({});

  const composedRules = $derived(composition?.rules ?? []);
  const composedFactions = $derived(composition?.factions ?? []);
  const pickedRules = $derived(composedRules.filter((_, i) => takeRule[i]));
  const pickedFactions = $derived(composedFactions.filter((_, i) => takeFaction[i]));
  const selected = $derived(pickedRules.length + pickedFactions.length);
  const nothingComposed = $derived(
    composition !== null && !composition.errorCode &&
      composedRules.length === 0 && composedFactions.length === 0,
  );

  $effect(() => {
    const id = campaignId;
    void (async () => {
      try {
        const loaded = await CanonService.WorldNotes(id);
        untrack(() => {
          notes = loaded;
          notesDirty = false;
          notesOpen = !!loaded.trim();
        });
      } catch {
        // The notes are an authoring convenience; the canon below loads on its own.
      }
    })();
  });

  async function saveNotes() {
    busy = true;
    try {
      await CanonService.SaveWorldNotes(campaignId, notes);
      notesDirty = false;
      errorCode = '';
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  async function compose() {
    composing = true;
    errorCode = '';
    composition = null;
    try {
      const got = await CanonService.ComposeWorld({ campaignId, notes } as any);
      composition = got;
      // The sentences are ticked; the arithmetic is not. A rule's text is a description of
      // the world and is either right or easy to see is wrong, but a rider is a modifier on
      // every matching roll from now on — so it is opted into one at a time, having read it.
      takeRule = Object.fromEntries((got.rules ?? []).map((r, i) => [i, !r.existing]));
      takeRider = {};
      takeFaction = Object.fromEntries((got.factions ?? []).map((f, i) => [i, !f.existing]));
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      composing = false;
    }
  }

  async function acceptComposition() {
    if (!composition) return;
    const rules = composedRules
      .map((r, i) => ({ ...r, rider: takeRider[i] ? r.rider : undefined }))
      .filter((_, i) => takeRule[i]);
    const ok = await run(() =>
      CanonService.AcceptCanon({ campaignId, rules, factions: pickedFactions } as any),
    );
    if (ok) composition = null;
  }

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

  {#if campaign}
    <div class="card campaign">
      <h3>{t('world.campaign')}</h3>

      <CampaignFields fields={campaign} existing disabled={busy} />

      <div class="actions">
        <button onclick={saveCampaign} disabled={busy}>{t('world.saveCampaign')}</button>
        {#if campaignSavedAt}<span class="saved">{t('world.saved')}</span>{/if}
      </div>
    </div>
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

    <section class="group notes">
      <button
        type="button"
        class="disclose"
        aria-expanded={notesOpen}
        onclick={() => (notesOpen = !notesOpen)}
      >
        <span class="caret" class:open={notesOpen}>&#9656;</span>
        {t('lore.title')}
      </button>

      {#if notesOpen}
        <p class="hint">{t('lore.hint')}</p>
        <textarea
          bind:value={notes}
          oninput={() => (notesDirty = true)}
          placeholder={t('lore.placeholder')}
          maxlength={MAX_NOTES}
          rows="10"
          disabled={busy || composing}
        ></textarea>
        <div class="row">
          <button type="button" onclick={compose} disabled={busy || composing || !notes.trim()}>
            {composing ? t('lore.working') : t('lore.button')}
          </button>
          <button type="button" class="ghost" onclick={saveNotes} disabled={busy || composing || !notesDirty}>
            {t('lore.save')}
          </button>
          <span class="usage">{t('card.count', { n: notes.length, max: MAX_NOTES })}</span>
          <span class="hint">{t('lore.private')}</span>
        </div>
      {/if}

      {#if composition}
        {#if composition.errorCode}
          <!-- A turn in progress or an unreachable model. States, not exceptions. -->
          <p class="error">{tError(composition.errorCode)}</p>
        {:else if nothingComposed}
          <p class="hint">{t('lore.none')}</p>
        {:else}
          <div class="proposals">
            {#if composedRules.length > 0}
              <span class="label">{t('lore.rules')}</span>
              <ul class="rows">
                {#each composedRules as r, i (i)}
                  <li class:muted={r.existing}>
                    <label class="line">
                      <input type="checkbox" bind:checked={takeRule[i]} disabled={busy} />
                      <span class="badge">{t(`rule.kind.${r.kind}`)}</span>
                      <span class="text">{r.text}</span>
                      <span class="badge dim">{t('lore.weight', { n: r.weight })}</span>
                      {#if r.existing}<span class="badge dim">{t('infer.existing')}</span>{/if}
                    </label>

                    {#if r.rider}
                      <!-- Ticked separately and unticked by default. This is arithmetic that
                           applies to every matching roll for the rest of the campaign, and it
                           is spelled out in words because nobody reads consequences out of a
                           predicate at a glance. -->
                      <label class="line rider" class:global={r.global}>
                        <input type="checkbox" bind:checked={takeRider[i]} disabled={busy || !takeRule[i]} />
                        <span class="badge warn">{t('lore.mechanics')}</span>
                        <span class="text">{r.summary}</span>
                        {#if r.global}<span class="badge warn">{t('lore.everyRoll')}</span>{/if}
                      </label>
                    {:else if r.riderDropped}
                      <span class="hint sub">{t('lore.mechanicsDropped')}</span>
                    {/if}
                  </li>
                {/each}
              </ul>
            {/if}

            {#if composition.factionsErrorCode}
              <!-- The rules pass succeeded and only the second one failed. Saying which half
                   went wrong is the difference between "try again" and "the rules are fine". -->
              <span class="hint warn">{tError(composition.factionsErrorCode)}</span>
            {/if}

            {#if composedFactions.length > 0}
              <span class="label">{t('lore.factions')}</span>
              <ul class="rows">
                {#each composedFactions as f, i (i)}
                  <li class:muted={f.existing}>
                    <label class="line">
                      <input type="checkbox" bind:checked={takeFaction[i]} disabled={busy} />
                      <span class="text"><strong>{f.name}</strong> — {f.summary}</span>
                      {#if f.existing}<span class="badge dim">{t('infer.existing')}</span>{/if}
                    </label>
                    <div class="detail">
                      {#if f.ideology}<span class="hint sub">{f.ideology}</span>{/if}
                      {#if f.longTermGoal || f.shortTermGoal}
                        <span class="hint sub">
                          {[f.longTermGoal, f.shortTermGoal].filter(Boolean).join(' · ')}
                        </span>
                      {/if}
                      {#each f.tenets ?? [] as tenet (tenet)}
                        <span class="hint sub">&middot; {tenet}</span>
                      {/each}
                    </div>
                  </li>
                {/each}
              </ul>
            {/if}

            {#if (composition.dropped ?? []).length > 0}
              <details class="dropped">
                <summary class="hint">{t('lore.dropped', { n: (composition.dropped ?? []).length })}</summary>
                {#each composition.dropped ?? [] as why (why)}
                  <span class="hint sub">{why}</span>
                {/each}
              </details>
            {/if}

            <div class="row">
              <button type="button" onclick={acceptComposition} disabled={busy || selected === 0}>
                {selected > 0 ? t('lore.accept', { n: selected }) : t('infer.acceptNothing')}
              </button>
              <button type="button" class="ghost" onclick={() => (composition = null)} disabled={busy}>
                {t('infer.discard')}
              </button>
            </div>
            <span class="hint">{t('lore.editAfter')}</span>
          </div>
        {/if}
      {/if}
    </section>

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
  /* A reading-width cap on top of the global hint. */
  .hint { margin-block-start: 0.15rem; max-inline-size: 34rem; }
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
  .card.campaign { gap: 0.55rem; margin-block-start: 0.25rem; }
  .saved { font-size: 0.85rem; color: var(--ok); }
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
  .actions { display: flex; gap: 0.5rem; align-items: center; }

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

  /* --- composing canon from notes --- */

  .notes {
    padding: 0.75rem 0.9rem;
    border: 1px dashed var(--border);
    border-radius: 10px;
  }

  .disclose {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    align-self: flex-start;
    padding: 0;
    border: none;
    background: transparent;
    color: var(--fg-muted);
    font: inherit;
    font-size: 0.85rem;
    font-weight: 600;
    cursor: pointer;
  }

  .caret { display: inline-block; font-size: 0.7rem; transition: transform 120ms ease; }
  .caret.open { transform: rotate(90deg); }

  .notes textarea {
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

  .notes textarea:disabled { opacity: 0.6; }

  .proposals {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    margin-block-start: 0.6rem;
    padding: 0.75rem 0.85rem;
    border: 1px solid color-mix(in srgb, var(--accent) 35%, var(--border));
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .rows { display: flex; flex-direction: column; gap: 0.5rem; margin: 0; padding: 0; list-style: none; }
  .rows li { display: flex; flex-direction: column; gap: 0.15rem; }
  .rows li.muted { opacity: 0.55; }

  .line {
    display: flex;
    align-items: baseline;
    gap: 0.5rem;
    flex-wrap: wrap;
    cursor: pointer;
  }

  /* The mechanical half sits indented under the sentence it belongs to, and unticked: it is a
     modifier on every matching roll from here on, so it is opted into deliberately. */
  .line.rider {
    margin-inline-start: 1.4rem;
    padding-block: 0.15rem;
  }

  .line.rider.global { color: var(--bad); }

  .detail { display: flex; flex-direction: column; gap: 0.1rem; margin-inline-start: 1.4rem; }
  .hint.sub { margin: 0; font-size: 0.78rem; }
  .badge.dim { background: color-mix(in srgb, var(--fg-faint) 20%, transparent); color: var(--fg-faint); }
  .badge.warn { background: color-mix(in srgb, var(--bad) 18%, transparent); color: var(--bad); }
  .dropped summary { cursor: pointer; }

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
