<script lang="ts">
  import { Events } from '@wailsio/runtime';
  import { ChatService } from '../../bindings/ipg/internal/app';
  import type { ActivityView, ActivityEntry } from '../../bindings/ipg/internal/app/models';
  import { t, tError, locale } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import FlagCapture from './FlagCapture.svelte';
  import ErrorDetail from './ErrorDetail.svelte';
  import { lastModelError } from './lasterror.svelte';
  import { capturing } from './capture.svelte';

  // What background work has done for this world this session: one line per step that did
  // something, failed, or was stopped when the user took over. A tab of the chat's rail.
  let { worldId }: { worldId: string } = $props();

  let view = $state<ActivityView | null>(null);
  let errorCode = $state('');
  let now = $state(Date.now());

  $effect(() => {
    const id = worldId;
    void refresh(id);
    const off = Events.On('activity.updated', (e: any) => {
      if (e.data?.worldId === id) void refresh(id);
    });
    const offState = Events.On('chat.state', (e: any) => {
      const d = e.data;
      if (d?.worldId === id && d.background) void refresh(id);
    });
    const tick = setInterval(() => (now = Date.now()), 30000);
    return () => {
      off();
      offState();
      clearInterval(tick);
    };
  });

  async function refresh(id = worldId) {
    try {
      view = await ChatService.Activity(id);
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  function describe(e: ActivityEntry): string {
    const p = { n: e.n, m: e.m, from: e.from, to: e.to, names: (e.names ?? []).join(', ') };
    let s = e.code ? t(`activity.${e.code}`, p) : '';
    if (e.code === 'grew' && e.m > 0) s += ' · ' + t('activity.offered', p);
    if (e.code === 'trackersChanged' && e.m > 0) s += ' · ' + t('activity.minutes', p);
    if ((e.code === 'remembered' || e.code === 'rememberedAgain') && e.m > 0) s += ' · ' + t('activity.mentions', p);
    return s;
  }

  function ago(at: number): string {
    const secs = Math.round((at - now) / 1000);
    const rtf = new Intl.RelativeTimeFormat(locale(), { numeric: 'auto' });
    if (Math.abs(secs) < 60) return rtf.format(Math.min(secs, 0), 'second');
    const mins = Math.round(secs / 60);
    if (Math.abs(mins) < 60) return rtf.format(mins, 'minute');
    return rtf.format(Math.round(mins / 60), 'hour');
  }

  function stageLabel(stage: string): string {
    switch (stage) {
      case 'tracking':
        return t('trackers.running');
      case 'remembering':
        return t('memory.running');
      case 'meanwhile':
        return t('memory.meanwhileRunning');
      case 'places':
        return t('map.reading');
      case 'people':
        return t('lore.readingPeople');
      case 'summarising':
        return t('memory.summarising');
      default:
        return t('activity.working');
    }
  }
</script>

<div class="panel">
  {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
  {#if lastModelError()}
    {@const m = lastModelError()!}
    <div class="last">
      <p class="msg bad">{t('activity.lastModelError', { when: ago(m.at), error: tError(m.code) })}</p>
      <ErrorDetail text={m.detail} />
    </div>
  {/if}
  {#if view}
    <p class="now">
      {#if view.running}<span class="pulse"></span> {stageLabel(view.stage)}{:else}{t('activity.idle')}{/if}
    </p>
    <ol class="log">
      {#each view.entries ?? [] as e (e.at + e.kind + e.code)}
        <li class={e.status}>
          <div class="head">
            <span class="kind">{t(`activity.kind.${e.kind}`)}</span>
            <span class="when" title={new Date(e.at).toLocaleString(locale())}>{ago(e.at)}</span>
          </div>
          {#if e.status === 'failed'}
            <p class="msg bad">{t('activity.failed', { error: tError(e.errorCode) })}</p>
            <ErrorDetail text={e.errorDetail} />
          {:else}
            <p class="msg">{describe(e)}{#if e.status === 'stopped'} <span class="hint">({t('activity.stopped')})</span>{/if}</p>
          {/if}
          {#if e.capture && e.status !== 'stopped' && capturing()}
            <FlagCapture flag={(note) => ChatService.FlagCapture(worldId, e.capture, e.msgIdx, note)} />
          {/if}
          <span class="ms">{(e.ms / 1000).toFixed(1)} s</span>
        </li>
      {:else}
        <li class="hint">{t('activity.empty')}</li>
      {/each}
    </ol>
    <p class="hint">{t('activity.hint')}</p>
  {/if}
</div>

<style>
  .panel {
    display: flex;
    flex-direction: column;
    gap: 0.7rem;
  }

  .now {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    margin: 0;
    font-size: 0.88rem;
    color: var(--fg-muted);
  }

  .pulse {
    inline-size: 0.5rem;
    block-size: 0.5rem;
    border-radius: 50%;
    background: var(--accent);
    animation: pulse 1s ease-in-out infinite alternate;
  }

  @keyframes pulse {
    from { opacity: 0.3; }
    to { opacity: 1; }
  }

  .log {
    display: flex;
    flex-direction: column;
    gap: 0.45rem;
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .log li {
    position: relative;
    padding: 0.5rem 0.65rem;
    border-inline-start: 3px solid var(--border);
    border-radius: 8px;
    background: var(--bg-raised);
    font-size: 0.84rem;
  }

  .log li.done {
    border-inline-start-color: var(--ok);
  }

  .log li.failed {
    border-inline-start-color: var(--bad);
  }

  .log li.stopped {
    border-inline-start-color: var(--fg-faint);
  }

  .head {
    display: flex;
    justify-content: space-between;
    gap: 0.5rem;
  }

  .kind {
    font-size: 0.72rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--fg-faint);
  }

  .when,
  .ms {
    font-size: 0.75rem;
    color: var(--fg-faint);
  }

  .ms {
    position: absolute;
    inset-block-end: 0.4rem;
    inset-inline-end: 0.6rem;
  }

  .msg {
    margin: 0.2rem 0 0;
    padding-inline-end: 2.5rem;
  }

  .bad {
    color: var(--bad);
  }
</style>
