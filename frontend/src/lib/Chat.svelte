<script lang="ts">
  import { Events } from '@wailsio/runtime';
  import { ChatService } from '../../bindings/ipg/internal/app';
  import type { ChatView, CastEntry } from '../../bindings/ipg/internal/app/models';
  import Message from './Message.svelte';
  import Avatar from './Avatar.svelte';
  import DraftCast from './DraftCast.svelte';
  import PromptPreview from './PromptPreview.svelte';
  import SceneBar from './SceneBar.svelte';
  import Trackers from './Trackers.svelte';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  let { worldId }: { worldId: string } = $props();

  const NARRATOR = 'narrator';

  let view = $state<ChatView | null>(null);
  let qstate = $state('idle');
  let stage = $state('');
  let live = $state<{ speakerId: string; speakerName: string; text: string; reasoning: string } | null>(null);
  // True while the model writes the player's turn into the composer.
  let impersonating = $state(false);
  let previewing = $state(false);
  let showTrackers = $state(false);
  // True while the background tracker pass runs; it never locks the composer.
  let tracking = $state(false);
  // Which background work it is: the tracker pass or memory.
  let bgStage = $state('');
  let text = $state('');
  // Who the next message is addressed to: a character id, NARRATOR, or '' to let the app pick.
  let addressee = $state('');
  let errorCode = $state('');
  // The message somebody is being added to the cast from, or '' when the panel is closed.
  let casting = $state('');
  let scroller: HTMLElement | undefined = $state();

  const busy = $derived(qstate !== 'idle' || (view?.busy ?? false));
  const messages = $derived(view?.messages ?? []);
  const cast = $derived(view?.cast ?? []);
  const npcs = $derived(cast.filter((c) => !c.isPlayer));
  const present = $derived(npcs.filter((c) => c.present));
  const byId = $derived(new Map(cast.map((c) => [c.id, c])));

  $effect(() => {
    const id = worldId;
    void refresh(id);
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
      scrollToEnd();
    });
    // Trackers move the clock and who is present, so the scene bar and rail reload.
    const offTrackers = Events.On('trackers.updated', (e: any) => {
      if (e.data?.worldId === id && qstate === 'idle') void refresh(id);
    });
    return () => {
      offState();
      offStream();
      offTrackers();
    };
  });

  async function refresh(id = worldId) {
    try {
      view = await ChatService.View(id);
      scrollToEnd();
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  function scrollToEnd() {
    requestAnimationFrame(() => scroller?.scrollTo({ top: scroller.scrollHeight }));
  }

  /** Runs a call that returns a fresh view, reporting its error. */
  async function act(call: () => Promise<ChatView>) {
    errorCode = '';
    try {
      view = await call();
      scrollToEnd();
    } catch (e) {
      errorCode = codeOf(e);
      await refresh();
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
    const hit = [...npcs]
      .sort((a, b) => b.name.length - a.name.length)
      .find((c) => raw.slice(1).toLowerCase().startsWith(c.name.toLowerCase()));
    if (!hit) return { body: raw, to: addressee };
    return { body: raw.slice(1 + hit.name.length).trimStart(), to: hit.id };
  }

  async function send() {
    if (busy) return;
    const { body, to } = resolveMention(text.trim());
    text = '';
    await act(() => ChatService.Send(worldId, body, to));
  }

  function keydown(e: KeyboardEvent) {
    if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
      e.preventDefault();
      void send();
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
    if (stage === 'tracking') return t('trackers.running');
    if (stage === 'remembering') return t('memory.running');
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

  async function togglePresent(c: CastEntry) {
    await act(() => ChatService.SetPresent(worldId, c.id, !c.present));
  }
</script>

<div class="chat">
  <div class="main">
    {#if view}
      <SceneBar {worldId} {view} {busy} {act} onarrive={() => act(() => ChatService.Send(worldId, '', NARRATOR))} />
    {/if}
    <div class="transcript" bind:this={scroller}>
      {#if messages.length === 0 && !live}
        <p class="empty">{t('chat.empty')}</p>
      {/if}
      {#each messages as m, i (m.id)}
        {#if m.role === 'system'}
          <div class="divider">
            <span>{m.content}</span>
            <button class="icon-btn" disabled={busy} onclick={() => act(() => ChatService.Delete(worldId, m.id))}
              aria-label={t('chat.delete')}>×</button>
          </div>
        {:else}
        <Message
          role={m.role}
          speakerId={m.speakerId}
          speakerName={m.speakerName}
          portraitVersion={versionOf(m.speakerId)}
          content={m.content}
          reasoning={m.reasoning}
          swipeIndex={m.activeSwipe}
          swipeCount={m.swipes?.length ?? 1}
          isLast={i === messages.length - 1}
          {busy}
          onswipe={(n) => act(() => ChatService.Swipe(worldId, m.id, n))}
          onregenerate={() => act(() => ChatService.Regenerate(worldId))}
          onedit={(body) => act(() => ChatService.Edit(worldId, m.id, body))}
          ondelete={() => act(() => ChatService.Delete(worldId, m.id))}
          oncast={() => (casting = m.id)}
        />
        {/if}
      {/each}
      {#if live}
        <Message
          role={live.speakerId ? 'character' : 'narrator'}
          speakerId={live.speakerId}
          speakerName={live.speakerName}
          portraitVersion={versionOf(live.speakerId)}
          content={live.text}
          reasoning={live.reasoning}
          live
        />
      {/if}
    </div>

    {#if casting}
      <DraftCast
        {worldId}
        messageId={casting}
        onclose={() => (casting = '')}
        ondone={(v) => {
          if (v) view = v;
          casting = '';
        }}
      />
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
          <span class="hint">{bgStage === 'remembering' ? t('memory.running') : t('trackers.running')}</span>
        {:else}
          <span class="hint">{t('chat.autoHint')}</span>
        {/if}
        {#if errorCode}<span class="error">{tError(errorCode)}</span>{/if}
      </div>
      <textarea
        class="input"
        rows="3"
        bind:value={text}
        onkeydown={keydown}
        placeholder={t('chat.placeholder')}
      ></textarea>
      <div class="actions">
        {#if busy}
          <button class="btn danger" onclick={() => ChatService.Abort()}>{t('chat.stop')}</button>
        {:else}
          <button class="btn" onclick={send}>{t('chat.send')}</button>
          <button class="btn ghost" onclick={() => act(() => ChatService.Regenerate(worldId))}
            disabled={messages.length === 0}>{t('chat.regenerate')}</button>
          <button class="btn ghost" onclick={() => act(() => ChatService.Continue(worldId))}
            disabled={messages.length === 0 || messages[messages.length - 1].role === 'player'}>{t('chat.continue')}</button>
          <button class="btn ghost" onclick={impersonate} title={t('chat.impersonateHint')}>{t('chat.impersonate')}</button>
          <span class="grow"></span>
          <button class="btn ghost" onclick={() => (previewing = true)}>{t('chat.preview')}</button>
        {/if}
      </div>
    </div>
  </div>

  {#if showTrackers}
    <Trackers {worldId} {busy} onclose={() => (showTrackers = false)} onchange={() => refresh()} />
  {/if}

  {#if previewing}
    <PromptPreview {worldId} addressee={addressee} onclose={() => (previewing = false)} />
  {/if}

  <aside class="rail">
    <button class="btn small ghost trackers-btn" class:on={showTrackers} onclick={() => (showTrackers = !showTrackers)}>
      {t('trackers.title')}{#if tracking}<span class="dot"></span>{/if}
    </button>
    <h3>{t('chat.scene')}</h3>
    <button class="who" class:selected={addressee === NARRATOR} onclick={() => address(NARRATOR)}>
      <Avatar narrator name={t('portrait.narrator')} size="sm" />
      <span>{t('portrait.narrator')}</span>
    </button>
    {#each present as c (c.id)}
      <div class="who-row">
        <button class="who" class:selected={addressee === c.id} onclick={() => address(c.id)}>
          <Avatar characterId={c.id} version={c.portraitVersion} name={c.name} size="sm" />
          <span>{c.name}</span>
        </button>
        <button class="icon-btn" disabled={busy} onclick={() => togglePresent(c)} title={t('chat.sendOut')}>−</button>
      </div>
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
  </aside>
</div>

<style>
  .chat {
    flex: 1;
    display: grid;
    grid-template-columns: 1fr 14rem;
    gap: 1.25rem;
    min-block-size: 0;
  }

  .main {
    display: flex;
    flex-direction: column;
    min-block-size: 0;
    gap: 0.75rem;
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

  .actions {
    display: flex;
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
    flex: 1;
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

  .trackers-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 0.4rem;
  }

  .trackers-btn.on {
    border-color: var(--accent);
  }

  .dot {
    inline-size: 0.4rem;
    block-size: 0.4rem;
    border-radius: 50%;
    background: var(--accent);
  }

  .who-text {
    display: flex;
    flex-direction: column;
    line-height: 1.2;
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
</style>
