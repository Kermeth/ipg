<script lang="ts">
  // Ending the scene without travelling: the player's wish, then either proposed openings (what
  // follows from this scene, and hooks Go picked from the story, each with its own place, time
  // and company, which Go applies) or straight on from the wish alone. The narrator opens the
  // scene chosen. "New ideas" and each card's reroll send the hooks already shown, so Go brings
  // the story's other material before it repeats any.
  import { ChatService } from '../../bindings/ipg/internal/app';
  import type { ChatView } from '../../bindings/ipg/internal/app/models';
  import type { SceneCard } from '../../bindings/ipg/internal/prompt/models';
  import { untilNext } from './clock';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  let {
    worldId,
    view,
    busy,
    act,
    onclose,
  }: {
    worldId: string;
    view: ChatView;
    busy: boolean;
    act: (call: () => Promise<ChatView>) => Promise<void>;
    onclose: () => void;
  } = $props();

  let hint = $state('');
  let cards = $state<SceneCard[]>([]);
  let suggesting = $state(false);
  // The card being rerolled, or -1.
  let rerolling = $state(-1);
  // Keys of every hook shown since the panel opened.
  let shown: string[] = [];
  let errorCode = $state('');
  // Time for "Just begin", in hours; the cards carry their own.
  let hours = $state(0);

  const here = $derived(view.location?.name ?? '');
  const present = $derived((view.cast ?? []).filter((c) => c.present && !c.isPlayer).map((c) => c.name));
  const morning = $derived(Math.max(1, Math.round(untilNext(view.clock.minutes, 8) / 60)));

  async function suggest() {
    suggesting = true;
    errorCode = '';
    try {
      cards = (await ChatService.SuggestScenes(worldId, { hint, avoid: shown, only: '' })) ?? [];
      remember(cards);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      suggesting = false;
    }
  }

  function remember(cs: SceneCard[]) {
    for (const c of cs) if (c.hook?.key && !shown.includes(c.hook.key)) shown = [...shown, c.hook.key];
  }

  // One card again: the follow card follows again, any other takes the next hook.
  async function reroll(i: number) {
    const c = cards[i];
    rerolling = i;
    errorCode = '';
    try {
      const avoid = [...shown, ...cards.map((x) => x.hook?.key ?? '')].filter((k) => k);
      const got = (await ChatService.SuggestScenes(worldId, { hint, avoid, only: c.direction === 'follow' ? 'follow' : 'hook' })) ?? [];
      if (got.length) {
        remember(got);
        cards = cards.map((x, j) => (j === i ? got[0] : x));
      }
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      rerolling = -1;
    }
  }

  // A card's new place or newcomer can be dropped before it begins: each costs model calls.
  function dropPlace(c: SceneCard) {
    c.newPlace = null;
  }

  function dropNewcomer(c: SceneCard, name: string) {
    c.newcomers = (c.newcomers ?? []).filter((n) => n.name !== name);
  }

  async function begin(c: SceneCard | null) {
    // "Just begin" with a wish: Go reads the wish for where, who and anyone new; without one,
    // the scene stays here with everyone present.
    const choice = c
      ? {
          title: c.title,
          pitch: c.pitch,
          place: c.place,
          hours: c.hours,
          with: c.with ?? [],
          newPlace: c.newPlace ?? null,
          newcomers: c.newcomers ?? [],
          readWish: false,
        }
      : { title: '', pitch: hint, place: '', hours, with: present, newPlace: null, newcomers: [], readWish: hint.trim() !== '' };
    onclose();
    await act(() => ChatService.NewScene(worldId, choice));
  }

  function when(h: number): string {
    if (h <= 0) return t('scene.end.straightOn');
    if (h < 24) return t('scene.end.hoursLater', { n: h });
    return t('scene.end.daysLater', { n: Math.round(h / 24) });
  }
</script>

