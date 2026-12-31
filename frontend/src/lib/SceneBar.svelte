<script lang="ts">
  import { ChatService } from '../../bindings/ipg/internal/app';
  import type { ChatView } from '../../bindings/ipg/internal/app/models';
  import { t, locale } from './i18n/index.svelte';
  import NewScene from './NewScene.svelte';
  import Companions from './Companions.svelte';
  import { PART_HOURS, calendarLabel, hhmm, partEmoji, shortDuration, untilNext } from './clock';

  // Where and when the scene is, with travel and the clock beside it. Every change returns a
  // fresh view through act(), so errors land in the chat's status row.
  let {
    worldId,
    view,
    busy,
    act,
    onarrive,
  }: {
    worldId: string;
    view: ChatView;
    busy: boolean;
    act: (call: () => Promise<ChatView>) => Promise<void>;
    onarrive: () => void;
  } = $props();

  let panel = $state<'' | 'travel' | 'clock' | 'end'>('');
  // Travel panel.
  let going = $state<string[]>([]);
  let narrate = $state(true);
  // Clock panel.
  let day = $state(1);
  let time = $state('08:00');
  let calendar = $state('');
  let calendarOpen = $state(false);

  const clock = $derived(view.clock);
  const present = $derived((view.cast ?? []).filter((c) => c.present));
  const dests = $derived(view.destinations ?? []);
  const placed = $derived(view.location != null);
  // What the scene's place lies in, shown beside its name.
  const holder = $derived(dests.find((d) => d.id === view.location?.parentId)?.name ?? '');
  // Where to go, a step away first, then by the map each place is on ("" is the world's own).
  const groups = $derived.by(() => {
    const out: { title: string; places: typeof dests }[] = [];
    const near = dests.filter((d) => d.near);
    if (near.length) out.push({ title: t('scene.nearby'), places: near });
    for (const d of dests) {
      if (d.near) continue;
      const title = d.in || (near.length ? t('scene.elsewhere') : '');
      const g = out.find((x) => x.title === title);
      if (g) g.places.push(d);
      else out.push({ title, places: [d] });
    }
    return out;
  });
  const dateLabel = $derived(calendarLabel(clock.date, locale()));

  function open(next: 'travel' | 'clock' | 'end') {
    if (panel === next) {
      panel = '';
      return;
    }
    panel = next;
    if (next !== 'travel') {
      day = clock.day;
      time = hhmm(clock);
      calendar = clock.calendarStart ?? '';
      calendarOpen = calendar !== '';
    }
  }

  async function go(id: string) {
    const with_ = going;
    const wasPlaced = placed;
    panel = '';
    await act(() => ChatService.Travel(worldId, id, with_));
    if (wasPlaced && narrate) onarrive();
  }

  async function advance(minutes: number) {
    await act(() => ChatService.AdvanceClock(worldId, minutes));
    // The fields below follow the clock, or a Set after a quick move would put back the time
    // the panel was opened at.
    day = view.clock.day;
    time = hhmm(view.clock);
  }

  async function setClock() {
    const [h, m] = time.split(':').map((n) => parseInt(n, 10));
    panel = '';
    await act(() => ChatService.SetClock(worldId, {
      day: Math.max(1, Math.floor(day)), hour: h || 0, minute: m || 0, calendarStart: calendar,
    }));
  }
</script>

