<script lang="ts">
  import { capturing } from './capture.svelte';
  import { tick } from 'svelte';
  import { Events } from '@wailsio/runtime';
  import { ArcService, CharacterService, ChatService } from '../../bindings/ipg/internal/app';
  import type { ChatView, CastEntry, DiceRolled, NewPlace, SceneEntry, SceneStarted, SearchHit } from '../../bindings/ipg/internal/app/models';
  import type { Result as DiceResult } from '../../bindings/ipg/internal/dice/models';
  import DiceThrow from './DiceThrow.svelte';
  import ShortcutsHelp from './ShortcutsHelp.svelte';
  import StorySearch from './StorySearch.svelte';
  import { shortcutOf, withKey } from './shortcuts';
  import type { Message as StoredMessage } from '../../bindings/ipg/internal/store/models';
  import Message from './Message.svelte';
  import Stage from './Stage.svelte';
  import DraftCast from './DraftCast.svelte';
  import { mentioned, personLabel } from './people';
  import PromptPreview from './PromptPreview.svelte';
  import SceneBar from './SceneBar.svelte';
  import SceneTrail from './SceneTrail.svelte';
  import SceneRecap from './SceneRecap.svelte';
  import ChatRail from './ChatRail.svelte';
  import TurnPanels from './TurnPanels.svelte';
  import BeginPanel from './BeginPanel.svelte';
  import { recheck } from './connection.svelte';
  import type { TrackerView } from '../../bindings/ipg/internal/app/models';
  import { ROLL_PREFIX, bandOf, hidePartialMarker, rollCommand, rollText } from './dice';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import ErrorDetail from './ErrorDetail.svelte';
  import { lastModelError } from './lasterror.svelte';
  import { colourOf } from './colours.svelte';
  import { loadDraft, saveDraft } from './drafts';
  import { keepTyped } from './kepttext';
  import FirstTips from './FirstTips.svelte';
  import MoveOffer from './MoveOffer.svelte';
  import { offerFor } from './moveoffer';

  let { worldId }: { worldId: string } = $props();

  const NARRATOR = 'narrator';

  let view = $state<ChatView | null>(null);
  let qstate = $state('idle');
  let stage = $state('');
  let live = $state<{ speakerId: string; speakerName: string; text: string; reasoning: string } | null>(null);
  // The player's line from the moment it is sent until Send returns the transcript holding it:
  // Send answers only once the reply is written, so without this the line would appear after it.
  let sent = $state<string | null>(null);
  // True while the model writes the player's turn into the composer.
  let impersonating = $state(false);
  let previewing = $state(false);
  let searching = $state(false);
  let searchQuery = $state('');
  // Past this width the stage moves into a column beside the story, which then keeps a
  // readable width with the composer under it.
  const SIDE_STAGE_AT = 1500;
  let windowWidth = $state(window.innerWidth);
  const sideStage = $derived(windowWidth >= SIDE_STAGE_AT);
  // The trackers, summarised in the rail; the Trackers tab has the rest and the editing.
  let trackers = $state<TrackerView | null>(null);
  // Whether the manual roll popover is open.
  let rolling = $state(false);
  // True while the background tracker pass runs; it never locks the composer.
  let tracking = $state(false);
  // Places just added to the map from lore, shown briefly.
  let mapNote = $state('');
  // Who joined the cast from the lore this turn, shown for a moment like the map's note.
  let castNote = $state('');
  let castNoteTimer: ReturnType<typeof setTimeout> | undefined;
  let mapNoteTimer: ReturnType<typeof setTimeout> | undefined;
  // Which background work it is: the tracker pass or memory.
  let bgStage = $state('');
  // Unsent text outlives this screen (drafts.ts). The chat is made anew for each world.
  // svelte-ignore state_referenced_locally
  let text = $state(loadDraft(worldId));
  $effect(() => saveDraft(worldId, text));
  // What "Write for me" wrote over, to put back, and its last draft. Kept like the text itself:
  // the draft arrives in the composer even if the player leaves this screen meanwhile.
  // svelte-ignore state_referenced_locally
  let typedBefore = $state(loadDraft(worldId + '.typed'));
  $effect(() => saveDraft(worldId + '.typed', typedBefore));
  let drafted = '';
  // A deleted message is only hidden at first, while Undo is offered: Go deletes it when the
  // time is up or something else is asked of the story. Until then nothing that read it
  // (trackers, memory, the map) has been touched, so Undo loses nothing.
  const UNDO_MS = 8000;
  let removing = $state<string | null>(null);
  let removeTimer: ReturnType<typeof setTimeout> | undefined;
  let removal: Promise<boolean> | null = null;
  // Who the next message is addressed to: a character id, NARRATOR, or '' to let the app pick.
  let addressee = $state('');
  let errorCode = $state('');
  // The message somebody is being added to the cast from, or '' when the panel is closed.
  let casting = $state('');
  // Who the card being drafted is for, when the chat offered them (cast.recurring).
  let castingWho = $state('');
  // The memory suggestion the card being drafted is for (cast.recurring), and whether the
  // story knows them only by a role.
  let castingSuggestion = $state('');
  let castingRoleOnly = $state(false);
  // Somebody with no card who keeps coming up: offered once, until acted on or dismissed. A
  // role-only person has no name: they are role at place.
  let recurring = $state<{
    suggestionId: string;
    name: string;
    role: string;
    place: string;
    messageId: string;
    scenes: number;
  } | null>(null);
  let scroller: HTMLElement | undefined = $state();

  const busy = $derived(qstate !== 'idle' || (view?.busy ?? false));
  // The view carries only the latest messages; older pages load as the user scrolls up.
  let older = $state<StoredMessage[]>([]);
  let olderMore = $state(false);
  let loadingOlder = $state(false);
  const latest = $derived(view?.messages ?? []);
  const messages = $derived.by(() => {
    const first = latest[0]?.idx;
    const all = first === undefined ? older : [...older.filter((m) => m.idx < first), ...latest];
    return all.filter((m) => m.id !== removing);
  });
  const hasOlder = $derived(older.length ? olderMore : (view?.hasOlder ?? false));

  // The chat shows the open scene only. A past scene opens from the trail in the reader, which
  // takes the transcript's place, read-only, until Back (or Esc, or a new scene).
  let reading = $state<SceneEntry | null>(null);
  let readMsgs = $state<StoredMessage[]>([]);
  let readLoading = $state(false);
  // True when the scene is longer than the reader loads; its first lines are left out.
  let readCut = $state(false);
  // Bumped when the trail should reload: a scene began, memory wrote a summary.
  let trailVersion = $state(0);
  // Whether the "Previously" card at the top of a scene is opened out.
  let previousOpen = $state(false);
  const READ_PAGES = 5;
  const READ_PAGE = 200;
  const shown = $derived(reading ? readMsgs : messages);
  const previous = $derived(view?.previous ?? null);

  /** Opens a past scene to read, at its start or at the message with index at. */
  async function openReading(s: SceneEntry, at: SearchHit | null = null) {
    reading = s;
    readMsgs = [];
    readCut = false;
    readLoading = true;
    try {
      const out: StoredMessage[] = [];
      let before = Number.MAX_SAFE_INTEGER;
      let more = true;
      for (let i = 0; more && (i < READ_PAGES || (at && before > at.idx)); i++) {
        const page = await ChatService.Older(worldId, s.id, before, READ_PAGE);
        const got = page.messages ?? [];
        out.unshift(...got);
        more = page.hasOlder && got.length > 0;
        if (got.length) before = got[0].idx;
      }
      if (reading?.id !== s.id) return;
      readMsgs = out;
      readCut = more;
      await tick();
      if (at) showMessage(at.messageId);
      else scroller?.scrollTo({ top: 0 });
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      readLoading = false;
    }
  }

  function showMessage(id: string) {
    const el = scroller?.querySelector(`[data-message="${CSS.escape(id)}"]`);
    el?.scrollIntoView({ block: 'center' });
    el?.animate([{ backgroundColor: 'color-mix(in srgb, var(--accent) 35%, transparent)' }, {}], { duration: 2500 });
  }

  /** Goes to a line the search found: in the open scene, paging back to it, or in the reader. */
  async function goTo(hit: SearchHit, scene: SceneEntry) {
    searching = false;
    if (!scene.open) return openReading(scene, hit);
    reading = null;
    readMsgs = [];
    await tick();
    while (hasOlder && !messages.some((m) => m.id === hit.messageId)) {
      // The scroll may be loading a page of its own.
      if (loadingOlder) {
        await new Promise((r) => setTimeout(r, 30));
        continue;
      }
      const count = messages.length;
      await loadOlder();
      if (messages.length === count) break;
    }
    await tick();
    showMessage(hit.messageId);
  }

  async function openSearch() {
    if (await finishRemoval()) searching = true;
  }

  function closeReading() {
    if (!reading) return;
    reading = null;
    readMsgs = [];
    scrollToEnd();
  }
  const cast = $derived(view?.cast ?? []);
  const npcs = $derived(cast.filter((c) => !c.isPlayer));
  const present = $derived(npcs.filter((c) => c.present));
  // Who steps forward on the stage: the reply being written, else the last thing said if a
  // character said it (the narrator and the player bring nobody forward).
  const stageSpeaker = $derived.by(() => {
    if (live) return live.speakerId;
    for (let i = messages.length - 1; i >= 0; i--) {
      const m = messages[i];
      if (m.role === 'system' || m.hidden) continue;
      return m.role === 'character' ? m.speakerId : '';
    }
    return '';
  });
  // The composer starts at one line and grows with what is typed, up to a cap (then scrolls),
  // so an empty one leaves the story the height.
  let composer: HTMLTextAreaElement | undefined = $state();
  $effect(() => {
    void text;
    const el = composer;
    if (!el) return;
    el.style.height = 'auto';
    el.style.height = `${Math.min(el.scrollHeight + 2, 200)}px`;
  });

  const byId = $derived(new Map(cast.map((c) => [c.id, c])));
  // Who a narrator's quotes may belong to: the cast but the player, whom the narrator names
  // mostly as the one spoken to.
  const voices = $derived(cast.filter((c) => !c.isPlayer).map((c) => ({ name: c.name, colour: colourOf(c) })));
  const player = $derived(cast.find((c) => c.isPlayer));
  const pending = $derived(view?.pending ?? null);
  // Earned tags the arc pass offers the player: nothing changes until they answer.
  const offers = $derived(view?.offers ?? []);

  async function answerOffer(id: string, accept: boolean) {
    errorCode = '';
    try {
      if (accept) await ArcService.Accept(worldId, id);
      else await ArcService.Decline(worldId, id);
      await refresh();
    } catch (e) {
      errorCode = codeOf(e);
    }
  }
  // Where the player's words lead: a place on the map, or a new one to add to it. A message that
  // goes somewhere is asked about when it is sent, never while it is written: taking an offer
  // made meanwhile sent half a sentence. One already sent keeps an offer until dismissed.
  let asked = $state<string | null>(null);
  // The question stands while the words it is about do.
  const question = $derived(
    asked !== null && asked === text && !busy && sent === null && !pending ? offerIn(resolveMention(text.trim()).body) : null,
  );
  let offerBar = $state<ReturnType<typeof MoveOffer>>();
  // The message whose offer was dismissed.
  let stayed = $state('');
  function offerIn(words: string) {
    if (!view?.location) return null;
    return offerFor(words, view.destinations ?? [], {
      here: view.location.name,
      player: player?.name,
      others: npcs.map((c) => c.name),
      mentioned: view.mentioned ?? [],
      story: latest.filter((m) => m.role !== 'player' && m.role !== 'system').map((m) => m.content),
    });
  }
  const lastLine = $derived([...latest].reverse().find((m) => m.role === 'player' && m.id !== removing));
  const move = $derived.by(() => {
    if (question) return question;
    if (busy || sent !== null || pending || text.trim()) return null;
    return lastLine && stayed !== lastLine.id ? offerIn(lastLine.content) : null;
  });

  /** Back to the message as it was written, nothing sent. */
  function keepWriting() {
    asked = null;
    composer?.focus();
  }

  /** Goes to the place offered, added to the map first when it is new: a message waiting to be
   *  sent is the last thing said here. */
  async function goOffered(companions: string[], fresh: NewPlace | null) {
    if (!move) return;
    const id = move.place?.id ?? '';
    const go = (line: string) => {
      if (fresh) return ChatService.GoToNewPlace(worldId, line, fresh, companions);
      return line ? ChatService.SendAndTravel(worldId, line, id, companions) : ChatService.Travel(worldId, id, companions);
    };
    let ok: boolean;
    if (question) {
      composer?.focus();
      const { body } = resolveMention(text.trim());
      ok = await deliver(body, () => go(body), true);
    } else {
      ok = await tryAct(() => go(''));
    }
    if (ok) await act(() => ChatService.Send(worldId, '', NARRATOR));
  }
  const states = $derived(new Map((trackers?.characters ?? []).map((c) => [c.id, c.state])));

  // The player's dice, thrown on screen as Go rolls them; n keys each throw.
  let thrown = $state<{ n: number; result: DiceResult } | null>(null);

  // A new scene's title card, up for a few seconds from the moment Go starts the scene.
  let titleCard = $state<SceneStarted | null>(null);
  let titleTimer: ReturnType<typeof setTimeout> | undefined;
  const TITLE_MS = 4500;
  function dismissTitle() {
    clearTimeout(titleTimer);
    titleCard = null;
  }

  $effect(() => {
    const id = worldId;
    dismissTitle();
    thrown = null;
    reading = null;
    readMsgs = [];
    previousOpen = false;
    void refresh(id);
    void refreshTrackers(id);
    const offState = Events.On('chat.state', (e: any) => {
      const d = e.data;
      if (!d || d.worldId !== id) return;
      if (d.background) {
        tracking = d.state !== 'idle';
        if (d.stage) bgStage = d.stage;
        return;
      }
      qstate = d.state ?? 'idle';
      if (d.stage) stage = d.stage;
      if (qstate === 'idle') {
        stage = '';
        live = null;
      }
    });
    const offStream = Events.On('chat.stream', (e: any) => {
      const d = e.data;
      if (!d || d.worldId !== id) return;
      if (d.impersonate) {
        // Written for the player: it goes into the composer, not the transcript.
        if (d.reset) text = '';
        else if (d.chunk && !d.reasoning) text += d.chunk;
        return;
      }
      if (d.reset || !live) live = { speakerId: d.speakerId, speakerName: d.speakerName, text: '', reasoning: '' };
      if (d.chunk) {
        if (d.reasoning) live.reasoning += d.chunk;
        else live.text += d.chunk;
      }
      if (nearBottom()) scrollToEnd();
    });
    const offMap = Events.On('map.updated', (e: any) => {
      const d = e.data;
      if (d?.worldId !== id) return;
      if (d.added?.length) {
        mapNote = t('map.added', { names: d.added.join(', ') });
        clearTimeout(mapNoteTimer);
        mapNoteTimer = setTimeout(() => (mapNote = ''), 8000);
      }
      if (qstate === 'idle') void refresh(id);
    });
    const offJoined = Events.On('cast.joined', (e: any) => {
      const d = e.data;
      if (d?.worldId !== id || !d.names?.length) return;
      castNote = t('cast.joinedFromLore', { names: d.names.join(', ') });
      clearTimeout(castNoteTimer);
      castNoteTimer = setTimeout(() => (castNote = ''), 10000);
    });
    const offRecurring = Events.On('cast.recurring', (e: any) => {
      const d = e.data;
      if (d?.worldId !== id) return;
      recurring = {
        suggestionId: d.suggestionId ?? '',
        name: d.name ?? '',
        role: d.role ?? '',
        place: d.place ?? '',
        messageId: d.messageId,
        scenes: d.scenes ?? 0,
      };
    });
    // A scene has begun: its card goes up, and the view reloads at once, so the new place and
    // company are on the stage before the narrator has written a word.
    const offDice = Events.On('dice.rolled', (e: any) => {
      const d = e.data as DiceRolled | undefined;
      if (!d || d.worldId !== id || !d.result) return;
      thrown = { n: (thrown?.n ?? 0) + 1, result: d.result };
    });
    const offScene = Events.On('scene.started', (e: any) => {
      const d = e.data as SceneStarted | undefined;
      if (!d || d.worldId !== id) return;
      clearTimeout(titleTimer);
      // From room to room there is no title card: it would be up more often than not.
      titleCard = d.kind === 'room' ? null : d;
      if (titleCard) titleTimer = setTimeout(() => (titleCard = null), TITLE_MS);
      stayed = '';
      reading = null;
      readMsgs = [];
      previousOpen = false;
      trailVersion++;
      void refresh(id);
      // Positions hold for one presence: the rail drops the last scene's at once rather than
      // after the next tracker pass.
      void refreshTrackers(id);
    });
    // Memory wrote a summary (or a meanwhile pass ran): the trail and the Previously card read it.
    const offMemory = Events.On('memory.updated', (e: any) => {
      if (e.data?.worldId !== id) return;
      trailVersion++;
      if (qstate === 'idle') void refresh(id);
    });
    const offArc = Events.On('arc.updated', (e: any) => {
      if (e.data?.worldId !== id) return;
      if (qstate === 'idle') void refresh(id);
    });
    // Trackers move the clock and who is present, so the scene bar and rail reload.
    const offTrackers = Events.On('trackers.updated', (e: any) => {
      if (e.data?.worldId !== id) return;
      void refreshTrackers(id);
      if (qstate === 'idle') void refresh(id);
    });
    return () => {
      leaveRemoval(id);
      offState();
      offStream();
      offTrackers();
      offArc();
      offScene();
      offMemory();
      offDice();
      clearTimeout(titleTimer);
      offMap();
      offRecurring();
      offJoined();
      clearTimeout(mapNoteTimer);
      clearTimeout(castNoteTimer);
    };
  });

  async function refreshTrackers(id = worldId) {
    try {
      trackers = await ChatService.Trackers(id);
    } catch {
      // The rail summary is a convenience; the Trackers tab reports errors.
    }
  }

  async function refresh(id = worldId) {
    try {
      apply(await ChatService.View(id));
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  /** Shows a fresh view. Older pages stay only while the latest window has not moved (moving
   *  would leave a gap), and the transcript follows the end only if the user was there. */
  function apply(v: ChatView) {
    const stick = nearBottom();
    const before = view?.messages?.[0]?.idx;
    view = v;
    if (v.messages?.[0]?.idx !== before) {
      older = [];
      olderMore = false;
    }
    // A story not begun shows its panel from the top, where "Connect a model" is.
    if (stick && v.messages?.length) scrollToEnd();
  }

  function nearBottom(): boolean {
    if (!scroller) return true;
    return scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 200;
  }

  async function loadOlder() {
    if (reading || loadingOlder || !hasOlder || !scroller || messages.length === 0) return;
    loadingOlder = true;
    try {
      const page = await ChatService.Older(worldId, '', messages[0].idx, 100);
      const height = scroller.scrollHeight;
      older = [...(page.messages ?? []), ...older];
      olderMore = page.hasOlder;
      await tick();
      scroller.scrollTop += scroller.scrollHeight - height;
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      loadingOlder = false;
    }
  }

  function onScroll() {
    if (scroller && scroller.scrollTop < 150) void loadOlder();
  }

  /** An edit or swipe of an older message: the view does not carry it, so patch it. */
  async function actOn(id: string, call: () => Promise<ChatView>) {
    const wasOlder = older.some((m) => m.id === id);
    await act(call);
    if (!wasOlder) return;
    try {
      const fresh = await ChatService.Message(worldId, id);
      older = older.map((m) => (m.id === id ? fresh : m));
    } catch {
      older = older.filter((m) => m.id !== id);
    }
  }

  function scrollToEnd() {
    requestAnimationFrame(() => scroller?.scrollTo({ top: scroller.scrollHeight }));
  }

  /** Hides a message and offers to undo; the one hidden before it is deleted for good. */
  async function remove(id: string) {
    if (!(await finishRemoval())) return;
    removing = id;
    removeTimer = setTimeout(() => void finishRemoval(), UNDO_MS);
  }

  function undoRemoval() {
    if (removal) return;
    clearTimeout(removeTimer);
    removing = null;
  }

  /** Deletes the hidden message, if any. False when that failed: it is shown again. */
  function finishRemoval(): Promise<boolean> {
    const id = removing;
    if (!id) return Promise.resolve(true);
    clearTimeout(removeTimer);
    removal ??= (async () => {
      try {
        apply(await ChatService.Delete(worldId, id));
        older = older.filter((m) => m.id !== id);
        return true;
      } catch (e) {
        errorCode = codeOf(e);
        return false;
      } finally {
        removing = null;
        removal = null;
      }
    })();
    return removal;
  }

  /** The screen is closing: what is hidden is deleted without waiting. */
  function leaveRemoval(world: string) {
    clearTimeout(removeTimer);
    if (removing && !removal) void ChatService.Delete(world, removing).catch(() => {});
    removing = null;
  }

  async function openPreview() {
    if (await finishRemoval()) previewing = true;
  }

  /** Runs a call that returns a fresh view, reporting its error. */
  async function act(call: () => Promise<ChatView>): Promise<void> {
    await tryAct(call);
  }

  /** act, saying whether the call succeeded. */
  async function tryAct(call: () => Promise<ChatView>): Promise<boolean> {
    errorCode = '';
    if (!(await finishRemoval())) return false;
    try {
      apply(await call());
      return true;
    } catch (e) {
      errorCode = codeOf(e);
      await refresh();
      return false;
    }
  }

  /** A leading @Name addresses someone, and is stripped from what is sent. */
  function resolveMention(raw: string): { body: string; to: string } {
    const hit = mentioned(raw, npcs, present.map((c) => c.id), ['narrator', t('portrait.narrator')]);
    return hit ? { body: hit.body, to: hit.to ?? NARRATOR } : { body: raw, to: addressee };
  }

  /** Sends what is written. One that goes somewhere asks first; stay is the answer not to go. */
  async function send(stay = false) {
    if (busy) return;
    const command = rollCommand(text.trim());
    if (command) {
      text = '';
      await rollThenReply(command, 'normal', []);
      return;
    }
    if (question && !stay) {
      offerBar?.focus();
      return;
    }
    const { body, to } = resolveMention(text.trim());
    if (!stay && !pending && offerIn(body)?.goes) {
      asked = text;
      return;
    }
    await deliver(body, () => ChatService.Send(worldId, body, to));
    if (stay) stayed = lastLine?.id ?? '';
  }

  /** Empties the composer into the transcript through call, saying whether it succeeded. whole is
   *  for a call that stores all or nothing: refused, it never kept the line. */
  async function deliver(body: string, call: () => Promise<ChatView>, whole = false): Promise<boolean> {
    const typed = text;
    asked = null;
    text = '';
    sent = body || null;
    if (sent) scrollToEnd();
    const ok = await tryAct(call);
    sent = null;
    if (ok) typedBefore = '';
    // A send refused before the line was saved (busy, a storage error) gives it back to the
    // composer, unless the user has typed something new meanwhile. One that failed later (the
    // model) has the line in the transcript already.
    if (!ok && body && !text) {
      const last = [...messages].reverse().find((m) => m.role === 'player');
      if (whole || last?.content !== body) text = typed;
    }
    return ok;
  }

  /** A manual roll goes into the transcript, then the story answers it. */
  async function rollThenReply(action: string, difficulty: string, tags: string[]) {
    errorCode = '';
    if (!(await finishRemoval())) return;
    try {
      apply(await ChatService.RollManual(worldId, action, difficulty, tags));
    } catch (e) {
      errorCode = codeOf(e);
      return;
    }
    await act(() => ChatService.Send(worldId, '', addressee));
  }

  function openRoll() {
    rolling = !rolling;
  }

  function keydown(e: KeyboardEvent) {
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
      e.preventDefault();
      // Held down it would answer, or send, more than was meant.
      if (!e.repeat) void send();
    } else if (e.key === 'ArrowUp' && !e.shiftKey && !e.altKey && !e.ctrlKey && !e.metaKey && text === '' && !busy) {
      // An empty box: ↑ edits your last message, as in chat apps.
      const mine = [...messages].reverse().find((m) => m.role === 'player');
      if (mine && msgRefs[mine.id]) {
        e.preventDefault();
        msgRefs[mine.id].startEdit();
      }
    }
  }

  // Keyboard shortcuts (shortcuts.ts); F1 lists them.
  let helping = $state(false);
  let stageRef = $state<ReturnType<typeof Stage>>();
  const msgRefs: Record<string, ReturnType<typeof Message>> = $state({});

  function lastReply() {
    const m = messages[messages.length - 1];
    return m && (m.role === 'character' || m.role === 'narrator') ? m : null;
  }

  function shortcut(e: KeyboardEvent) {
    if (e.defaultPrevented || e.isComposing) return;
    const action = shortcutOf(e);
    if (!action) return;
    // Another dialog open owns the keyboard, but for its own Esc.
    if (previewing || casting || searching) return;
    if (action === 'help') {
      e.preventDefault();
      helping = !helping;
      return;
    }
    if (helping) return;
    if (action === 'search') {
      e.preventDefault();
      void openSearch();
      return;
    }
    // The reader is read-only: Esc goes back, and nothing acts on the scene unseen.
    if (reading) {
      if (action === 'escape') {
        e.preventDefault();
        closeReading();
      }
      return;
    }
    if (action === 'escape') {
      if (busy) {
        e.preventDefault();
        void ChatService.Abort();
      } else if (question) {
        e.preventDefault();
        keepWriting();
      } else if (rolling) {
        e.preventDefault();
        rolling = false;
      }
      return;
    }
    e.preventDefault();
    if (action === 'stage') return stageRef?.toggle();
    if (action === 'preview') {
      void openPreview();
      return;
    }
    if (busy || !view) return;
    const last = lastReply();
    switch (action) {
      case 'regenerate':
        if (messages.length > 0) void act(() => ChatService.Regenerate(worldId));
        break;
      case 'continue':
        if (messages.length > 0 && messages[messages.length - 1].role !== 'player') void act(() => ChatService.Continue(worldId));
        break;
      case 'impersonate':
        void impersonate();
        break;
      case 'talk':
        if (present.length >= 2) void act(() => ChatService.LetThemTalk(worldId));
        break;
      case 'roll':
        openRoll();
        break;
      case 'swipePrev':
        if (last && last.activeSwipe > 0) void actOn(last.id, () => ChatService.Swipe(worldId, last.id, last.activeSwipe - 1));
        break;
      case 'swipeNext':
        if (!last) break;
        if (last.activeSwipe < (last.swipes?.length ?? 1) - 1) void actOn(last.id, () => ChatService.Swipe(worldId, last.id, last.activeSwipe + 1));
        else void act(() => ChatService.Regenerate(worldId));
        break;
    }
  }

  function address(id: string) {
    addressee = addressee === id ? '' : id;
  }

  function addresseeName(): string {
    if (addressee === NARRATOR) return t('portrait.narrator');
    return byId.get(addressee)?.name ?? '';
  }

  function versionOf(id: string): number {
    return byId.get(id)?.portraitVersion ?? 0;
  }

  function stageLabel(): string {
    if (stage === 'picking') return t('chat.picking');
    if (stage === 'drafting') return t('draft.drafting');
    if (stage === 'tidying') return t('chat.tidying');
    if (stage === 'setting') return t('chat.setting');
    if (stage === 'scenes') return t('scene.end.suggesting');
    if (stage === 'conceiving') return t('newchar.conceiving');
    if (stage === 'inventingplaces') return t('invent.working');
    if (stage === 'describingplace') return t('map.describe.working');
    if (stage === 'sparking') return t('newchar.sparking');
    if (stage === 'lorecast') return t('chat.loreCast');
    if (stage === 'reworking') return t('rework.working');
    if (stage === 'interviewing') return t('interview.title');
    if (stage === 'tracking') return t('trackers.running');
    if (stage === 'remembering') return t('memory.running');
    if (stage === 'summarising') return t('memory.summarising');
    if (impersonating) return t('chat.impersonating');
    if (qstate === 'narrating' || live?.text) return t('chat.writing', { name: live?.speakerName || t('portrait.narrator') });
    return t('chat.thinking');
  }

  async function impersonate() {
    if (busy) return;
    errorCode = '';
    if (!(await finishRemoval())) return;
    impersonating = true;
    typedBefore = keepTyped(text, drafted, typedBefore);
    try {
      text = drafted = await ChatService.Impersonate(worldId);
    } catch (e) {
      errorCode = codeOf(e);
      // No draft to choose over the player's own words.
      if (typedBefore) putBack();
    } finally {
      impersonating = false;
    }
  }

  function putBack() {
    text = typedBefore;
    typedBefore = drafted = '';
    composer?.focus();
  }

  // What the Begin panel holds (the player's name and a line about them while they still have
  // the default name, and the wish for the opening), kept here so a failed opening keeps it.
  let beginDraft = $state({ name: '', about: '', hint: '' });
  // The name stays on show, and changeable, when the opening fails after it was given.
  let named = $state(false);
  const mustName = $derived(!!view?.playerUnnamed || named);

  async function begin() {
    if (mustName) {
      errorCode = '';
      try {
        await CharacterService.NamePlayer(worldId, beginDraft.name, beginDraft.about);
        named = true;
      } catch (e) {
        errorCode = codeOf(e);
        return;
      }
    }
    const ok = await tryAct(() => ChatService.Begin(worldId, beginDraft.hint));
    // The server went away since the last check: "Connect a model" comes back and waits for it.
    if (!ok && errorCode === 'ERR_LLM_UNREACHABLE') void recheck();
  }

  async function togglePresent(c: CastEntry) {
    await act(() => ChatService.SetPresent(worldId, c.id, !c.present));
  }
</script>

<svelte:window onkeydown={shortcut} bind:innerWidth={windowWidth} />

<div class="chat">
  <div class="main">
    {#if view}
      <SceneBar {worldId} {view} {busy} {act} onarrive={() => act(() => ChatService.Send(worldId, '', NARRATOR))} />
      <SceneTrail {worldId} sceneId={view.sceneId} version={trailVersion} reading={reading?.id ?? ''}
        onopen={openReading} onback={closeReading} />
    {/if}
    <!-- The stage stands above the story, or beside it on a wide window. -->
    <div class="body" class:side={sideStage}>
    {#if view && !reading}
      <Stage bind:this={stageRef} people={present} moods={states} speakerId={stageSpeaker} place={view?.location ?? null}
      minute={view ? view.clock.hour * 60 + view.clock.minute : null} card={titleCard} ondismiss={dismissTitle}
      onaddress={address} side={sideStage} />
    {/if}
    <div class="story">
    {#if thrown}
      {#key thrown.n}
        <DiceThrow result={thrown.result} ondone={() => (thrown = null)} />
      {/key}
    {/if}
    <div class="transcript" bind:this={scroller} onscroll={onScroll}>
      {#if reading}
        <SceneRecap scene={reading} reading onback={closeReading} />
        {#if readLoading}
          <p class="story-start">{t('chat.loadingOlder')}</p>
        {:else if readCut}
          <p class="story-start">{t('trail.cut')}</p>
        {/if}
      {:else if hasOlder}
        <button class="older" disabled={loadingOlder} onclick={loadOlder}>
          {loadingOlder ? t('chat.loadingOlder') : t('chat.loadOlder')}
        </button>
      {:else if previous}
        <SceneRecap scene={previous} bind:open={previousOpen} colourFor={(id) => colourOf(byId.get(id))}
          onread={openReading} />
      {:else if messages.length > 0 && older.length > 0}
        <p class="story-start">{t('chat.storyStart')}</p>
      {/if}
      {#if !reading && !view?.started && messages.length === 0 && !live && sent === null}
        <BeginPanel {busy} {mustName} keptHint={view?.openingHint ?? ''} {npcs} bind:draft={beginDraft}
          onbegin={begin} />
      {/if}
      {#each shown as m, i (m.id)}
        {#if m.role === 'system' && m.content.startsWith(ROLL_PREFIX)}
          <div class="roll-line">
            <span class="roll {bandOf(m.content.slice(ROLL_PREFIX.length, -1))}">🎲 {rollText(m.content.slice(ROLL_PREFIX.length, -1), t)}</span>
            {#if !reading}
              <button class="icon-btn" disabled={busy} onclick={() => remove(m.id)}
                aria-label={t('chat.delete')}>×</button>
            {/if}
          </div>
        {:else if m.role === 'system'}
          <div class="divider">
            <span>{m.content}</span>
            {#if !reading}
              <button class="icon-btn" disabled={busy} onclick={() => remove(m.id)}
                aria-label={t('chat.delete')}>×</button>
            {/if}
          </div>
        {:else}
        <Message
          bind:this={msgRefs[m.id]}
          id={m.id}
          role={m.role}
          speakerId={m.speakerId}
          speakerName={m.speakerName}
          portraitVersion={versionOf(m.speakerId)}
          expressions={byId.get(m.speakerId)?.expressions}
          colour={colourOf(byId.get(m.speakerId))}
          {voices}
          mood={m.mood}
          content={m.content}
          reasoning={m.reasoning}
          swipeIndex={m.activeSwipe}
          swipeCount={m.swipes?.length ?? 1}
          isLast={!reading && i === messages.length - 1}
          readonly={!!reading}
          {busy}
          onswipe={(n) => actOn(m.id, () => ChatService.Swipe(worldId, m.id, n))}
          onregenerate={() => act(() => ChatService.Regenerate(worldId))}
          onedit={(body) => actOn(m.id, () => ChatService.Edit(worldId, m.id, body))}
          ondelete={() => remove(m.id)}
          oncast={() => ((castingWho = ''), (castingSuggestion = ''), (castingRoleOnly = false), (casting = m.id))}
          onflag={capturing() ? (note) => ChatService.FlagReply(worldId, m.id, note) : undefined}
        />
        {/if}
      {/each}
      {#if sent !== null && !reading}
        <Message
          role="player"
          speakerId={player?.id ?? ''}
          speakerName={player?.name ?? ''}
          portraitVersion={versionOf(player?.id ?? '')}
          colour={colourOf(player)}
          content={sent}
          pending
        />
      {/if}
      {#if live && !reading}
        <Message
          role={live.speakerId ? 'character' : 'narrator'}
          speakerId={live.speakerId}
          speakerName={live.speakerName}
          portraitVersion={versionOf(live.speakerId)}
          expressions={byId.get(live.speakerId)?.expressions}
          colour={colourOf(byId.get(live.speakerId))}
          {voices}
          mood={states.get(live.speakerId)?.mood}
          content={hidePartialMarker(live.text)}
          reasoning={live.reasoning}
          live
        />
      {/if}
    </div>

    {#if casting}
      <DraftCast
        {worldId}
        messageId={casting}
        initialWho={castingWho}
        suggestionId={castingSuggestion}
        roleOnly={castingRoleOnly}
        onclose={() => (casting = '')}
        ondone={(v) => {
          if (v) view = v;
          casting = '';
        }}
      />
    {/if}

    {#if reading}
      <div class="reader-bar">
        <span class="hint">{t('trail.readOnly')}</span>
        {#if busy}<span class="status"><span class="pulse"></span>{stageLabel()}</span>{/if}
        <span class="grow"></span>
        <button class="btn" onclick={closeReading} title={withKey(t('trail.back'), 'escape')}>{t('trail.back')}</button>
      </div>
    {:else}
    <TurnPanels {busy} {pending} {offers} {player} bind:rolling
      onresolve={(roll) => act(() => ChatService.ResolveRoll(worldId, roll))}
      onanswer={answerOffer}
      onroll={(action, difficulty, tags) => rollThenReply(action, difficulty, tags)} />

    {#if view && !busy && sent === null && !live}
      <FirstTips {view} {npcs} {present} />
    {/if}

    {#if move}
      {#key move.place?.id}
        <MoveOffer bind:this={offerBar} name={move.place?.name ?? move.fresh} levels={move.place ? null : (view?.newPlaceOn ?? [])}
          indoors={view?.location?.indoors ?? false} {present} ongo={goOffered}
          onstay={question ? () => { composer?.focus(); void send(true); } : undefined}
          ondismiss={() => { if (question) keepWriting(); else stayed = lastLine?.id ?? ''; }} />
      {/key}
    {/if}

    <div class="composer">
      <div class="status-row">
        {#if busy}
          <span class="status"><span class="pulse"></span>{stageLabel()}</span>
        {:else if addressee}
          <span class="to">
            {t('chat.to', { name: addresseeName() })}
            <button class="icon-btn" onclick={() => (addressee = '')} aria-label={t('chat.clearAddressee')}>×</button>
          </span>
        {:else if tracking}
          <span class="hint">{bgStage === 'remembering' ? t('memory.running') : bgStage === 'summarising' ? t('memory.summarising') : bgStage === 'growing' ? t('arc.running') : bgStage === 'meanwhile' ? t('memory.meanwhileRunning') : t('trackers.running')}</span>
        {:else}
          <span class="hint">{t('chat.autoHint')}</span>
        {/if}
        {#if removing}
          <span class="undo" role="status">{t('chat.deleted')}
            <button class="link" onclick={undoRemoval}>{t('chat.undo')}</button></span>
        {/if}
        {#if mapNote}<span class="map-note">🗺 {mapNote}</span>{/if}
        {#if castNote}<span class="map-note">👤 {castNote}</span>{/if}
        {#if recurring && !casting}
          <span class="map-note recurring">
            {recurring.name
              ? t('cast.recurring', { name: recurring.name, n: recurring.scenes })
              : t('cast.recurring.role', { name: personLabel(recurring), n: recurring.scenes })}
            <button class="link" onclick={() => {
              const r = recurring!;
              castingWho = personLabel(r);
              castingSuggestion = r.suggestionId;
              castingRoleOnly = !r.name;
              casting = r.messageId;
              recurring = null;
            }}>{t(recurring.name ? 'cast.recurring.make' : 'cast.recurring.name')}</button>
            <button class="icon-btn" onclick={() => (recurring = null)} aria-label={t('cast.dismiss')}>×</button>
          </span>
        {/if}
        {#if errorCode}<span class="error">{tError(errorCode)}</span>{#if errorCode.startsWith('ERR_LLM_') && lastModelError()?.code === errorCode}<ErrorDetail text={lastModelError()!.detail} />{/if}{/if}
      </div>
      <textarea
        class="input composer"
        rows="1"
        bind:this={composer}
        bind:value={text}
        onkeydown={keydown}
        placeholder={t('chat.placeholder')}
      ></textarea>
      <div class="actions">
        {#if busy}
          <button class="btn danger" onclick={() => ChatService.Abort()} title={withKey(t('chat.stop'), 'escape')}>{t('chat.stop')}</button>
        {:else}
          <button class="btn" onclick={() => send()}>{t('chat.send')}</button>
          <button class="btn ghost" onclick={() => act(() => ChatService.Regenerate(worldId))}
            disabled={messages.length === 0} title={withKey(t('chat.regenerate'), 'regenerate')}>{t('chat.regenerate')}</button>
          <button class="btn ghost" onclick={() => act(() => ChatService.Continue(worldId))}
            disabled={messages.length === 0 || messages[messages.length - 1].role === 'player'}
            title={withKey(t('chat.continue'), 'continue')}>{t('chat.continue')}</button>
          <button class="btn ghost" onclick={impersonate} title={withKey(t('chat.impersonateHint'), 'impersonate')}>{t('chat.impersonate')}</button>
          {#if typedBefore}
            <button class="btn ghost" onclick={putBack} title={typedBefore}>{t('chat.putBack')}</button>
          {/if}
          {#if present.length >= 2}
            <button class="btn ghost" onclick={() => act(() => ChatService.LetThemTalk(worldId))}
              title={withKey(t('chat.letThemTalkHint'), 'talk')}>{t('chat.letThemTalk')}</button>
          {/if}
          <button class="btn ghost" class:on={rolling} onclick={openRoll} title={withKey(t('dice.manualHint'), 'roll')}>🎲</button>
          <span class="grow"></span>
          <button class="btn ghost keys" onclick={openSearch} title={withKey(t('search.title'), 'search')} aria-label={t('search.title')}>🔍</button>
          <button class="btn ghost keys" onclick={() => (helping = true)} title={t('keys.open')} aria-label={t('keys.open')}>⌨</button>
          <button class="btn ghost" onclick={openPreview} title={withKey(t('chat.preview'), 'preview')}>{t('chat.preview')}</button>
        {/if}
      </div>
    </div>
    {/if}
    </div>
    </div>
  </div>


  {#if helping}
    <ShortcutsHelp onclose={() => (helping = false)} />
  {/if}
  {#if searching}
    <StorySearch {worldId} bind:query={searchQuery} ongo={goTo} onclose={() => (searching = false)} />
  {/if}
  {#if previewing}
    <PromptPreview {worldId} addressee={addressee} onclose={() => (previewing = false)} />
  {/if}

  <ChatRail {worldId} {busy} {tracking} narrator={NARRATOR} {addressee} {player} {present} {npcs} {states}
    bind:trackers onaddress={address} ontogglepresent={togglePresent} onchange={() => refresh()} />
</div>

<style>
  /* The rail keeps one width whichever tab is open, so switching never moves the story; it
     grows a little on a large window. */
  .chat {
    flex: 1;
    display: grid;
    grid-template-columns: minmax(0, 1fr) clamp(18rem, 16vw, 22rem);
    gap: 1.25rem;
    min-block-size: 0;
  }

  .main,
  .body,
  .story {
    position: relative;
    display: flex;
    flex-direction: column;
    min-block-size: 0;
    min-inline-size: 0;
    gap: 0.75rem;
  }

  .body,
  .story {
    flex: 1;
  }

  .body.side {
    flex-direction: row;
    gap: 1.25rem;
  }

  /* Beside the stage, the transcript and the composer share one centred column. */
  .side .story {
    inline-size: 100%;
    max-inline-size: 60rem;
    margin-inline: auto;
  }

  .transcript {
    flex: 1;
    /* Laid out apart from the rest: without it every key typed below lays out every message. */
    contain: strict;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    padding-inline-end: 0.25rem;
  }

  .composer {
    display: flex;
    flex-direction: column;
    gap: 0.45rem;
  }

  .status-row {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    min-block-size: 1.5rem;
    font-size: 0.85rem;
  }

  .status {
    display: inline-flex;
    align-items: center;
    gap: 0.5rem;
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

  .to {
    color: var(--fg-muted);
  }

  /* On a narrow window the buttons wrap to a second line rather than overflow. */
  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
  }

  .grow {
    flex: 1;
  }

  .btn.on {
    border-color: var(--accent);
  }

  .roll-line {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 0.4rem;
    margin-block: 0.4rem;
  }

  .roll {
    padding: 0.25rem 0.7rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-raised);
    font-size: 0.86rem;
    font-variant-numeric: tabular-nums;
  }

  .roll.hit {
    border-color: var(--ok);
  }

  .roll.partial {
    border-color: color-mix(in srgb, var(--ok) 50%, var(--bad));
  }

  .roll.miss {
    border-color: var(--bad);
  }

  .roll-line .icon-btn {
    opacity: 0;
  }

  .roll-line:hover .icon-btn {
    opacity: 1;
  }

  .older {
    align-self: center;
    margin-block: 0.4rem;
    padding: 0.3rem 0.9rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    background: transparent;
    color: var(--fg-muted);
    font: inherit;
    font-size: 0.82rem;
    cursor: pointer;
  }

  .reader-bar {
    display: flex;
    align-items: center;
    gap: 0.75rem;
  }

  .story-start {
    align-self: center;
    margin: 0.4rem 0;
    font-size: 0.8rem;
    color: var(--fg-faint);
  }

  .map-note {
    color: var(--fg-muted);
    font-size: 0.82rem;
  }

  .recurring {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
  }

  .undo {
    color: var(--fg-muted);
  }

  .undo .link,
  .recurring .link {
    padding: 0;
    border: none;
    background: none;
    color: var(--accent);
    font-size: inherit;
    cursor: pointer;
  }

  .divider {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    margin-block: 0.6rem;
    font-size: 0.82rem;
    font-style: italic;
    color: var(--fg-muted);
  }

  .divider::before,
  .divider::after {
    content: '';
    flex: 1;
    border-block-start: 1px solid var(--border);
  }

  .divider span {
    max-inline-size: 70%;
    text-align: center;
  }

  .divider .icon-btn {
    order: 3;
    opacity: 0;
  }

  .divider:hover .icon-btn {
    opacity: 1;
  }

  .composer {
    resize: none;
    overflow-y: auto;
    min-block-size: 0;
  }
</style>
