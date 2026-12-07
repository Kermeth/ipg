<script lang="ts">
  // The chat's rail: Scene (the narrator, the story state summary, who is here and who is
  // elsewhere), Trackers and Activity, all one width so switching never moves the story.
  import { Events } from '@wailsio/runtime';
  import { ChatService } from '../../bindings/ipg/internal/app';
  import type { CastEntry, TrackerView } from '../../bindings/ipg/internal/app/models';
  import type { CharacterState } from '../../bindings/ipg/internal/store/models';
  import Avatar from './Avatar.svelte';
  import Trackers from './Trackers.svelte';
  import Activity from './Activity.svelte';
  import StatePeek from './StatePeek.svelte';
  import { describeDelta } from './trackers';
  import { shortDuration } from './clock';
  import { t } from './i18n/index.svelte';
  import { colourOf } from './colours.svelte';

  let {
    worldId,
    busy,
    tracking,
    narrator,
    addressee,
    player,
    present,
    npcs,
    states,
    trackers = $bindable(),
    onaddress,
    ontogglepresent,
    onchange,
  }: {
    worldId: string;
    busy: boolean;
    /** True while background work runs: the Activity tab shows a dot. */
    tracking: boolean;
    /** The addressee id that means the narrator. */
    narrator: string;
    addressee: string;
    player: CastEntry | undefined;
    present: CastEntry[];
    npcs: CastEntry[];
    states: Map<string, CharacterState>;
    trackers: TrackerView | null;
    onaddress: (id: string) => void;
    ontogglepresent: (c: CastEntry) => void;
    onchange: () => void;
  } = $props();

  let railTab = $state<'scene' | 'trackers' | 'activity'>('scene');
  // People whose tracked state is opened out in the rail, by character id.
  let peek = $state<Record<string, boolean>>({});
  // Whether the latest background step failed, for the Activity tab's dot.
  let lastFailed = $state(false);
  const RAIL_THREADS = 3;

  const openThreads = $derived((trackers?.threads ?? []).filter((th) => th.status === 'open'));
  const lastChange = $derived.by(() => {
    const ch = trackers?.changes?.[0];
    return ch ? describeDelta(ch.delta, t, shortDuration) : [];
  });

  $effect(() => {
    const id = worldId;
    lastFailed = false;
    return Events.On('activity.updated', (e: any) => {
      if (e.data?.worldId !== id) return;
      void ChatService.Activity(id).then((a) => (lastFailed = a.entries?.[0]?.status === 'failed'));
    });
  });

  function togglePeek(id: string) {
    peek[id] = !peek[id];
  }
</script>

