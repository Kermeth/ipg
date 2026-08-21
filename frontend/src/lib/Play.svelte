<script lang="ts">
  import { Events } from '@wailsio/runtime';
  import { SessionService } from '../../bindings/ipg';
  import type { PlayView, SceneReport } from '../../bindings/ipg/models';
  import type { Turn } from '../../bindings/ipg/internal/store/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import TimePasses from './TimePasses.svelte';
  import Avatar from './Avatar.svelte';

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

  // "Let time pass" used to sit permanently under the composer, where it competed with the
  // thing the player actually types into. It is a deliberate act, so it gets a deliberate
  // reveal instead.
  let showTime = $state(false);

  // Who the next line is aimed at, by name. Empty means "let the router decide", which is
  // the behaviour that existed before and is still right most of the time.
  let addressing = $state('');

  const busy = $derived(turnState !== 'idle' || endingScene);

  // There is something to rewrite only once a reply has landed: a transcript ending in the
  // player's own line is still waiting for its answer.
  const canRetry = $derived(turns.length >= 2 && turns[turns.length - 1].role !== 'player');

  const cast = $derived(view?.cast ?? []);
  const player = $derived(cast.find((c) => c.kind === 'pc'));

  // Turns record a speaker's NAME, not their id, so drawing a face means resolving the name
  // back to a character. Matching is case-insensitive because the name was echoed by a model
  // at the time the turn was written.
  function castByName(name: string) {
    const wanted = name.trim().toLowerCase();
    if (!wanted) return undefined;
    return cast.find((c) => c.name.trim().toLowerCase() === wanted);
  }

  // Aim at someone by clicking their face. Clicking the same face again releases them,
  // so the control is its own undo.
  function aimAt(name: string) {
    if (!name) return;
    addressing = addressing.toLowerCase() === name.toLowerCase() ? '' : name;
  }

  // @Name in the text does the same thing for anyone who would rather not reach for the
  // mouse. Resolution happens here, where the cast list already is, so the backend has one
  // way of being told and not two. The mention stays in the sentence: it reads naturally in
  // the transcript, and stripping it would edit what the player said.
  function mentioned(text: string): string {
    const at = text.matchAll(/@([\p{L}\p{N}'\-]+(?:\s+[\p{L}\p{N}'\-]+)?)/gu);
    for (const m of at) {
      const whole = castByName(m[1]);
      if (whole && whole.kind !== 'pc') return whole.name;
      // "@Torvin the smith" should still find Torvin, so try the first word alone.
      const first = castByName(m[1].split(/\s+/)[0]);
      if (first && first.kind !== 'pc') return first.name;
    }
    return '';
  }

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

    // A face clicked beats an @mention: it is the more deliberate of the two.
    const target = addressing || mentioned(text);

    // Show the player's line immediately; the backend records it before generating too.
    turns = [...turns, { role: 'player', content: text, id: `local-${Date.now()}` } as Turn];
    input = '';
    addressing = '';
    streaming = '';
    roll = '';
    speaker = '';
    errorCode = '';
    scrollToEnd();

    try {
      await SessionService.Submit(campaignId, text, target);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      // Reload rather than appending the streamed text: the backend is the authority on
      // what was actually persisted, including a partial reply kept after an abort.
      await refresh();
      streaming = '';
      // The persisted turn now carries the outcome itself, so the transient copy would be a
      // second rendering of the same roll.
      roll = '';
    }
  }

  // Writing the last reply again. The engine keeps the outcome it already decided, so this
  // changes the prose and nothing else — it is not a way to fish for a better roll.
  async function retry() {
    if (busy || !canRetry) return;
    streaming = '';
    errorCode = '';
    sceneReport = null;
    try {
      await SessionService.Retry(campaignId);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      await refresh();
      streaming = '';
      roll = '';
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
    // The Narrator opens the next scene as part of this call, streaming over the same event
    // as any other reply — so the live line is cleared to receive it, and the old transcript
    // stays on screen until the new scene is ready to replace it.
    streaming = '';
    roll = '';
    speaker = '';
    try {
      const report = await SessionService.EndScene(campaignId);
      sceneReport = report;
      view = report.view;
      // The view is already scoped to the new scene, so this is where the transcript clears.
      turns = report.view.turns ?? [];
    } catch (e) {
      errorCode = codeOf(e);
      await refresh();
    } finally {
      endingScene = false;
      // Whatever streamed is now a persisted turn in the list above.
      streaming = '';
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
  <div class="topbar">
    {#if view && !view.status.connected}
      <p class="banner">{view.status.errorCode ? tError(view.status.errorCode) : t('play.disconnected')}</p>
    {:else if view}
      <p class="model">{t('play.model', { model: view.status.model })}</p>
    {/if}
    <button class="link" onclick={() => (showTime = !showTime)}>
      {showTime ? t('tick.hide') : t('tick.title')}
    </button>
  </div>

  {#if showTime}
    <TimePasses {campaignId} onDone={refresh} />
  {/if}

  {#if errorCode}
    <p class="error">{tError(errorCode)}</p>
  {/if}

  <div class="transcript" bind:this={transcriptEl}>
    {#if turns.length === 0 && !streaming}
      <p class="empty">{t('play.empty')}</p>
    {/if}

    {#each turns as turn (turn.id)}
      {@const who = turn.role === 'npc' ? castByName(turn.speaker) : turn.role === 'player' ? player : undefined}
      <article class="turn {turn.role}">
        <Avatar
          characterId={who?.id ?? ''}
          version={who?.portraitVersion ?? 0}
          name={who?.name ?? (turn.role === 'npc' ? speakerFor(turn) : '')}
          narrator={turn.role !== 'player' && turn.role !== 'npc'}
          onclick={turn.role === 'npc' && who ? () => aimAt(who.name) : undefined}
        />
        <div class="body">
          <span class="who">
            {#if turn.role === 'player'}{t('play.you')}
            {:else if turn.role === 'npc'}{speakerFor(turn)}
            {:else}{t('play.narrator')}{/if}
          </span>
          {#if turn.outcome}
            <!-- The arithmetic stays attached to the reply it produced, so it is still there
                 when the campaign is reopened rather than living only in the live event. -->
            <code class="outcome">{turn.outcome}</code>
          {/if}
          <p>{turn.content}</p>
        </div>
      </article>
    {/each}

    {#if roll}
      <div class="roll">
        <span class="who">{t('play.roll')}</span>
        <code>{roll}</code>
      </div>
    {/if}

    {#if streaming}
      {@const live = speaker ? castByName(speaker) : undefined}
      <article class="turn narrator live">
        <Avatar
          characterId={live?.id ?? ''}
          version={live?.portraitVersion ?? 0}
          name={live?.name ?? speaker}
          narrator={!speaker}
        />
        <div class="body">
          <span class="who">{speaker || t('play.narrator')}</span>
          <p>{streaming}</p>
        </div>
      </article>
    {:else if turnState === 'thinking'}
      <p class="thinking">{roll ? t('play.narrating') : t('play.checking')}</p>
    {/if}
  </div>

  {#if endingScene}
    <p class="notice working">{streaming ? t('play.openingScene') : t('play.endingScene')}</p>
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
      {#if sceneReport.openErrorCode}
        <!-- The scene that ended was handled; the one that began has no opening. A separate
             failure with a separate consequence, so it gets its own line. -->
        <span class="forgotten">{t('play.sceneNotOpened')}</span>
      {/if}
      {#if (sceneReport.forgotten ?? []).length > 0}
        <!-- Characters the story invented and did not keep. Said out loud, because a face
             quietly disappearing from the cast reads as a bug. -->
        <span class="forgotten">
          {t('play.forgotten', { names: (sceneReport.forgotten ?? []).join(', ') })}
        </span>
      {/if}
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

  {#if addressing}
    {@const who = castByName(addressing)}
    <div class="addressing">
      <Avatar
        characterId={who?.id ?? ''}
        version={who?.portraitVersion ?? 0}
        name={addressing}
        size="sm"
      />
      <span>{t('play.addressing', { name: addressing })}</span>
      <button class="link" onclick={() => (addressing = '')}>{t('play.addressingClear')}</button>
    </div>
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
      <button
        type="button"
        class="ghost"
        onclick={retry}
        disabled={busy || !canRetry}
        title={t('play.retryHint')}
      >
        {t('play.retry')}
      </button>
      <button type="button" class="ghost" onclick={endScene} disabled={busy}>
        {t('play.endScene')}
      </button>
    </div>
  </form>
  <p class="hint">{t('play.endSceneHint')}</p>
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

  .topbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
  }
  .topbar .banner { flex: 1; }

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

  /* Face beside the words: the avatar column is fixed, the body takes the rest. minmax(0,1fr)
     rather than 1fr so a long unbroken word cannot push the column wider than the panel. */
  .turn {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    align-items: start;
    gap: 0.7rem;
  }
  .body { display: flex; flex-direction: column; gap: 0.2rem; min-inline-size: 0; }
  .turn p { margin: 0; line-height: 1.6; white-space: pre-wrap; overflow-wrap: anywhere; }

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

  .outcome {
    align-self: flex-start;
    font-size: 0.78rem;
    color: color-mix(in srgb, var(--accent) 70%, var(--fg-muted));
  }

  .forgotten { color: var(--fg-faint); font-size: 0.82rem; font-style: italic; }

  .addressing {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 0.85rem;
    color: var(--fg-muted);
  }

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

  /* Shared by the scene-report actions and the "let time pass" toggle in the top bar. */
  button.link {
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
