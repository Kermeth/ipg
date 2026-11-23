<script lang="ts">
  import { capturing } from './capture.svelte';
  import { tick } from 'svelte';
  import { Events } from '@wailsio/runtime';
  import { ArcService, CharacterService, ChatService } from '../../bindings/ipg/internal/app';
  import type { ChatView, CastEntry, DiceRolled, SceneEntry, SceneStarted } from '../../bindings/ipg/internal/app/models';
  import type { Result as DiceResult } from '../../bindings/ipg/internal/dice/models';
  import DiceThrow from './DiceThrow.svelte';
  import ShortcutsHelp from './ShortcutsHelp.svelte';
  import { shortcutOf, withKey } from './shortcuts';
  import type { Message as StoredMessage } from '../../bindings/ipg/internal/store/models';
  import Message from './Message.svelte';
  import Avatar from './Avatar.svelte';
  import Stage from './Stage.svelte';
  import DraftCast from './DraftCast.svelte';
  import { byRole, personLabel } from './people';
  import PromptPreview from './PromptPreview.svelte';
  import SceneBar from './SceneBar.svelte';
  import SceneTrail from './SceneTrail.svelte';
  import Prose from './Prose.svelte';
  import { sceneName, sceneWhen } from './scenes';
  import Trackers from './Trackers.svelte';
  import Activity from './Activity.svelte';
  import StatePeek from './StatePeek.svelte';
  import type { TrackerView } from '../../bindings/ipg/internal/app/models';
  import { describeDelta } from './trackers';
  import { shortDuration } from './clock';
  import { ROLL_PREFIX, bandOf, hidePartialMarker, rollCommand, rollText } from './dice';
  import { t, tError, locale } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import ErrorDetail from './ErrorDetail.svelte';
  import { lastModelError } from './lasterror.svelte';
  import { colourOf } from './colours.svelte';

  let { worldId }: { worldId: string } = $props();

  const NARRATOR = 'narrator';
  const DIFFS: Record<string, true> = { easy: true, normal: true, hard: true };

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
  // The rail's tab: the scene and its summary, the full trackers, or background activity.
  let railTab = $state<'scene' | 'trackers' | 'activity'>('scene');
  // Past this width the stage moves into a column beside the story, which then keeps a
  // readable width with the composer under it.
  const SIDE_STAGE_AT = 1500;
  let windowWidth = $state(window.innerWidth);
  const sideStage = $derived(windowWidth >= SIDE_STAGE_AT);
  // The trackers, summarised in the rail; the Trackers tab has the rest and the editing.
  let trackers = $state<TrackerView | null>(null);
  // People whose tracked state is opened out in the rail, by character id.
  let peek = $state<Record<string, boolean>>({});
  // Whether the latest background step failed, for the Activity button.
  let lastFailed = $state(false);
  // The manual roll popover.
  let rolling = $state(false);
  let rollAction = $state('');
  let rollDifficulty = $state('normal');
  let rollTags = $state<Record<string, boolean>>({});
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
  let text = $state('');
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
    return first === undefined ? [...older] : [...older.filter((m) => m.idx < first), ...latest];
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

  async function openReading(s: SceneEntry) {
    reading = s;
    readMsgs = [];
    readCut = false;
    readLoading = true;
    try {
      const out: StoredMessage[] = [];
      let before = Number.MAX_SAFE_INTEGER;
      let more = true;
      for (let i = 0; i < READ_PAGES && more; i++) {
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
      scroller?.scrollTo({ top: 0 });
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      readLoading = false;
    }
  }

  /** The reader's subtitle: the place (when the title is not it), when, how long. */
  function readingHint(s: SceneEntry): string {
    const place = s.title.trim() && s.place ? s.place : '';
    return [place, sceneWhen(s, locale(), t), t('trail.lines', { n: s.story })].filter(Boolean).join(' · ');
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
  const states = $derived(new Map((trackers?.characters ?? []).map((c) => [c.id, c.state])));
  const openThreads = $derived((trackers?.threads ?? []).filter((th) => th.status === 'open'));
  const lastChange = $derived.by(() => {
    const ch = trackers?.changes?.[0];
    return ch ? describeDelta(ch.delta, t, shortDuration) : [];
  });
  const RAIL_THREADS = 3;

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
    // Trackers move the clock and who is present, so the scene bar and rail reload.
    const offActivity = Events.On('activity.updated', (e: any) => {
      if (e.data?.worldId !== id) return;
      void ChatService.Activity(id).then((a) => (lastFailed = a.entries?.[0]?.status === 'failed'));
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
      titleCard = d;
      titleTimer = setTimeout(() => (titleCard = null), TITLE_MS);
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
    const offTrackers = Events.On('trackers.updated', (e: any) => {
      if (e.data?.worldId !== id) return;
      void refreshTrackers(id);
      if (qstate === 'idle') void refresh(id);
    });
    return () => {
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
      offActivity();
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

  function togglePeek(id: string) {
    peek[id] = !peek[id];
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
    if (stick) scrollToEnd();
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

  /** An edit, swipe or delete of an older message: the view does not carry it, so patch it. */
  async function actOn(id: string, call: () => Promise<ChatView>, deleted = false) {
    const wasOlder = older.some((m) => m.id === id);
    await act(call);
    if (!wasOlder) return;
    if (deleted) {
      older = older.filter((m) => m.id !== id);
      return;
    }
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

  /** Runs a call that returns a fresh view, reporting its error. */
  async function act(call: () => Promise<ChatView>): Promise<void> {
    await tryAct(call);
  }

  /** act, saying whether the call succeeded. */
  async function tryAct(call: () => Promise<ChatView>): Promise<boolean> {
    errorCode = '';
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
    const m = raw.match(/^@(\S+(?:\s\S+)?)\s*/);
    if (!m) return { body: raw, to: addressee };
    const said = m[1].toLowerCase();
    if (said === 'narrator' || said === t('portrait.narrator').toLowerCase()) {
      return { body: raw.slice(m[0].length), to: NARRATOR };
    }
    // Longest name first, so "@Torvin Black" beats "@Torvin".
    let hit = [...npcs]
      .sort((a, b) => b.name.length - a.name.length)
      .find((c) => raw.slice(1).toLowerCase().startsWith(c.name.toLowerCase()));
    if (!hit) {
      // "@innkeeper" addresses whoever holds that role, here first.
      const word = said.split(' ')[0];
      const byIt = byRole(word, npcs, present.map((c) => c.id));
      if (byIt) return { body: raw.slice(1 + word.length).trimStart(), to: byIt.id };
    }
    if (!hit) return { body: raw, to: addressee };
    return { body: raw.slice(1 + hit.name.length).trimStart(), to: hit.id };
  }

  async function send() {
    if (busy) return;
    const command = rollCommand(text.trim());
    if (command) {
      text = '';
      await rollThenReply(command, 'normal', []);
      return;
    }
    const typed = text;
    const { body, to } = resolveMention(text.trim());
    text = '';
    sent = body || null;
    if (sent) scrollToEnd();
    const ok = await tryAct(() => ChatService.Send(worldId, body, to));
    sent = null;
    // A send refused before the line was saved (busy, a storage error) gives it back to the
    // composer, unless the user has typed something new meanwhile. One that failed later (the
    // model) has the line in the transcript already.
    if (!ok && body && !text) {
      const last = [...messages].reverse().find((m) => m.role === 'player');
      if (last?.content !== body) text = typed;
    }
  }

  /** A manual roll goes into the transcript, then the story answers it. */
  async function rollThenReply(action: string, difficulty: string, tags: string[]) {
    errorCode = '';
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
    rollAction = '';
    rollDifficulty = 'normal';
    rollTags = {};
  }

  async function manualRoll() {
    const tags = Object.entries(rollTags).filter(([, on]) => on).map(([tag]) => tag);
    rolling = false;
    await rollThenReply(rollAction, rollDifficulty, tags);
  }

  function keydown(e: KeyboardEvent) {
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
      e.preventDefault();
      void send();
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
    if (previewing || casting) return;
    if (action === 'help') {
      e.preventDefault();
      helping = !helping;
      return;
    }
    if (helping) return;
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
      } else if (rolling) {
        e.preventDefault();
        rolling = false;
      }
      return;
    }
    e.preventDefault();
    if (action === 'stage') return stageRef?.toggle();
    if (action === 'preview') {
      previewing = true;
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
    impersonating = true;
    try {
      text = await ChatService.Impersonate(worldId);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      impersonating = false;
    }
  }

  // The user's wish for the story's opening, if they have one.
  let openingHint = $state('');
  // The hint a world keeps for its opening (an example world ships one) fills the box once,
  // while the user has written nothing of their own.
  let hintOffered = '';
  $effect(() => {
    const kept = view?.openingHint ?? '';
    if (kept && kept !== hintOffered && !openingHint.trim()) {
      hintOffered = kept;
      openingHint = kept;
    }
  });

  // Who the player is, asked before the story begins while they still have the name a world
  // starts them with: every prompt names the player, and "You" pulled the story into second
  // person. The line about them is optional.
  let playerName = $state('');
  let playerAbout = $state('');
  const nameTaken = $derived.by(() => {
    const n = playerName.trim().toLowerCase();
    return n !== '' && npcs.some((c) => c.name.trim().toLowerCase() === n);
  });
  const mustName = $derived(!!view?.playerUnnamed);

  async function begin() {
    if (mustName) {
      if (!playerName.trim() || nameTaken) return;
      errorCode = '';
      try {
        await CharacterService.NamePlayer(worldId, playerName, playerAbout);
      } catch (e) {
        errorCode = codeOf(e);
        return;
      }
    }
    await act(() => ChatService.Begin(worldId, openingHint));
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
        <header class="reader-head">
          <div class="reader-title">
            <strong>{sceneName(reading, t)}</strong>
            <span class="hint">{readingHint(reading)}</span>
          </div>
          <button class="btn small ghost" onclick={closeReading}>{t('trail.back')}</button>
        </header>
        <section class="recap">
          {#if reading.summary}
            <span class="recap-label">{t('trail.summary')}</span>
            <p>{reading.summary}</p>
          {:else}
            <p class="hint">{t(`trail.noSummary.${reading.summaryState}`)}</p>
          {/if}
        </section>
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
        <section class="recap previous">
          <button class="recap-toggle" onclick={() => (previousOpen = !previousOpen)} aria-expanded={previousOpen}>
            <span class="recap-label">{t('trail.previously')}</span>
            <span class="recap-name">{sceneName(previous, t)}</span>
            <span class="chev" aria-hidden="true">{previousOpen ? '▾' : '▸'}</span>
          </button>
          {#if previousOpen}
            {#if previous.summary}
              <p>{previous.summary}</p>
            {:else}
              {#each previous.tail ?? [] as m (m.id)}
                <div class="tail">
                  <span class="tail-name" style:color={colourOf(byId.get(m.speakerId)) || undefined}>{m.speakerName}</span>
                  <Prose text={m.content} />
                </div>
              {/each}
              <p class="hint">{t('trail.tailHint')}</p>
            {/if}
            <button class="link" onclick={() => openReading(previous)}>{t('trail.read')}</button>
          {/if}
        </section>
      {:else if messages.length > 0 && older.length > 0}
        <p class="story-start">{t('chat.storyStart')}</p>
      {/if}
      {#if !reading && !view?.started && messages.length === 0 && !live && sent === null}
        <div class="begin">
          <p class="empty">{t('chat.empty')}</p>
          {#if mustName}
            <label class="who-you">
              <span>{t('chat.playerName')}</span>
              <input class="input" bind:value={playerName} placeholder={t('chat.playerNameHint')} disabled={busy}
                aria-invalid={nameTaken} />
            </label>
            {#if nameTaken}<p class="hint warn">{t('chat.playerNameTaken')}</p>{/if}
            <textarea class="input" rows="2" bind:value={playerAbout} placeholder={t('chat.playerAboutHint')}
              disabled={busy}></textarea>
          {/if}
          <textarea class="input" rows="2" bind:value={openingHint} placeholder={t('chat.beginHint')}
            disabled={busy}></textarea>
          <button class="btn" disabled={busy || (mustName && (!playerName.trim() || nameTaken))} onclick={begin}>
            {t('chat.begin')}
          </button>
        </div>
      {/if}
      {#each shown as m, i (m.id)}
        {#if m.role === 'system' && m.content.startsWith(ROLL_PREFIX)}
          <div class="roll-line">
            <span class="roll {bandOf(m.content.slice(ROLL_PREFIX.length, -1))}">🎲 {rollText(m.content.slice(ROLL_PREFIX.length, -1), t)}</span>
            {#if !reading}
              <button class="icon-btn" disabled={busy} onclick={() => act(() => ChatService.Delete(worldId, m.id))}
                aria-label={t('chat.delete')}>×</button>
            {/if}
          </div>
        {:else if m.role === 'system'}
          <div class="divider">
            <span>{m.content}</span>
            {#if !reading}
              <button class="icon-btn" disabled={busy} onclick={() => act(() => ChatService.Delete(worldId, m.id))}
                aria-label={t('chat.delete')}>×</button>
            {/if}
          </div>
        {:else}
        <Message
          bind:this={msgRefs[m.id]}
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
          ondelete={() => actOn(m.id, () => ChatService.Delete(worldId, m.id), true)}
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
          <button class="btn" onclick={() => act(() => ChatService.ResolveRoll(worldId, true))}>{t('dice.roll')}</button>
          <button class="btn ghost" onclick={() => act(() => ChatService.ResolveRoll(worldId, false))}>{t('dice.backOff')}</button>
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
            <button class="btn" onclick={() => answerOffer(o.id, true)}>{t('arc.accept')}</button>
            <button class="btn ghost" onclick={() => answerOffer(o.id, false)}>{t('arc.decline')}</button>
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
          <button class="btn" disabled={!rollAction.trim()} onclick={manualRoll}>{t('dice.roll')}</button>
          <button class="btn ghost" onclick={() => (rolling = false)}>{t('chat.cancel')}</button>
          <span class="hint">{t('dice.manualHint')}</span>
        </div>
      </div>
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
          <button class="btn" onclick={send}>{t('chat.send')}</button>
          <button class="btn ghost" onclick={() => act(() => ChatService.Regenerate(worldId))}
            disabled={messages.length === 0} title={withKey(t('chat.regenerate'), 'regenerate')}>{t('chat.regenerate')}</button>
          <button class="btn ghost" onclick={() => act(() => ChatService.Continue(worldId))}
            disabled={messages.length === 0 || messages[messages.length - 1].role === 'player'}
            title={withKey(t('chat.continue'), 'continue')}>{t('chat.continue')}</button>
          <button class="btn ghost" onclick={impersonate} title={withKey(t('chat.impersonateHint'), 'impersonate')}>{t('chat.impersonate')}</button>
          {#if present.length >= 2}
            <button class="btn ghost" onclick={() => act(() => ChatService.LetThemTalk(worldId))}
              title={withKey(t('chat.letThemTalkHint'), 'talk')}>{t('chat.letThemTalk')}</button>
          {/if}
          <button class="btn ghost" class:on={rolling} onclick={openRoll} title={withKey(t('dice.manualHint'), 'roll')}>🎲</button>
          <span class="grow"></span>
          <button class="btn ghost keys" onclick={() => (helping = true)} title={t('keys.open')} aria-label={t('keys.open')}>⌨</button>
          <button class="btn ghost" onclick={() => (previewing = true)} title={withKey(t('chat.preview'), 'preview')}>{t('chat.preview')}</button>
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
  {#if previewing}
    <PromptPreview {worldId} addressee={addressee} onclose={() => (previewing = false)} />
  {/if}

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
      <Trackers {worldId} {busy} onchange={() => refresh()} onview={(v) => (trackers = v)} />
    {:else if railTab === 'activity'}
      <Activity {worldId} />
    {:else}
      <button class="btn small ghost narrator-btn" class:on={addressee === NARRATOR} onclick={() => address(NARRATOR)}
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
          <button class="who" class:selected={addressee === c.id} onclick={() => address(c.id)}>
            <Avatar characterId={c.id} version={c.portraitVersion} name={c.name} size="sm"
              expressions={c.expressions} mood={states.get(c.id)?.mood} />
            <span class="who-text grow">
              <span style:color={colourOf(c) || undefined}>{c.name}</span>
              {#if !peek[c.id]}<StatePeek state={states.get(c.id)} />{/if}
            </span>
          </button>
          <button class="icon-btn chev-btn" aria-expanded={!!peek[c.id]} onclick={() => togglePeek(c.id)}
            title={t('trackers.details')}><span class="chev" class:open={peek[c.id]}>›</span></button>
          <button class="icon-btn" disabled={busy} onclick={() => togglePresent(c)} title={t('chat.sendOut')}>−</button>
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
            <button class="icon-btn" disabled={busy} onclick={() => togglePresent(c)} title={t('chat.bringIn')}>+</button>
          </div>
        {/each}
      {/if}
      {#if npcs.length === 0}
        <p class="hint">{t('chat.noCast')}</p>
    {/if}
    {/if}
  </aside>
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

  .reader-head {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding-block-end: 0.4rem;
    border-block-end: 1px solid var(--border);
  }

  .reader-title {
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
    flex: 1;
    min-inline-size: 0;
  }

  .recap {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    margin-block: 0.5rem;
    padding: 0.6rem 0.8rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-raised);
    font-size: 0.9rem;
  }

  .recap p {
    margin: 0;
    line-height: 1.5;
  }

  .recap.previous {
    padding-block: 0.35rem;
  }

  .recap-toggle {
    display: flex;
    align-items: baseline;
    gap: 0.5rem;
    padding: 0;
    border: none;
    background: transparent;
    color: var(--fg-muted);
    font: inherit;
    text-align: start;
    cursor: pointer;
  }

  .recap-label {
    font-size: 0.7rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--fg-faint);
  }

  .recap-name {
    flex: 1;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .tail {
    font-size: 0.86rem;
    color: var(--fg-muted);
  }

  .tail-name {
    font-weight: 600;
    font-size: 0.8rem;
  }

  .recap .link {
    align-self: flex-start;
    padding: 0;
    border: none;
    background: none;
    color: var(--accent);
    font: inherit;
    font-size: 0.85rem;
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

  .recurring .link {
    padding: 0;
    border: none;
    background: none;
    color: var(--accent);
    font-size: inherit;
    cursor: pointer;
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

  .begin {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    max-inline-size: 36rem;
    margin: 2rem auto;
  }

  .begin .btn {
    align-self: start;
  }

  /* The opening wish an example world offers runs to several lines: show it whole, up to a
     point, rather than two lines and a scrollbar. */
  .begin textarea {
    field-sizing: content;
    min-block-size: 2lh;
    max-block-size: 12lh;
  }

  .who-you {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }

  .who-you span {
    font-size: 0.85rem;
    color: var(--fg-muted);
  }

  .begin .warn {
    margin: 0;
    color: var(--bad);
  }

  .composer {
    resize: none;
    overflow-y: auto;
    min-block-size: 0;
  }
</style>
