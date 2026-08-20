<script lang="ts">
  import { Events } from '@wailsio/runtime';
  import { SessionService } from '../../bindings/ipg';
  import type { PlayView, SceneReport } from '../../bindings/ipg/models';
  import type { Turn } from '../../bindings/ipg/internal/store/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import TimePasses from './TimePasses.svelte';

  let { campaignId }: { campaignId: string } = $props();

  let view = $state<PlayView | null>(null);
  let turns = $state<Turn[]>([]);
  let input = $state('');
  let errorCode = $state('');

  // Narration arrives token by token over an event rather than as a return value, so the
  // first words appear while the rest is still generating.
  let streaming = $state('');
  let turnState = $state('idle');
  // The roll arrives before narration begins, so the player sees the arithmetic first and
  // the prose describes a result they already know is honest.
  let roll = $state('');
  // Who is answering this turn: an NPC's name, or empty for the Narrator.
  let speaker = $state('');

  // Ending a scene runs the chronicler, which takes ten seconds or more and changes nothing
  // visible in the transcript. Without its own state the button looked dead.
  let endingScene = $state(false);
  let sceneReport = $state<SceneReport | null>(null);
  let showRecorded = $state(false);

  let transcriptEl: HTMLDivElement | undefined = $state();

  const busy = $derived(turnState !== 'idle' || endingScene);

  $effect(() => {
    const id = campaignId;
    void (async () => {
      try {
        const v = await SessionService.View(id);
        view = v;
        turns = v.turns ?? [];
        turnState = v.state || 'idle';
        errorCode = '';
      } catch (e) {
        errorCode = codeOf(e);
      }
    })();
  });

  $effect(() => {
    const offDelta = Events.On('narration.delta', (e: any) => {
      streaming += e.data;
      scrollToEnd();
    });
    const offState = Events.On('turn.state', (e: any) => {
      turnState = e.data;
    });
    const offRoll = Events.On('turn.roll', (e: any) => {
      roll = e.data ?? '';
      scrollToEnd();
    });
    const offSpeaker = Events.On('turn.speaker', (e: any) => {
      speaker = e.data ?? '';
    });
    return () => {
      offDelta?.();
      offState?.();
      offRoll?.();
      offSpeaker?.();
    };
  });

  function scrollToEnd() {
    // Follow the stream, but only when already near the bottom, so scrolling back to reread
    // is not yanked away mid-sentence.
    if (!transcriptEl) return;
    const nearBottom =
      transcriptEl.scrollHeight - transcriptEl.scrollTop - transcriptEl.clientHeight < 120;
    if (nearBottom) {
      queueMicrotask(() => transcriptEl?.scrollTo({ top: transcriptEl.scrollHeight }));
    }
  }

  async function submit(event: Event) {
    event.preventDefault();
    const text = input.trim();
    if (!text || busy) return;

    // Show the player's line immediately; the backend records it before generating too.
    turns = [...turns, { role: 'player', content: text, id: `local-${Date.now()}` } as Turn];
    input = '';
    streaming = '';
    roll = '';
    speaker = '';
    errorCode = '';
    scrollToEnd();

    try {
      await SessionService.Submit(campaignId, text);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      // Reload rather than appending the streamed text: the backend is the authority on
      // what was actually persisted, including a partial reply kept after an abort.
      await refresh();
      streaming = '';
      // The roll stays on screen until the next submission, so it can be read after the
      // narration lands rather than vanishing with the stream.
    }
  }

  async function refresh() {
    try {
      const v = await SessionService.View(campaignId);
      view = v;
      turns = v.turns ?? [];
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function stop() {
    try {
      await SessionService.Abort(campaignId);
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function endScene() {
    if (!confirm(t('play.confirmEndScene'))) return;
    endingScene = true;
    sceneReport = null;
    showRecorded = false;
    errorCode = '';
    try {
      const report = await SessionService.EndScene(campaignId);
      sceneReport = report;
      view = report.view;
      turns = report.view.turns ?? [];
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      endingScene = false;
    }
  }

  // The turn carries its own speaker, so a reopened campaign still knows who said what.
  // Turns recorded before that was stored fall back to a neutral label.
  function speakerFor(turn: Turn): string {
    return turn.speaker || t('play.npc');
  }

  function onKeydown(e: KeyboardEvent) {
    // Enter sends, shift+enter breaks the line: a transcript entry is usually one action.
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      submit(e);
    }
  }
</script>

<section class="play">
  {#if view && !view.status.connected}
    <p class="banner">{view.status.errorCode ? tError(view.status.errorCode) : t('play.disconnected')}</p>
  {:else if view}
    <p class="model">{t('play.model', { model: view.status.model })}</p>
  {/if}

  {#if errorCode}
    <p class="error">{tError(errorCode)}</p>
  {/if}

  <div class="transcript" bind:this={transcriptEl}>
    {#if turns.length === 0 && !streaming}
      <p class="empty">{t('play.empty')}</p>
    {/if}

    {#each turns as turn (turn.id)}
      <article class="turn {turn.role}">
        <span class="who">
          {#if turn.role === 'player'}{t('play.you')}
          {:else if turn.role === 'npc'}{speakerFor(turn)}
          {:else}{t('play.narrator')}{/if}
        </span>
        <p>{turn.content}</p>
      </article>
    {/each}

    {#if roll}
      <div class="roll">
        <span class="who">{t('play.roll')}</span>
        <code>{roll}</code>
      </div>
    {/if}

    {#if streaming}
      <article class="turn narrator live">
        <span class="who">{speaker || t('play.narrator')}</span>
        <p>{streaming}</p>
      </article>
    {:else if turnState === 'thinking'}
      <p class="thinking">{roll ? t('play.narrating') : t('play.checking')}</p>
    {/if}
  </div>

  {#if endingScene}
    <p class="notice working">{t('play.endingScene')}</p>
  {:else if sceneReport}
    <div class="notice" class:bad={!!sceneReport.errorCode}>
      <span>
        {#if sceneReport.errorCode}
          {t('play.sceneEndedFailed')} {tError(sceneReport.errorCode)}
        {:else if (sceneReport.recorded ?? []).length === 0}
          {t('play.sceneEndedEmpty')}
        {:else}
          {t('play.sceneEnded', { n: (sceneReport.recorded ?? []).length })}
        {/if}
      </span>
      <div class="notice-actions">
        {#if (sceneReport.recorded ?? []).length > 0}
          <button class="link" onclick={() => (showRecorded = !showRecorded)}>
            {showRecorded ? t('play.hideRecorded') : t('play.showRecorded')}
          </button>
        {/if}
        <button class="link" onclick={() => (sceneReport = null)}>{t('play.dismiss')}</button>
      </div>
    </div>
    {#if showRecorded}
      <ul class="recorded">
        {#each sceneReport.recorded ?? [] as line, i (i)}
          <li>{line}</li>
        {/each}
      </ul>
    {/if}
  {/if}

  <form class="composer" onsubmit={submit}>
    <textarea
      bind:value={input}
      onkeydown={onKeydown}
      placeholder={t('play.placeholder')}
      rows="2"
      disabled={busy}
    ></textarea>
    <div class="controls">
      {#if busy}
        <button type="button" class="danger" onclick={stop}>{t('play.stop')}</button>
      {:else}
        <button type="submit" disabled={!input.trim()}>{t('play.send')}</button>
      {/if}
      <button type="button" class="ghost" onclick={endScene} disabled={busy}>
        {t('play.endScene')}
      </button>
    </div>
  </form>
  <p class="hint">{t('play.endSceneHint')}</p>

  <TimePasses {campaignId} onDone={refresh} />
</section>

<style>
  .play {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    block-size: 100%;
    max-inline-size: 48rem;
  }

  .banner {
    margin: 0;
    padding: 0.6rem 0.8rem;
    border: 1px solid color-mix(in srgb, var(--bad) 45%, var(--border));
    border-radius: 8px;
    font-size: 0.88rem;
    color: var(--bad);
  }

  .model { margin: 0; font-size: 0.78rem; color: var(--fg-faint); }
  .error { margin: 0; color: var(--bad); font-size: 0.9rem; }
  .hint { margin: 0; font-size: 0.78rem; color: var(--fg-faint); }
  .empty { margin: auto; color: var(--fg-muted); font-size: 0.92rem; text-align: center; }

  .transcript {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 1rem;
    min-block-size: 14rem;
    overflow-y: auto;
    padding: 1rem 1.1rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
    /* The transcript is for reading, so it must not be a window drag handle. */
    --wails-draggable: no-drag;
  }

  .turn { display: flex; flex-direction: column; gap: 0.2rem; }
  .turn p { margin: 0; line-height: 1.6; white-space: pre-wrap; }

  .who {
    font-size: 0.72rem;
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .turn.player p { color: var(--fg-muted); font-style: italic; }
  .turn.narrator p { color: var(--fg); }

  /* A soft cursor so it is obvious the text is still arriving. */
  .turn.live p::after {
    content: '▌';
    margin-inline-start: 0.15rem;
    color: var(--accent);
    animation: blink 1s steps(2, start) infinite;
  }

  @keyframes blink { to { visibility: hidden; } }

  .thinking { margin: 0; font-size: 0.88rem; color: var(--fg-faint); }

  /* The arithmetic, shown plainly: a tag system nobody can see is not worth having. */
  .roll {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    padding: 0.6rem 0.75rem;
    border: 1px solid color-mix(in srgb, var(--accent) 35%, var(--border));
    border-radius: 8px;
    background: var(--bg-input);
  }

  .roll code {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 0.82rem;
    color: var(--fg);
    overflow-x: auto;
  }

  .notice {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.75rem;
    padding: 0.55rem 0.8rem;
    border: 1px solid color-mix(in srgb, var(--accent) 35%, var(--border));
    border-radius: 8px;
    background: var(--bg-input);
    font-size: 0.88rem;
  }

  .notice.bad { border-color: color-mix(in srgb, var(--bad) 45%, var(--border)); color: var(--bad); }
  .notice.working { color: var(--fg-muted); }
  .notice-actions { display: flex; gap: 0.5rem; flex: none; }

  .notice button.link {
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg-muted);
    font: inherit;
    font-size: 0.82rem;
    text-decoration: underline;
    cursor: pointer;
  }

  .recorded {
    margin: 0;
    padding-inline-start: 1.1rem;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: 0.82rem;
    line-height: 1.5;
    color: var(--fg-muted);
  }

  .composer { display: flex; flex-direction: column; gap: 0.5rem; }

  textarea {
    inline-size: 100%;
    padding-block: 0.6rem;
    padding-inline: 0.75rem;
    border: 1px solid var(--border);
    border-radius: 9px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
    resize: vertical;
  }

  textarea:disabled { opacity: 0.6; }

  .controls { display: flex; gap: 0.5rem; }

  button {
    padding-block: 0.5rem;
    padding-inline: 1rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: var(--accent);
    color: var(--accent-fg);
    font: inherit;
    font-weight: 600;
    cursor: pointer;
  }

  button:disabled { opacity: 0.55; cursor: default; }
  button.ghost { background: transparent; border-color: var(--border); color: var(--fg); }
  button.danger { background: var(--bad); }
</style>
