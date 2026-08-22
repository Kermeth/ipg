<script lang="ts">
  import { FightService } from '../../bindings/ipg';
  import type { FightView, CastEntry } from '../../bindings/ipg/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import Avatar from './Avatar.svelte';

  let {
    campaignId,
    cast = [],
    // Bumped by the play screen after every turn, so the board reloads when a round resolves.
    round = 0,
    onChange = undefined,
  }: {
    campaignId: string;
    cast?: CastEntry[];
    round?: number;
    onChange?: (() => void) | undefined;
  } = $props();

  let view = $state<FightView | null>(null);
  let errorCode = $state('');
  let busy = $state(false);
  let editing = $state(false);

  const open = $derived(view?.open ?? false);
  const zones = $derived(view?.zones ?? []);
  const standing = $derived(view?.standing ?? []);
  const stances = $derived(view?.stances ?? []);

  // Everyone in the fight, in the id set the board already holds.
  const inFight = $derived(new Set(standing.map((f) => f.id)));
  const bystanders = $derived(cast.filter((c) => c.kind !== 'pc' && !inFight.has(c.id)));

  $effect(() => {
    const id = campaignId;
    void round;
    void refresh(id);
  });

  async function refresh(id = campaignId) {
    try {
      view = await FightService.View(id);
      errorCode = '';
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function start() {
    if (busy) return;
    busy = true;
    errorCode = '';
    try {
      view = await FightService.Start(campaignId);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
    onChange?.();
  }

  async function end() {
    if (!confirm(t('fight.confirmEnd'))) return;
    busy = true;
    errorCode = '';
    try {
      await FightService.End(campaignId, '');
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
    await refresh();
    onChange?.();
  }

  async function place(entityId: string, side: string, zone: number, stance: string) {
    busy = true;
    errorCode = '';
    try {
      view = await FightService.Set(campaignId, entityId, side, zone, stance);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  async function remove(entityId: string) {
    busy = true;
    errorCode = '';
    try {
      view = await FightService.Remove(campaignId, entityId);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  function fightersIn(zone: number) {
    return standing.filter((f) => f.zone === zone);
  }

  function avatarFor(id: string) {
    return cast.find((c) => c.id === id);
  }
</script>

<div class="fight" class:open>
  {#if errorCode}
    <p class="error">{tError(errorCode)}</p>
  {/if}

  {#if !open}
    <!-- Emergent but CONFIRMED. The prose describes violence, this offers the affordance, the
         player accepts, and only then does the layout call run: a fight is a mode change, and
         a router misfire must never drop somebody into one. -->
    <button class="start" onclick={start} disabled={busy}>
      {busy ? t('fight.starting') : t('fight.start')}
    </button>
    <p class="hint">{t('fight.startHint')}</p>
  {:else}
    <div class="head">
      <h4>{t('fight.title')}</h4>
      <button class="link" onclick={() => (editing = !editing)}>
        {editing ? t('fight.doneEditing') : t('fight.edit')}
      </button>
      <button class="link" onclick={end} disabled={busy}>{t('fight.end')}</button>
    </div>

    <!-- Zones are an ordered line: someone in the first must cross the second to reach the
         third. No grid — range is index distance and that is all the tactics need. -->
    <ol class="zones">
      {#each zones as zone, i (i)}
        <li>
          <span class="zone-name">{zone}</span>
          <div class="fighters">
            {#each fightersIn(i) as f (f.id)}
              {@const who = avatarFor(f.id)}
              <div class="fighter" class:foe={f.side === 'foe'} class:down={f.down}>
                <Avatar
                  characterId={f.id}
                  version={who?.portraitVersion ?? 0}
                  name={f.name}
                  size="sm"
                />
                <div class="who">
                  <span class="name">{f.name}</span>
                  <span class="state">
                    {t(`stance.${f.stance}`)}{#if f.hurt} · {t(`condition.${f.hurt}`)}{/if}
                  </span>
                </div>
                {#if editing}
                  <div class="controls">
                    <select
                      value={String(f.zone)}
                      onchange={(e) =>
                        place(f.id, f.side, Number((e.currentTarget as HTMLSelectElement).value), f.stance)}
                    >
                      {#each zones as z, zi (zi)}
                        <option value={String(zi)}>{z}</option>
                      {/each}
                    </select>
                    <select
                      value={f.stance}
                      onchange={(e) =>
                        place(f.id, f.side, f.zone, (e.currentTarget as HTMLSelectElement).value)}
                    >
                      {#each stances as st (st)}
                        <option value={st}>{t(`stance.${st}`)}</option>
                      {/each}
                    </select>
                    <button class="link" onclick={() => remove(f.id)}>{t('fight.out')}</button>
                  </div>
                {/if}
              </div>
            {/each}
          </div>
        </li>
      {/each}
    </ol>

    {#if editing && bystanders.length > 0}
      <!-- The manual path, and it is what makes the layout call optional rather than
           required: if it fails, the board is ticked in by hand. -->
      <div class="add">
        <span class="hint">{t('fight.addHint')}</span>
        {#each bystanders as c (c.id)}
          <button class="link" onclick={() => place(c.id, 'foe', 0, 'press')}>{c.name}</button>
        {/each}
      </div>
    {/if}
  {/if}
</div>

<style>
  .fight { display: flex; flex-direction: column; gap: 0.4rem; }

  .error { margin: 0; color: var(--bad); font-size: 0.8rem; }
  .hint { margin: 0; font-size: 0.72rem; color: var(--fg-faint); line-height: 1.4; }

  .head { display: flex; align-items: baseline; gap: 0.5rem; }
  h4 {
    margin: 0;
    font-size: 0.7rem;
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--fg-faint);
  }
  .head .link:first-of-type { margin-inline-start: auto; }

  .zones { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 0.4rem; }

  .zones > li {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    padding: 0.35rem 0.5rem;
    border-inline-start: 2px solid var(--border);
  }

  .zone-name {
    font-size: 0.7rem;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .fighters { display: flex; flex-direction: column; gap: 0.3rem; }

  .fighter { display: flex; align-items: center; gap: 0.4rem; flex-wrap: wrap; }
  .fighter.down { opacity: 0.5; }

  .who { display: flex; flex-direction: column; min-inline-size: 0; }
  .name { font-size: 0.85rem; font-weight: 600; }
  .fighter.foe .name { color: color-mix(in srgb, var(--bad) 70%, var(--fg)); }
  .state { font-size: 0.7rem; color: var(--fg-faint); }

  .controls { display: flex; gap: 0.3rem; align-items: center; margin-inline-start: auto; }
  .controls select {
    padding-block: 0.15rem;
    padding-inline: 0.3rem;
    border: 1px solid var(--border);
    border-radius: 6px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
    font-size: 0.72rem;
  }

  .add { display: flex; flex-wrap: wrap; align-items: baseline; gap: 0.45rem; }

  .start {
    align-self: flex-start;
    padding-block: 0.35rem;
    padding-inline: 0.8rem;
    border: 1px solid color-mix(in srgb, var(--bad) 45%, var(--border));
    border-radius: 8px;
    background: transparent;
    color: color-mix(in srgb, var(--bad) 80%, var(--fg));
    font: inherit;
    font-size: 0.78rem;
    font-weight: 600;
    cursor: pointer;
  }
  .start:disabled { opacity: 0.55; cursor: default; }

  button.link {
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg-muted);
    font: inherit;
    font-size: 0.74rem;
    text-decoration: underline;
    cursor: pointer;
  }
  button.link:disabled { opacity: 0.5; cursor: default; }
</style>