<div class="bar">
  <button class="chip" class:open={panel === 'travel'} onclick={() => open('travel')} disabled={busy}
    title={t('scene.travelHint')}>
    <span class="label">{t('scene.place')}</span>
    <span>{view.location?.name ?? t('scene.nowhere')}</span>
    {#if holder}<span class="holder">{holder}</span>{/if}
  </button>
  <button class="chip" class:open={panel === 'clock'} onclick={() => open('clock')} title={t('scene.clockHint')}>
    <span class="label">{t('scene.time')}</span>
    {#if partEmoji(clock.part)}<span aria-hidden="true">{partEmoji(clock.part)}</span>{/if}
    <span>{dateLabel ?? t('scene.day', { n: clock.day })} · {hhmm(clock)} · {t(`clock.${clock.part}`)}</span>
  </button>
  {#if (view.messages ?? []).length > 0}
    <button class="chip end" class:open={panel === 'end'} onclick={() => open('end')} disabled={busy}
      title={t('scene.end.title')}>{t('scene.end.button')}</button>
  {/if}
</div>

{#if panel === 'travel'}
  <div class="panel">
    {#if dests.length === 0 && !placed}
      <p class="hint">{t('scene.noMap')}</p>
    {:else if dests.length === 0}
      <p class="hint">{t('scene.noOtherPlaces')}</p>
    {:else}
      <p class="hint">{placed ? t('scene.travelIntro') : t('scene.placeIntro')}</p>
      {#each groups as g (g.title)}
      {#if g.title}<span class="label">{g.title}</span>{/if}
      <ul class="dests">
        {#each g.places as d (d.id)}
          <li>
            <button class="dest" onclick={() => go(d.id)}>
              <span>{d.name}</span>
              {#if placed}
                <span class="mins">{d.reachable ? shortDuration(d.minutes) : t('scene.noRoute')}</span>
              {/if}
            </button>
          </li>
        {/each}
      </ul>
      {/each}
      {#if placed}<Companions {present} bind:going />{/if}
      {#if placed}
        <label class="narrate"><input type="checkbox" bind:checked={narrate} /> {t('scene.narrateArrival')}</label>
      {/if}
    {/if}
  </div>
{:else if panel === 'end'}
  <NewScene {worldId} {view} {busy} {act} onclose={() => (panel = '')} />
{:else if panel === 'clock'}
  <div class="panel">
    <p class="now">
      {#if partEmoji(clock.part)}<span aria-hidden="true">{partEmoji(clock.part)}</span>{/if}
      <span>{dateLabel ?? t('scene.day', { n: clock.day })} · {hhmm(clock)} · {t(`clock.${clock.part}`)}</span>
    </p>
    <div class="group">
      <span class="label">{t('clock.skipTo')}</span>
      <div class="quick">
        {#each PART_HOURS as p (p.part)}
          <button class="btn small ghost part" class:current={clock.part === p.part}
            onclick={() => advance(untilNext(clock.minutes, p.hour))}
            title={clock.part === p.part ? t('clock.skipToTomorrow') : undefined}>
            <span aria-hidden="true">{partEmoji(p.part)}</span> {t(`clock.${p.part}`)}
          </button>
        {/each}
      </div>
    </div>
    <div class="group">
      <span class="label">{t('clock.nudge')}</span>
      <div class="quick">
        <button class="btn small ghost" onclick={() => advance(-60)}>−1 h</button>
        <button class="btn small ghost" onclick={() => advance(-10)}>−10 min</button>
        <button class="btn small ghost" onclick={() => advance(10)}>+10 min</button>
        <button class="btn small ghost" onclick={() => advance(60)}>+1 h</button>
        <button class="btn small ghost" onclick={() => advance(8 * 60)}>+8 h</button>
        <button class="btn small ghost" onclick={() => advance(24 * 60)}>{t('clock.plusDay')}</button>
      </div>
    </div>
    <div class="group">
      <span class="label">{t('clock.setExactly')}</span>
      <div class="set">
        <div class="field">
          <span class="label">{t('clock.day')}</span>
          <div class="stepper">
            <button class="icon-btn" onclick={() => (day = Math.max(1, Math.floor(day) - 1))} disabled={day <= 1}
              aria-label={t('clock.dayBefore')}>‹</button>
            <input class="input day" type="number" min="1" bind:value={day} aria-label={t('clock.day')} />
            <button class="icon-btn" onclick={() => (day = Math.floor(day) + 1)} aria-label={t('clock.dayAfter')}>›</button>
          </div>
        </div>
        <label class="field">
          <span class="label">{t('clock.timeOfDay')}</span>
          <input class="input time" type="time" bind:value={time} />
        </label>
        <button class="btn small" onclick={setClock}>{t('clock.set')}</button>
      </div>
    </div>
    <details class="calendar" bind:open={calendarOpen}>
      <summary>{t('clock.calendarTitle')}</summary>
      <div class="set">
        <label class="field">
          <span class="label">{t('clock.calendar')}</span>
          <input class="input" type="date" bind:value={calendar} />
        </label>
        <button class="btn small" onclick={setClock}>{t('clock.set')}</button>
      </div>
      <p class="hint">{t('clock.calendarHint')}</p>
    </details>
  </div>
{/if}

<style>
  .bar {
    display: flex;
    gap: 0.5rem;
    flex-wrap: wrap;
  }

  .chip {
    display: inline-flex;
    align-items: baseline;
    gap: 0.45rem;
    padding: 0.3rem 0.7rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    background: var(--bg-raised);
    color: var(--fg);
    font: inherit;
    font-size: 0.86rem;
    cursor: pointer;
  }

  .chip.end {
    margin-inline-start: auto;
    color: var(--fg-muted);
  }

  .chip.open {
    border-color: var(--accent);
  }

  .chip:disabled {
    opacity: 0.6;
    cursor: default;
  }

  .label {
    font-size: 0.7rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--fg-faint);
  }

  .panel {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    padding: 0.75rem 0.9rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .dests {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .dest {
    display: inline-flex;
    gap: 0.5rem;
    padding: 0.35rem 0.7rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg);
    color: var(--fg);
    font: inherit;
    font-size: 0.88rem;
    cursor: pointer;
  }

  .dest:hover {
    border-color: var(--accent);
  }

  .holder {
    color: var(--fg-muted);
  }

  .mins {
    color: var(--fg-faint);
    font-variant-numeric: tabular-nums;
  }

  .quick,
  .set {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.6rem;
    font-size: 0.88rem;
  }

  .set {
    align-items: end;
  }

  .set .input {
    inline-size: 9rem;
  }

  .now {
    display: flex;
    gap: 0.45rem;
    margin: 0;
    font-size: 1rem;
    font-weight: 600;
  }

  .group {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
  }

  .quick {
    gap: 0.4rem;
  }

  .part {
    text-transform: capitalize;
  }

  .part.current {
    border-color: var(--accent);
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }

  .stepper {
    display: flex;
    align-items: center;
    gap: 0.25rem;
  }

  .set .input.day {
    inline-size: 4.5rem;
    text-align: center;
  }

  .set .input.time {
    inline-size: 8rem;
  }

  .calendar summary {
    cursor: pointer;
    font-size: 0.85rem;
    color: var(--fg-muted);
  }

  .calendar[open] summary {
    margin-block-end: 0.5rem;
  }

  .calendar .hint {
    margin: 0.4rem 0 0;
  }

  .narrate {
    font-size: 0.88rem;
  }
</style>
