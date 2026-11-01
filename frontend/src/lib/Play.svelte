<script lang="ts">
  import { Events } from '@wailsio/runtime';
  import { PlaceService, SessionService } from '../../bindings/ipg/internal/app';
  import type { PlayView, SceneReport } from '../../bindings/ipg/internal/app/models';
  // Aliased: the transcript row and the component that draws it would otherwise share a
  // name, and the markup is where the plain one reads best.
  import type { Turn as TurnRow } from '../../bindings/ipg/internal/store/models';
  import type { Detail } from '../../bindings/ipg/internal/rules/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import TimePasses from './TimePasses.svelte';
  import Avatar from './Avatar.svelte';
  import Roll from './Roll.svelte';
  import Turn from './Turn.svelte';
  import StateRail from './StateRail.svelte';
  import SceneReview from './SceneReview.svelte';
  import RollPrompt from './RollPrompt.svelte';

  let {
    campaignId,
    // Switching to the world tab, which is where a continuity note is acted on. Owned by
    // App.svelte, which holds the tab state; the review panel only knows it can ask.
    onOpenWorld = undefined,
  }: { campaignId: string; onOpenWorld?: (() => void) | undefined } = $props();

  let view = $state<PlayView | null>(null);
  let turns = $state<TurnRow[]>([]);
  let input = $state('');
  let errorCode = $state('');

  // Narration arrives token by token over an event rather than as a return value, so the
  // first words appear while the rest is still generating.
  let streaming = $state('');
  let turnState = $state('idle');
  // Which part of the turn is running. The queue's own state says only "busy", which was the
  // same word for a one-second route, a six-second check and a fifteen-second scene end.
  let stage = $state('');
  // The roll arrives before narration begins, so the player sees the arithmetic first and
  // the prose describes a result they already know is honest. It arrives as a structure
  // rather than a line of text: which side each modifier came from is the part worth seeing.
  let roll = $state<Detail | null>(null);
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

  // Bumped when a scene ends, which is when the chronicler's suggestions appear. The review
  // panel watches it to unfold itself exactly then, and the proposals list to refetch.
  let reviewRevision = $state(0);

  // The mechanical state beside the prose. Open by default: the whole point of building it
  // was that tags, dispositions and the scene itself were invisible from the play screen, and
  // a panel nobody discovers fixes nothing.
  let showRail = $state(true);

  // Who the next line is aimed at, by name. Empty means "let the router decide", which is
  // the behaviour that existed before and is still right most of the time.
  let addressing = $state('');

  // Something is generating. This is the queue's own state, and it is what the Stop button
  // keys on: Abort cancels a generation, and offering it when nothing is running is a control
  // that does nothing.
  const generating = $derived(turnState !== 'idle' || endingScene);
  // The check this beat is waiting on, or null. It rides on the view rather than being fetched,
  // so it is restored on a reload exactly as it is set by an event — which is what makes a
  // question survive the app being closed.
  const pending = $derived(view?.pending ?? null);
  const waitingRoll = $derived(pending?.waiting === true);
  // Nothing may be typed, retried, edited or ended while a beat is unfinished — whether it is
  // unfinished because the model is working or because the player has not answered yet. The
  // backend refuses both with codes of its own; this is so the screen does not offer what the
  // backend is about to refuse.
  const busy = $derived(generating || waitingRoll);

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
        // Opening a campaign used to land at the top of the transcript, so the first thing
        // the player saw was the oldest thing in the scene. scrollToEnd only follows when
        // already near the bottom, and a container that has not rendered yet is at zero with
        // a clientHeight of zero — near the bottom by that measure only by accident.
        jumpToEnd();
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
      // Every campaign's queue reports over one event, so a card being read elsewhere used to
      // put "Thinking…" on this screen. Honest about the model, wrong about this campaign.
      if (e.data?.campaignId !== campaignId) return;
      turnState = e.data.state ?? 'idle';
      // Nothing is running, so nothing is a stage. Clearing here rather than in Go covers
      // aborts and failures too: whatever went wrong, the queue always reaches idle.
      if (turnState === 'idle') stage = '';
    });
    const offStage = Events.On('turn.stage', (e: any) => {
      if (e.data?.campaignId !== campaignId) return;
      stage = e.data.stage ?? '';
    });
    const offRoll = Events.On('turn.roll', (e: any) => {
      // Empty means there is nothing to show — an ordinary turn, or a check that could not
      // be resolved. A blob that will not parse is treated the same way: the prose is still
      // coming, and a broken roll box would be the only thing on screen while it does.
      roll = parseRoll(e.data);
      scrollToEnd();
    });
    const offPending = Events.On('turn.pending', (e: any) => {
      // Addressed to one campaign, like turn.state and turn.stage — a roll prompt appearing on
      // a screen that was not waiting for anything is the same defect as "Thinking…" doing it.
      if (e.data?.campaignId !== campaignId) return;
      // The panel is rendered from the view, not from this event, so a reload and an event
      // reach exactly the same state. This only says the view is stale.
      refresh();
    });
    const offSpeaker = Events.On('turn.speaker', (e: any) => {
      const next = e.data ?? '';
      // One submission can now produce two replies: the world answers, and then one of the
      // people standing in it does. They arrive over the same token stream, so the change of
      // speaker is the only seam there is — and without acting on it the character's first
      // words appear glued to the end of the Narrator's paragraph, wearing the Narrator's name
      // and the Narrator's colours, which is exactly the thing the split exists to stop.
      //
      // The row pushed here is provisional: the refresh after Submit replaces the whole
      // transcript with what was actually persisted, so this only has to be right for the few
      // seconds the second reply is generating.
      if (next !== speaker && streaming.trim()) {
        turns = [
          ...turns,
          {
            role: speaker ? 'npc' : 'narrator',
            speaker,
            content: streaming.trim(),
            id: `local-${Date.now()}`,
          } as TurnRow,
        ];
        streaming = '';
      }
      speaker = next;
      scrollToEnd();
    });
    return () => {
      offDelta?.();
      offState?.();
      offStage?.();
      offRoll?.();
      offPending?.();
      offSpeaker?.();
    };
  });

  function parseRoll(data: unknown): Detail | null {
    if (typeof data !== 'string' || data === '') return null;
    try {
      return JSON.parse(data) as Detail;
    } catch {
      return null;
    }
  }

  // Unconditional, for the moments where "keep following" is not the question: arriving at a
  // campaign, and arriving at the scene a scene end just opened.
  function jumpToEnd() {
    requestAnimationFrame(() => {
      requestAnimationFrame(() => transcriptEl?.scrollTo({ top: transcriptEl.scrollHeight }));
    });
  }

  let scrollQueued = false;

  function scrollToEnd() {
    // Follow the stream, but only when already near the bottom, so scrolling back to reread
    // is not yanked away mid-sentence.
    //
    // Coalesced to ONE measurement per frame. This is called on every narration.delta, and
    // reading scrollHeight/scrollTop/clientHeight forces the browser to flush layout on a
    // container holding the whole scene — so at token rate it was laying out the transcript
    // tens of times a second to answer a question that can only change once per frame.
    // queueMicrotask did not help: the measurement above it had already forced the layout.
    //
    // Measuring inside the frame instead of before it means the chunk that triggered this is
    // already in the DOM, so scrollHeight includes it. That moves the reading by one chunk's
    // height against a 120px threshold, and in the direction of what the player can actually
    // see; only a single frame adding more than 120px at once would read differently, which is
    // a chunk far larger than this stream produces.
    if (!transcriptEl || scrollQueued) return;
    scrollQueued = true;
    requestAnimationFrame(() => {
      scrollQueued = false;
      if (!transcriptEl) return;
      const nearBottom =
        transcriptEl.scrollHeight - transcriptEl.scrollTop - transcriptEl.clientHeight < 120;
      if (nearBottom) transcriptEl.scrollTo({ top: transcriptEl.scrollHeight });
    });
  }

  async function submit(event: Event) {
    event.preventDefault();
    const text = input.trim();
    if (!text || busy) return;

    // A face clicked beats an @mention: it is the more deliberate of the two.
    const target = addressing || mentioned(text);

    // Show the player's line immediately; the backend records it before generating too.
    turns = [...turns, { role: 'player', content: text, id: `local-${Date.now()}` } as TurnRow];
    input = '';
    addressing = '';
    streaming = '';
    roll = null;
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
      // The persisted turn now carries the roll itself, so the transient copy would be a
      // second rendering of the same arithmetic.
      roll = null;
    }
  }

  // Answering the question. The dice were settled the moment it was asked — they come from
  // (seed, at_turn) and at_turn is on the row — so this cannot change the outcome, only
  // whether the character goes through with it. The rest of the beat runs on the way back:
  // the Director presses, the Narrator writes, somebody may answer.
  async function makeRoll() {
    if (generating) return;
    streaming = '';
    speaker = '';
    errorCode = '';
    try {
      await SessionService.Roll(campaignId);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      // The backend is the authority on what was persisted, and it has already cleared the
      // pending row — so this is what takes the panel off screen as well as reloading the
      // transcript.
      await refresh();
      streaming = '';
      // The persisted turn carries the roll itself now, so the transient copy would be a
      // second rendering of the same arithmetic.
      roll = null;
    }
  }

  // Backing out. Not a cancel: the line is already in the transcript and the world has been
  // standing still since it was typed, so what comes back is a beat in which the character
  // thinks better of it — and the world still gets its move.
  async function withdraw() {
    if (generating) return;
    streaming = '';
    speaker = '';
    errorCode = '';
    roll = null;
    try {
      await SessionService.Decline(campaignId);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      await refresh();
      streaming = '';
    }
  }

  // Writing the last reply again. The engine keeps the outcome it already decided, so this
  // changes the prose and nothing else — it is not a way to fish for a better roll.
  async function retry() {
    if (busy || !canRetry) return;
    streaming = '';
    // Cleared for the same reason submit clears it: a narrated beat can end with somebody's
    // name still on the live line, and the backend only announces a speaker when there is one
    // to announce. Left over, it would draw the rewritten narration under their face.
    speaker = '';
    errorCode = '';
    sceneReport = null;
    try {
      await SessionService.Retry(campaignId);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      await refresh();
      streaming = '';
      roll = null;
    }
  }

  // Fixing what the model wrote. The transcript is what the next prompt's history is read
  // from, so a corrected line is a corrected premise — which is the point. Nothing the engine
  // decided moves: the roll, the beat and the turn counter all stay exactly as they were.
  async function editTurn(id: string, text: string) {
    errorCode = '';
    try {
      await SessionService.EditTurn(campaignId, id, text);
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
  }

  async function removeTurn(id: string) {
    errorCode = '';
    try {
      await SessionService.RemoveTurn(campaignId, id);
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
  }

  // Travel is a player action with no model call in it: the scene moves, a system line lands
  // in the transcript, and the Narrator reads it as history on the next turn like anything
  // else that happened.
  async function travel(placeId: string) {
    if (busy) return;
    errorCode = '';
    try {
      await PlaceService.Travel(campaignId, placeId);
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
    jumpToEnd();
  }

  // Correcting who the engine thinks is in the room. Presence is approximated from the
  // transcript, which goes on naming somebody for the rest of the scene after they have left
  // it — so the rail keeps them, the Narrator keeps being pressed with what they want, and
  // the referee keeps being able to roll against them.
  //
  // Nothing is written to the transcript for it, unlike travel: this is a correction to what
  // the engine believes, not an event in the story. Refused while a turn is in flight, which
  // arrives as ERR_BUSY.
  async function setPresence(entityId: string, here: boolean) {
    if (busy) return;
    errorCode = '';
    try {
      await SessionService.SetPresence(campaignId, entityId, here);
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
  }

  // Overriding how hard the world may press in this scene. Go picks a pace at every scene open
  // from the rhythm of the ones behind it, which cannot know what the player is in the mood
  // for. Unlike travel and presence this is not refused mid-turn: the pace is read once at the
  // top of the Director's call, so a change that lands a moment later costs one beat's allowed
  // set rather than leaving the beat and the rail describing two different scenes.
  async function setPace(pace: string) {
    errorCode = '';
    try {
      await SessionService.SetScenePace(campaignId, pace);
    } catch (e) {
      errorCode = codeOf(e);
    }
    await refresh();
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
    roll = null;
    speaker = '';
    try {
      const report = await SessionService.EndScene(campaignId);
      sceneReport = report;
      view = report.view;
      // The view is already scoped to the new scene, so this is where the transcript clears.
      turns = report.view.turns ?? [];
      // Whatever the chronicler proposed is in that view's counts already; this is what opens
      // the panel on it rather than leaving the player to find the badge.
      reviewRevision += 1;
      jumpToEnd();
    } catch (e) {
      errorCode = codeOf(e);
      await refresh();
    } finally {
      endingScene = false;
      // Whatever streamed is now a persisted turn in the list above.
      streaming = '';
    }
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
  <div class="column">
  <div class="topbar">
    {#if view && !view.status.connected}
      <p class="banner">{view.status.errorCode ? tError(view.status.errorCode) : t('play.disconnected')}</p>
    {:else if view}
      <p class="model">{t('play.model', { model: view.status.model })}</p>
    {/if}
    <button class="link" onclick={() => (showTime = !showTime)}>
      {showTime ? t('tick.hide') : t('tick.title')}
    </button>
    <button class="link" onclick={() => (showRail = !showRail)}>
      {showRail ? t('rail.hide') : t('rail.show')}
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

    {#each turns as turn, i (turn.id)}
      {@const who = turn.role === 'npc' ? castByName(turn.speaker) : turn.role === 'player' ? player : undefined}
      <Turn
        role={turn.role}
        speaker={turn.speaker}
        {who}
        content={turn.content}
        roll={turn.roll ?? null}
        outcome={turn.outcome}
        editable={!busy && !turn.id.startsWith('local-')}
        onAim={aimAt}
        onEdit={(text) => editTurn(turn.id, text)}
        onRemove={() => removeTurn(turn.id)}
        onRetry={i === turns.length - 1 && canRetry ? retry : undefined}
      />
    {/each}

    {#if roll}
      <Roll detail={roll} live />
    {/if}

    {#if streaming}
      {@const who = speaker ? castByName(speaker) : undefined}
      <Turn role={speaker ? 'npc' : 'narrator'} {speaker} {who} content={streaming} live />
    {:else if turnState === 'thinking'}
      <!-- Named by the backend, worded here. A guess from what had already arrived said
           "Rolling…" through routing, the check, the Director and the first seconds of
           narration alike. -->
      <p class="thinking">{stage ? t(`play.stage.${stage}`) : t('play.thinking')}</p>
    {/if}
  </div>

  {#if endingScene}
    <p class="notice working">
      {stage === 'opening' || streaming ? t('play.openingScene') : t('play.endingScene')}
    </p>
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

  <SceneReview
    {campaignId}
    proposals={view?.review?.proposals ?? 0}
    contradictions={view?.review?.contradictions ?? 0}
    revision={reviewRevision}
    onChange={refresh}
    {onOpenWorld}
  />

  {#if pending && waitingRoll}
    <RollPrompt {pending} busy={generating} onroll={makeRoll} onwithdraw={withdraw} />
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
      {#if generating}
        <button type="button" class="danger" onclick={stop}>{t('play.stop')}</button>
      {:else}
        <button type="submit" disabled={!input.trim() || waitingRoll}>{t('play.send')}</button>
      {/if}
      <button type="button" class="ghost" onclick={endScene} disabled={busy}>
        {t('play.endScene')}
      </button>
    </div>
  </form>
  <p class="hint">{t('play.endSceneHint')}</p>
  </div>

  {#if showRail && view}
    <StateRail
      cast={cast}
      scene={view.scene}
      turnCounter={view.campaign.turnCounter}
      place={view.place}
      plan={view.plan}
      knownPlaces={view.knownPlaces ?? []}
      onAim={aimAt}
      onTravel={travel}
      onPresence={setPresence}
      paces={view.paces ?? []}
      onPace={setPace}
      coming={view.coming ?? []}
    />
  {/if}
</section>

<style>
  /* Prose on the left, the engine on the right. The transcript keeps its reading width; the
     rail is what the page grew by, so a screen too narrow for both drops it rather than
     squeezing the words. */
  .play {
    display: flex;
    gap: 0.9rem;
    block-size: 100%;
    max-inline-size: 66.5rem;
  }

  .column {
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    min-inline-size: 0;
    max-inline-size: 48rem;
  }

  @media (max-inline-size: 62rem) {
    .play :global(aside.rail) { display: none; }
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
  /* The empty transcript is centred in the panel rather than set flush. */
  .empty { margin: auto; text-align: center; }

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

  .thinking { margin: 0; font-size: 0.88rem; color: var(--fg-faint); }

  .forgotten { color: var(--fg-faint); font-size: 0.82rem; font-style: italic; }

  .addressing {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 0.85rem;
    color: var(--fg-muted);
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
