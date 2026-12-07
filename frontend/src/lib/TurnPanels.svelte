<script lang="ts">
  // The panels above the composer that ask the player something: the pending roll, the arc's
  // offers of an earned tag, and the manual roll popover. Hidden while the chat is busy.
  import type { ArcEntry, CastEntry, PendingRollView } from '../../bindings/ipg/internal/app/models';
  import { t } from './i18n/index.svelte';

  let {
    busy,
    pending,
    offers,
    player,
    rolling = $bindable(),
    onresolve,
    onanswer,
    onroll,
  }: {
    busy: boolean;
    pending: PendingRollView | null;
    /** Earned tags the arc pass offers the player: nothing changes until they answer. */
    offers: ArcEntry[];
    player: CastEntry | undefined;
    /** Whether the manual roll popover is open. */
    rolling: boolean;
    onresolve: (roll: boolean) => void;
    onanswer: (id: string, accept: boolean) => void;
    onroll: (action: string, difficulty: string, tags: string[]) => void;
  } = $props();

  const DIFFS: Record<string, true> = { easy: true, normal: true, hard: true };

  let rollAction = $state('');
  let rollDifficulty = $state('normal');
  let rollTags = $state<Record<string, boolean>>({});

  // Every opening of the popover starts blank.
  $effect(() => {
    if (!rolling) return;
    rollAction = '';
    rollDifficulty = 'normal';
    rollTags = {};
  });

  function roll() {
    const tags = Object.entries(rollTags).filter(([, on]) => on).map(([tag]) => tag);
    rolling = false;
    onroll(rollAction, rollDifficulty, tags);
  }
</script>

{#if pending && !busy}
  <div class="pending">
    <div class="pending-head">
      <strong>🎲 {t('dice.ask', { who: pending.who, action: pending.action })}</strong>
      <span class="hint">{t(`dice.diff.${pending.difficulty}`)}</span>
    </div>
    <div class="parts">
      {#each pending.parts ?? [] as p}
        <span class="part" class:neg={p.value < 0}>{p.value > 0 ? '+' : ''}{p.value} {p.label in DIFFS ? t(`dice.diff.${p.label}`) : p.label}</span>
      {/each}
      <span class="hint">{t('dice.modifier', { n: pending.modifier >= 0 ? `+${pending.modifier}` : String(pending.modifier) })}</span>
    </div>
    <div class="odds" title={t('dice.oddsHint')}>
      <span class="seg hit" style="flex: {pending.odds.hit}">{pending.odds.hit}%</span>
      <span class="seg partial" style="flex: {pending.odds.partial}">{pending.odds.partial}%</span>
      <span class="seg miss" style="flex: {pending.odds.miss}">{pending.odds.miss}%</span>
    </div>
    <div class="row">
      <button class="btn" onclick={() => onresolve(true)}>{t('dice.roll')}</button>
      <button class="btn ghost" onclick={() => onresolve(false)}>{t('dice.backOff')}</button>
      <span class="hint">{t('dice.skipHint')}</span>
    </div>
  </div>
{/if}

{#if !busy}
  {#each offers as o (o.id)}
    <div class="pending offer">
      <div class="pending-head">
        <strong>{o.kind === 'knack' ? '⭐' : o.kind === 'heal' ? '🌱' : '🩸'} {t(`arc.offer.${o.kind}`, { tag: o.text })}</strong>
        {#if o.note}<span class="hint">{o.note}</span>{/if}
      </div>
      {#if (o.causeTexts ?? []).length > 0}
        <span class="hint">{(o.causeTexts ?? []).join(' · ')}</span>
      {/if}
      <div class="row">
        <button class="btn" onclick={() => onanswer(o.id, true)}>{t('arc.accept')}</button>
        <button class="btn ghost" onclick={() => onanswer(o.id, false)}>{t('arc.decline')}</button>
        <span class="hint">{t(`arc.offerHint.${o.kind}`)}</span>
      </div>
    </div>
  {/each}
{/if}

{#if rolling && !busy}
  <div class="pending">
    <input class="input" bind:value={rollAction} placeholder={t('dice.whatAttempt')} />
    <div class="row wrap">
      <select class="input narrow" bind:value={rollDifficulty}>
        <option value="easy">{t('dice.diff.easy')}</option>
        <option value="normal">{t('dice.diff.normal')}</option>
        <option value="hard">{t('dice.diff.hard')}</option>
      </select>
      {#each player?.strengths ?? [] as s}
        <label class="tag-pick"><input type="checkbox" bind:checked={rollTags[s]} /> +1 {s}</label>
      {/each}
      {#each player?.weaknesses ?? [] as w}
        <label class="tag-pick"><input type="checkbox" bind:checked={rollTags[w]} /> −1 {w}</label>
      {/each}
    </div>
    <div class="row">
      <button class="btn" disabled={!rollAction.trim()} onclick={roll}>{t('dice.roll')}</button>
      <button class="btn ghost" onclick={() => (rolling = false)}>{t('chat.cancel')}</button>
      <span class="hint">{t('dice.manualHint')}</span>
    </div>
  </div>
{/if}

<style>
  .pending {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    padding: 0.7rem 0.85rem;
    border: 1px solid var(--accent);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .pending-head,
  .parts,
  .row {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }

  .row.wrap,
  .parts {
    flex-wrap: wrap;
  }

  .part {
    padding: 0.05rem 0.5rem;
    border: 1px solid var(--ok);
    border-radius: 999px;
    font-size: 0.8rem;
  }

  .part.neg {
    border-color: var(--bad);
  }

  .odds {
    display: flex;
    overflow: hidden;
    border-radius: 6px;
    font-size: 0.75rem;
    text-align: center;
    color: var(--bg);
  }

  .seg {
    min-inline-size: 2.2rem;
    padding-block: 0.1rem;
  }

  .seg.hit {
    background: var(--ok);
  }

  .seg.partial {
    background: color-mix(in srgb, var(--ok) 50%, var(--bad));
  }

  .seg.miss {
    background: var(--bad);
  }

  .narrow {
    inline-size: 8rem;
  }

  .tag-pick {
    font-size: 0.85rem;
  }
</style>