<aside class="rail">
  <div class="rail-tabs" role="tablist">
    <button role="tab" aria-selected={railTab === 'scene'} class:on={railTab === 'scene'}
      onclick={() => (railTab = 'scene')}>{t('chat.sceneTab')}</button>
    <button role="tab" aria-selected={railTab === 'trackers'} class:on={railTab === 'trackers'}
      onclick={() => (railTab = 'trackers')}>{t('trackers.title')}</button>
    <button role="tab" aria-selected={railTab === 'activity'} class:on={railTab === 'activity'} title={t('activity.hint')}
      onclick={() => { railTab = 'activity'; lastFailed = false; }}>
      {t('activity.title')}
      {#if tracking}<span class="dot"></span>{:else if lastFailed}<span class="dot bad"></span>{/if}
    </button>
  </div>
  {#if railTab === 'trackers'}
    <Trackers {worldId} {busy} onchange={() => onchange()} onview={(v) => (trackers = v)} />
  {:else if railTab === 'activity'}
    <Activity {worldId} />
  {:else}
    <button class="btn small ghost narrator-btn" class:on={addressee === narrator} onclick={() => onaddress(narrator)}
      title={t('chat.askNarratorHint')}>
      <Avatar narrator name={t('portrait.narrator')} size="sm" />
      <span>{t('chat.askNarrator')}</span>
    </button>
    {#if trackers}
      <h3 class="state-head">
        <span>{t('trackers.summary')}</span>
        {#if trackers.running}
          <span class="dot" title={t('trackers.running')}></span>
        {:else if trackers.unread > 0}
          <span class="unread" title={t('trackers.unread', { n: trackers.unread })}>{trackers.unread}</span>
        {/if}
      </h3>
      {#if player}
        <button class="who" aria-expanded={!!peek[player.id]} onclick={() => togglePeek(player.id)}>
          <Avatar characterId={player.id} version={player.portraitVersion} name={player.name} size="sm"
            expressions={player.expressions} mood={states.get(player.id)?.mood} />
          <span class="who-text grow">
            <span style:color={colourOf(player) || undefined}>{player.name}</span>
            {#if !peek[player.id]}<StatePeek state={states.get(player.id)} isPlayer />{/if}
          </span>
          <span class="chev" class:open={peek[player.id]}>›</span>
        </button>
        {#if peek[player.id]}
          <div class="peek-body"><StatePeek state={states.get(player.id)} isPlayer open /></div>
        {/if}
      {/if}
      {#if lastChange.length}
        <details class="rail-box">
          <summary>
            <span class="box-label">{t('trackers.lastChange')}</span>
            <span class="box-line">{lastChange[0]}</span>
          </summary>
          {#each lastChange.slice(1) as line}<p>{line}</p>{/each}
        </details>
      {/if}
      {#if openThreads.length}
        <div class="rail-box">
          <span class="box-label">{t('threads.title')} ({openThreads.length})</span>
          {#each openThreads.slice(0, RAIL_THREADS) as th (th.id)}
            <p class="thread-line" title={th.note || th.text}>{th.text}</p>
          {/each}
          {#if openThreads.length > RAIL_THREADS}
            <button class="more" onclick={() => (railTab = 'trackers')}>
              {t('trackers.more', { n: openThreads.length - RAIL_THREADS })}
            </button>
          {/if}
        </div>
      {/if}
    {/if}
    <h3>{t('chat.scene')}</h3>
    {#if npcs.length > 0 && present.length === 0}
      <p class="hint">{t('chat.nobodyHere')}</p>
    {/if}
    {#each present as c (c.id)}
      <div class="who-row">
        <button class="who" class:selected={addressee === c.id} onclick={() => onaddress(c.id)}>
          <Avatar characterId={c.id} version={c.portraitVersion} name={c.name} size="sm"
            expressions={c.expressions} mood={states.get(c.id)?.mood} />
          <span class="who-text grow">
            <span style:color={colourOf(c) || undefined}>{c.name}</span>
            {#if !peek[c.id]}<StatePeek state={states.get(c.id)} />{/if}
          </span>
        </button>
        <button class="icon-btn chev-btn" aria-expanded={!!peek[c.id]} onclick={() => togglePeek(c.id)}
          title={t('trackers.details')}><span class="chev" class:open={peek[c.id]}>›</span></button>
        <button class="icon-btn" disabled={busy} onclick={() => ontogglepresent(c)} title={t('chat.sendOut')}>−</button>
      </div>
      {#if peek[c.id]}
        <div class="peek-body"><StatePeek state={states.get(c.id)} open /></div>
      {/if}
    {/each}

    {#if npcs.some((c) => !c.present)}
      <h3>{t('chat.elsewhere')}</h3>
      {#each npcs.filter((c) => !c.present) as c (c.id)}
        <div class="who-row away">
          <span class="who static">
            <Avatar characterId={c.id} version={c.portraitVersion} name={c.name} size="sm" />
            <span class="who-text">
              <span>{c.name}</span>
              <span class="where">{c.locationName || t('scene.offstage')}</span>
            </span>
          </span>
          <button class="icon-btn" disabled={busy} onclick={() => ontogglepresent(c)} title={t('chat.bringIn')}>+</button>
        </div>
      {/each}
    {/if}
    {#if npcs.length === 0}
      <p class="hint">{t('chat.noCast')}</p>
    {/if}
  {/if}
</aside>

<style>
  .rail {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    overflow-y: auto;
  }

  .rail h3 {
    margin: 0.5rem 0 0.15rem;
    font-size: 0.75rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--fg-faint);
  }

  .grow {
    flex: 1;
  }

  .who-row {
    display: flex;
    align-items: center;
    gap: 0.2rem;
  }

  .who {
    display: flex;
    align-items: center;
    gap: 0.55rem;
    padding: 0.3rem 0.45rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: transparent;
    color: var(--fg);
    font: inherit;
    font-size: 0.9rem;
    text-align: start;
    cursor: pointer;
  }

  .who-row .who {
    flex: 1;
    min-inline-size: 0;
  }

  .narrator-btn {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }

  .narrator-btn.on {
    border-color: var(--accent);
    background: color-mix(in srgb, var(--accent) 10%, transparent);
  }

  .who.static {
    cursor: default;
  }

  .who:not(.static):hover {
    background: var(--bg-raised);
  }

  .who.selected {
    border-color: var(--accent);
    background: color-mix(in srgb, var(--accent) 10%, transparent);
  }

  .away {
    opacity: 0.6;
  }

  .rail-tabs {
    position: sticky;
    inset-block-start: 0;
    z-index: 1;
    display: flex;
    gap: 0.15rem;
    margin-block-end: 0.35rem;
    padding: 0.2rem;
    border: 1px solid var(--border);
    border-radius: 9px;
    background: var(--bg);
  }

  .rail-tabs button {
    flex: 1;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 0.35rem;
    padding: 0.3rem 0.4rem;
    border: 0;
    border-radius: 6px;
    background: transparent;
    color: var(--fg-muted);
    font: inherit;
    font-size: 0.82rem;
    cursor: pointer;
  }

  .rail-tabs button:hover {
    color: var(--fg);
  }

  .rail-tabs button.on {
    background: var(--bg-raised);
    color: var(--fg);
  }

  .dot {
    inline-size: 0.4rem;
    block-size: 0.4rem;
    border-radius: 50%;
    background: var(--accent);
  }

  .dot.bad {
    background: var(--bad);
  }

  .who-text {
    display: flex;
    flex-direction: column;
    min-inline-size: 0;
    line-height: 1.2;
  }

  .state-head {
    display: flex;
    align-items: center;
    gap: 0.4rem;
  }

  .unread {
    padding: 0 0.35rem;
    border-radius: 999px;
    background: var(--bg-raised);
    color: var(--fg-muted);
    font-size: 0.68rem;
    letter-spacing: 0;
  }

  .chev {
    display: inline-block;
    color: var(--fg-faint);
    transition: transform 0.15s;
  }

  .chev.open {
    transform: rotate(90deg);
  }

  .chev-btn {
    padding-inline: 0.3rem;
  }

  .peek-body {
    margin: -0.15rem 0 0.3rem 2.6rem;
  }

  .rail-box {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    padding: 0.45rem 0.6rem;
    border-radius: 8px;
    background: var(--bg-raised);
    font-size: 0.8rem;
  }

  .rail-box summary {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
    cursor: pointer;
    list-style: none;
  }

  .rail-box summary::-webkit-details-marker {
    display: none;
  }

  .rail-box p {
    margin: 0.15rem 0 0;
    color: var(--fg-muted);
  }

  .box-label {
    color: var(--fg-faint);
    font-size: 0.68rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.05em;
  }

  .box-line {
    color: var(--fg-muted);
  }

  details:not([open]) .box-line {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }

  .rail-box .thread-line {
    display: -webkit-box;
    overflow: hidden;
    padding-inline-start: 0.5rem;
    border-inline-start: 2px solid var(--accent);
    color: var(--fg);
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
  }

  .more {
    align-self: flex-start;
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    font: inherit;
    font-size: 0.78rem;
    cursor: pointer;
  }

  .where {
    font-size: 0.75rem;
    color: var(--fg-faint);
  }
</style>