<div class="panel">
  <p class="hint">{t('scene.end.intro')}</p>
  <textarea class="input" rows="2" bind:value={hint} placeholder={t('scene.end.hint')} disabled={suggesting}></textarea>
  <div class="row">
    <button class="btn small" disabled={busy || suggesting || rerolling >= 0} onclick={suggest}>
      {cards.length ? t('scene.end.again') : t('scene.end.suggest')}
    </button>
    <span class="or">{t('scene.end.or')}</span>
    <select class="input time" bind:value={hours} disabled={suggesting}>
      <option value={0}>{t('scene.end.straightOn')}</option>
      <option value={1}>{t('scene.end.hoursLater', { n: 1 })}</option>
      <option value={4}>{t('scene.end.hoursLater', { n: 4 })}</option>
      <option value={morning}>{t('scene.end.untilMorning')}</option>
      <option value={24}>{t('scene.end.daysLater', { n: 1 })}</option>
      <option value={168}>{t('scene.end.aWeek')}</option>
    </select>
    <button class="btn small ghost" disabled={busy || suggesting} onclick={() => begin(null)}>{t('scene.end.justBegin')}</button>
    <button class="btn small ghost cancel" onclick={onclose}>{t('scene.end.cancel')}</button>
  </div>
  {#if suggesting}
    <p class="hint" role="status">{t('scene.end.suggesting')}</p>
  {/if}
  {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}

  {#if cards.length && !suggesting}
    <div class="cards">
      {#each cards as c, i (i)}
        <article class="card">
          <header>
            <span class="emoji" aria-hidden="true">{c.emoji}</span>
            <span class="title">{c.title}</span>
            <button
              class="icon-btn reroll"
              title={t('scene.end.reroll')}
              aria-label={t('scene.end.reroll')}
              disabled={busy || suggesting || rerolling >= 0}
              onclick={() => reroll(i)}>{rerolling === i ? '…' : '↻'}</button>
          </header>
          <span class="direction">{t(`scene.end.direction.${c.direction}`)}</span>
          {#if c.hook?.label}<span class="pulls" title={c.hook.label}>{c.hook.label}</span>{/if}
          <textarea class="input pitch" rows="4" bind:value={c.pitch} aria-label={t('scene.end.pitch')}></textarea>
          <div class="facts">
            {#if c.newPlace}
              <span class="fact new" title={c.newPlace.about}>
                → {t('scene.end.newPlace', { name: c.newPlace.name })}
                <button class="drop" title={t('scene.end.drop')} aria-label={t('scene.end.drop')} onclick={() => dropPlace(c)}>×</button>
              </span>
            {:else if c.place && c.place !== here}<span class="fact">→ {c.place}</span>{:else if c.place}<span class="fact">{c.place}</span>{/if}
            <span class="fact">{when(c.hours)}</span>
            <!-- Only newcomers along: their own pills say so, and an empty one would show. -->
            {#if c.with?.length}
              <span class="fact">{c.with.join(', ')}</span>
            {:else if !c.newcomers?.length}
              <span class="fact">{t('scene.end.alone')}</span>
            {/if}
            {#each c.newcomers ?? [] as n (n.name)}
              <span class="fact new" title={n.idea}>
                + {t('scene.end.newcomer', { name: n.name })}
                <button class="drop" title={t('scene.end.drop')} aria-label={t('scene.end.drop')} onclick={() => dropNewcomer(c, n.name)}>×</button>
              </span>
            {/each}
          </div>
          <button class="btn small" disabled={busy || !c.pitch.trim()} onclick={() => begin(c)}>{t('scene.end.pick')}</button>
        </article>
      {/each}
    </div>
  {/if}
</div>

<style>
  .panel {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    padding: 0.75rem 0.9rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .hint {
    margin: 0;
  }

  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem;
  }

  .or {
    font-size: 0.8rem;
    color: var(--fg-faint);
  }

  .time {
    inline-size: auto;
  }

  .cancel {
    margin-inline-start: auto;
  }

  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr));
    gap: 0.6rem;
  }

  .card {
    display: flex;
    flex-direction: column;
    gap: 0.45rem;
    padding: 0.7rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg);
  }

  .card:hover {
    border-color: color-mix(in srgb, var(--accent) 55%, var(--border));
  }

  header {
    display: flex;
    align-items: baseline;
    gap: 0.45rem;
  }

  .emoji {
    font-size: 1.3rem;
  }

  .title {
    font-weight: 600;
  }

  .reroll {
    margin-inline-start: auto;
    align-self: center;
  }

  .pulls {
    margin-block-start: -0.3rem;
    font-size: 0.78rem;
    font-style: italic;
    color: var(--fg-muted);
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }

  .direction {
    font-size: 0.7rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--fg-faint);
  }

  .pitch {
    font-size: 0.88rem;
    resize: vertical;
  }

  .facts {
    display: flex;
    flex-wrap: wrap;
    gap: 0.3rem;
  }

  .fact {
    padding: 0.05rem 0.5rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    font-size: 0.75rem;
    color: var(--fg-muted);
  }

  .fact.new {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    border-style: dashed;
    border-color: color-mix(in srgb, var(--accent) 55%, var(--border));
    color: var(--fg);
  }

  .drop {
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg-faint);
    font: inherit;
    line-height: 1;
    cursor: pointer;
  }

  .drop:hover {
    color: var(--fg);
  }
</style>
