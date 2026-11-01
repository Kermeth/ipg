<script lang="ts">
  import { untrack } from 'svelte';
  import { CampaignService, CanonService } from '../../bindings/ipg/internal/app';
  import type { CanonView, WorldComposition } from '../../bindings/ipg/internal/app/models';
  import type { Campaign, WorldRule } from '../../bindings/ipg/internal/store/models';
  import RuleEditor from './RuleEditor.svelte';
  import CampaignFields from './CampaignFields.svelte';
  import Threats from './Threats.svelte';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  let { campaignId }: { campaignId: string } = $props();

  let view = $state<CanonView | null>(null);
  let errorCode = $state('');
  let busy = $state(false);

  // Which rule is open in the editor: an id, or 'new' for an unsaved one.
  let editing = $state('');

  $effect(() => {
    const id = campaignId;
    void (async () => {
      try {
        view = await CanonService.View(id);
        seedArc();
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
  let takeObjective = $state<Record<number, boolean>>({});
  let takeArc = $state(false);
  // The arc editor's drafts. Keyed by stage id and seeded from the view on load, so an
  // untouched field shows what is stored and a touched one shows what the author typed.
  let arcTitle = $state('');
  let arcPremise = $state('');
  let stageIntent = $state<Record<string, string>>({});
  let stageEnds = $state<Record<string, string>>({});

  const composedRules = $derived(composition?.rules ?? []);
  const composedFactions = $derived(composition?.factions ?? []);
  const composedObjectives = $derived(composition?.objectives ?? []);
  const pickedRules = $derived(composedRules.filter((_, i) => takeRule[i]));
  const pickedFactions = $derived(composedFactions.filter((_, i) => takeFaction[i]));
  const pickedObjectives = $derived(composedObjectives.filter((_, i) => takeObjective[i]));
  // The spine is one thing rather than a list, so it is one checkbox. It defaults to UNTICKED
  // when the campaign already has one, because accepting REPLACES rather than adds — the same
  // care a rider gets, and for a bigger reason: a rider is one modifier and this is the shape
  // of the whole campaign.
  const composedArc = $derived(composition?.arc ?? null);
  const hasComposedArc = $derived((composedArc?.stages ?? []).length > 0);
  const selected = $derived(
    pickedRules.length + pickedFactions.length + pickedObjectives.length + (takeArc ? 1 : 0),
  );
  const nothingComposed = $derived(
    composition !== null && !composition.errorCode &&
      composedRules.length === 0 && composedFactions.length === 0 &&
      composedObjectives.length === 0 && !hasComposedArc,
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
      takeObjective = Object.fromEntries(
        (got.objectives ?? []).map((o, i) => [i, !o.existing]),
      );
      takeArc = (got.arc?.stages ?? []).length > 0 && !got.arc?.existing;
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      composing = false;
    }
  }

  // The arc's own two fields are bound directly rather than kept as a per-field draft map, so
  // they have to be seeded whenever the view is replaced — after a load, and after every write,
  // since run() swaps the whole view out.
  function seedArc() {
    arcTitle = view?.arc?.title ?? '';
    arcPremise = view?.arc?.premise ?? '';
  }

  async function saveArc() {
    if (!view?.arc?.id) return;
    await run(() => CanonService.SaveArc(campaignId, view!.arc.id, arcTitle, arcPremise));
  }

  async function saveStage(stageId: string) {
    const stage = (view?.arc?.stages ?? []).find((st) => st.id === stageId);
    if (!stage) return;
    await run(() =>
      CanonService.SaveArcStage(
        campaignId, stageId,
        stageIntent[stageId] ?? stage.intent,
        stageEnds[stageId] ?? stage.endsWhen,
      ),
    );
    delete stageIntent[stageId];
    delete stageEnds[stageId];
  }

  async function advanceStage(stageId: string) {
    if (!confirm(t('world.arcConfirm'))) return;
    await run(() => CanonService.AdvanceStage(campaignId, stageId));
  }

  async function acceptComposition() {
    if (!composition) return;
    const rules = composedRules
      .map((r, i) => ({ ...r, rider: takeRider[i] ? r.rider : undefined }))
      .filter((_, i) => takeRule[i]);
    const ok = await run(() =>
      CanonService.AcceptCanon({
        campaignId, rules, factions: pickedFactions, objectives: pickedObjectives,
        // An unticked arc goes as the zero value, which the backend skips — that is what makes
        // "take the rules but not the shape" possible.
        arc: takeArc && composedArc ? composedArc : undefined,
      } as any),
    );
    if (ok) composition = null;
  }

  async function run(fn: () => Promise<CanonView>) {
    busy = true;
    try {
      view = await fn();
      seedArc();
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

  let draftRule = $state<WorldRule>(blankRule());

  async function saveRule(r: WorldRule) {
    if (await run(() => CanonService.SaveRule(r))) editing = '';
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
            {#if hasComposedArc && composedArc}
              <!-- The spine, FIRST: it is the shape everything under it hangs off, and it is
                   the one row here that REPLACES rather than adds — so it defaults to unticked
                   for a campaign that already has one, and says so. -->
              <span class="label">{t('lore.arc')}</span>
              <ul class="rows">
                <li class:muted={composedArc.existing}>
                  <label class="line">
                    <input type="checkbox" bind:checked={takeArc} disabled={busy} />
                    <span class="text">{composedArc.title}</span>
                    {#if composedArc.existing}
                      <span class="badge dim">{t('lore.arcReplaces')}</span>
                    {/if}
                  </label>
                  {#if composedArc.premise}
                    <p class="premise">{composedArc.premise}</p>
                  {/if}
                  <ol class="stages">
                    {#each composedArc.stages ?? [] as stage, i (i)}
                      <li>
                        <span class="text">{stage.intent}</span>
                        {#if stage.endsWhen}
                          <span class="hint">{t('lore.stageEnds', { what: stage.endsWhen })}</span>
                        {/if}
                      </li>
                    {/each}
                  </ol>
                </li>
              </ul>
            {/if}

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

            {#if composition.objectivesErrorCode}
              <!-- Same reasoning as the factions code above: an earlier pass succeeded and only
                   this one failed, and saying which is the difference between "try again" and
                   "the world is fine, there is just nothing to do in it yet". -->
              <span class="hint warn">{tError(composition.objectivesErrorCode)}</span>
            {/if}

            {#if composedObjectives.length > 0}
              <span class="label">{t('lore.objectives')}</span>
              <span class="hint">{t('lore.objectivesHint')}</span>
              <ul class="rows">
                {#each composedObjectives as o, i (i)}
                  <li class:muted={o.existing}>
                    <label class="line">
                      <input type="checkbox" bind:checked={takeObjective[i]} disabled={busy} />
                      <span class="text"><strong>{o.title}</strong></span>
                      {#if o.existing}<span class="badge dim">{t('infer.existing')}</span>{/if}
                    </label>
                    <div class="detail">
                      {#if o.detail}<span class="hint sub">{o.detail}</span>{/if}
                      {#if o.nextStep}
                        <span class="hint sub">{t('lore.objectiveNext', { step: o.nextStep })}</span>
                      {/if}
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

    <!-- The campaign's spine, beside the canon it belongs with: authored, never decaying,
         never summarised away. The WHOLE of it is here — premise and every stage — unlike the
         planner and the chronicler, which are shown only the stretch the campaign is in. This
         is the one screen where knowing what comes next is the point. -->
    {#if view.arc?.id}
      <section class="group">
        <header class="head">
          <div>
            <h3>{t('world.arc')}</h3>
            <p class="hint">{t('world.arcHint')}</p>
          </div>
        </header>

        <label class="field">
          <span>{t('world.arcTitle')}</span>
          <input bind:value={arcTitle} disabled={busy} />
        </label>
        <label class="field">
          <span>{t('world.arcPremise')}</span>
          <textarea rows="3" bind:value={arcPremise} disabled={busy}></textarea>
        </label>
        <div class="actions">
          <button onclick={saveArc} disabled={busy}>{t('common.save')}</button>
        </div>

        <ol class="arcstages">
          {#each view.arc.stages ?? [] as stage (stage.id)}
            {@const current = stage.id === view.arc.currentStageId}
            <li class:current class:spent={stage.status === 'achieved'}>
              <div class="stagehead">
                {#if current}<span class="badge">{t('world.arcHere')}</span>{/if}
                {#if stage.status === 'achieved'}
                  <span class="badge dim">{t('world.arcPast')}</span>
                {/if}
              </div>
              <input
                value={stageIntent[stage.id] ?? stage.intent}
                oninput={(e) => (stageIntent[stage.id] = (e.currentTarget as HTMLInputElement).value)}
                disabled={busy}
                aria-label={t('world.arcStage')}
              />
              <input
                class="ends"
                value={stageEnds[stage.id] ?? stage.endsWhen}
                oninput={(e) => (stageEnds[stage.id] = (e.currentTarget as HTMLInputElement).value)}
                disabled={busy}
                placeholder={t('world.arcEnds')}
              />
              <div class="actions">
                <button class="ghost" onclick={() => saveStage(stage.id)} disabled={busy}>
                  {t('common.save')}
                </button>
                {#if current}
                  <!-- The player's own copy of what a stage proposal does. The chronicler is
                       biased hard toward "not yet" on purpose, so a spine that could only move
                       when a model noticed would stall. -->
                  <button class="ghost" onclick={() => advanceStage(stage.id)} disabled={busy}>
                    {t('world.arcAdvance')}
                  </button>
                {/if}
              </div>
            </li>
          {/each}
        </ol>
      </section>
    {/if}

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

    <!-- Threats are authored here because this is where the world is authored, even though
         they are not canon: canon never decays and a threat's clock advances every scene. -->
    <Threats {campaignId} />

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
  .text { margin: 0; font-size: 0.92rem; line-height: 1.5; }

  input, textarea {
    inline-size: 100%;
    padding-block: 0.45rem; padding-inline: 0.6rem;
    border: 1px solid var(--border); border-radius: 7px;
    background: var(--bg-input); color: var(--fg); font: inherit; resize: vertical;
  }

  .row { display: flex; gap: 0.4rem; align-items: center; }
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
  .premise {
    margin: 0.25rem 0 0 1.6rem;
    font-size: 0.82rem;
    line-height: 1.45;
    color: var(--fg-muted);
  }

  .stages {
    margin: 0.35rem 0 0 1.6rem;
    padding-inline-start: 1.1rem;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: 0.82rem;
  }

  .stages li { color: var(--fg-muted); }
  .stages .hint { display: block; font-size: 0.74rem; }
  .arcstages {
    margin: 0.6rem 0 0;
    padding-inline-start: 1.2rem;
    display: flex;
    flex-direction: column;
    gap: 0.7rem;
  }

  .arcstages li {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }

  .arcstages li.spent { opacity: 0.6; }
  .arcstages li.current input { border-color: color-mix(in srgb, var(--accent) 50%, var(--border)); }

  .stagehead {
    display: flex;
    gap: 0.4rem;
    align-items: baseline;
  }

  .arcstages .ends { font-size: 0.82rem; }
</style>
