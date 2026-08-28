<script lang="ts">
  import { CanonService } from '../../bindings/ipg/internal/app';
  import type { CanonView } from '../../bindings/ipg/internal/app/models';
  import type { Faction } from '../../bindings/ipg/internal/store/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  /**
   * Factions and their tenets, on their own tab.
   *
   * They were a section of the World tab, below the world rules and above the continuity
   * notes, and shared its scroll with the campaign's pitch, its notes composer, its rules,
   * the story so far and the assembled prompt preview. They are still canon and still read
   * through CanonService.View — the split is where they are shown, not what they are.
   *
   * The notes composer stays on the World tab and still PROPOSES factions, because it reads a
   * world's notes once and files rules and factions out of the same pass. Accepting there is
   * what fills this tab.
   */

  let { campaignId }: { campaignId: string } = $props();

  let view = $state<CanonView | null>(null);
  let errorCode = $state('');
  let busy = $state(false);

  // Which faction is open in the editor: 'new' for an unsaved one.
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

  function blankFaction(): Faction {
    return {
      id: '', campaignId, name: '', summary: '', ideology: '',
      longTermGoal: '', shortTermGoal: '', goalStatus: 'active', nextStep: '',
      tenets: [], standing: 0, standingReason: '',
    } as Faction;
  }

  let draftFaction = $state<Faction>(blankFaction());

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
  <header class="head">
    <div>
      <h2>{t('world.factions')}</h2>
      <p class="hint">{t('world.factionsHint')}</p>
    </div>
    {#if editingFaction !== 'new'}
      <button onclick={() => { draftFaction = blankFaction(); editingFaction = 'new'; }}>
        {t('faction.new')}
      </button>
    {/if}
  </header>

  {#if errorCode}
    <p class="error">{tError(errorCode)}</p>
  {/if}

  {#if view}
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
              <button type="button" class="x" disabled={busy}
                      onclick={() => run(() => CanonService.DeleteTenet(campaignId, tenet.id))}
                      aria-label={t('rider.remove')}>×</button>
            </div>
          {/each}
          <div class="row">
            <input value={newTenet[f.id] ?? ''}
                   oninput={(e) => (newTenet = { ...newTenet, [f.id]: e.currentTarget.value })}
                   placeholder={t('faction.tenetPlaceholder')}
                   onkeydown={(e) => { if (e.key === 'Enter') { e.preventDefault(); void addTenet(f.id); } }} />
            <button type="button" class="ghost small" disabled={busy} onclick={() => addTenet(f.id)}>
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
          <button type="button" class="ghost small danger" disabled={busy}
                  onclick={() => confirm(t('faction.confirmDelete')) && run(() => CanonService.DeleteFaction(campaignId, f.id))}>
            {t('faction.delete')}
          </button>
        </div>
        <p class="hint">{t('faction.standingHint')}</p>
      </article>
    {/each}
  {/if}
</section>

<style>
  .panel { display: flex; flex-direction: column; gap: 0.9rem; max-inline-size: 52rem; }

  .head { display: flex; align-items: flex-start; justify-content: space-between; gap: 1rem; }
  h2 { margin: 0; font-size: 1.25rem; font-weight: 600; }
  /* A reading-width cap on top of the global hint. */
  .hint { margin-block-start: 0.15rem; max-inline-size: 34rem; }

  .editor, .card {
    display: flex;
    flex-direction: column;
    gap: 0.7rem;
    padding: 0.85rem 1rem;
    border: 1px solid var(--border);
    border-radius: 9px;
    background: var(--bg-raised);
  }

  .editor { border-color: var(--accent); }

  .grid { display: flex; flex-wrap: wrap; gap: 0.7rem; align-items: flex-end; }
  .field.grow { flex: 1; min-inline-size: 10rem; }

  input, textarea, select {
    inline-size: 100%;
    padding-block: 0.4rem; padding-inline: 0.6rem;
    border: 1px solid var(--border); border-radius: 7px;
    background: var(--bg-input); color: var(--fg); font: inherit; resize: vertical;
  }

  .meta { display: flex; align-items: center; gap: 0.5rem; font-size: 0.8rem; }
  .badge {
    padding-block: 0.1rem; padding-inline: 0.4rem;
    border-radius: 5px; font-size: 0.75rem;
    background: color-mix(in srgb, var(--fg-faint) 20%, transparent); color: var(--fg-faint);
  }
  .standing { margin-inline-start: auto; font-variant-numeric: tabular-nums; font-weight: 700; }
  .standing.pos { color: var(--ok); }
  .standing.neg { color: var(--bad); }

  .text { margin: 0; font-size: 0.92rem; line-height: 1.5; }
  .goal { margin: 0; font-size: 0.85rem; color: var(--fg-muted); }

  .tenets { display: flex; flex-direction: column; gap: 0.35rem; }
  .tenet {
    display: flex; align-items: center; gap: 0.4rem;
    padding-block: 0.25rem; padding-inline: 0.5rem;
    border: 1px solid var(--border); border-radius: 7px;
    background: var(--bg-input); font-size: 0.88rem;
  }
  .tenet span { flex: 1; }

  .label { font-size: 0.8rem; font-weight: 600; color: var(--fg-muted); }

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
  button.small { padding-block: 0.3rem; padding-inline: 0.6rem; font-size: 0.85rem; }
  button.ghost.danger { color: var(--bad); border-color: color-mix(in srgb, var(--bad) 40%, var(--border)); }

  .x {
    padding: 0;
    inline-size: 1.1rem; block-size: 1.1rem; line-height: 1;
    border-radius: 50%; background: transparent; color: var(--fg-faint); font-size: 1rem;
  }

  .x:hover:not(:disabled) { color: var(--bad); }
</style>
