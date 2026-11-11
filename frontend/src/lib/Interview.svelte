<script lang="ts">
  import { onMount } from 'svelte';
  import { Events } from '@wailsio/runtime';
  import { ChatService } from '../../bindings/ipg/internal/app';
  import type { InterviewLine } from '../../bindings/ipg/internal/app/models';
  import type { CharacterFields } from '../../bindings/ipg/internal/store/models';
  import Prose from './Prose.svelte';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  // A short talk with the character as their card stands, to hear their voice before they
  // join the story. Nothing of the story reaches the model and nothing is stored; an answer
  // the user likes can become example dialogue.
  let {
    worldId,
    fields,
    playerName,
    onkeep,
  }: {
    worldId: string;
    fields: () => CharacterFields;
    playerName: string;
    /** Adds a question and its answer to the example dialogue. */
    onkeep: (question: string, answer: string) => void;
  } = $props();

  let lines = $state<InterviewLine[]>([]);
  let draft = $state('');
  let live = $state('');
  let busy = $state(false);
  let errorCode = $state('');
  let kept = $state<Set<number>>(new Set());

  onMount(() =>
    Events.On('interview.stream', (e: any) => {
      const d = e.data;
      if (d?.worldId !== worldId) return;
      live = d.reset ? '' : live + d.chunk;
    }),
  );

  async function ask(e: SubmitEvent) {
    e.preventDefault();
    const q = draft.trim();
    if (!q || busy) return;
    lines = [...lines, { player: true, text: q }];
    draft = '';
    busy = true;
    errorCode = '';
    try {
      const a = await ChatService.Interview(worldId, { fields: fields(), lines });
      lines = [...lines, { player: false, text: a }];
    } catch (err) {
      errorCode = codeOf(err);
      if (errorCode !== 'ERR_LLM_ABORTED') lines = lines.slice(0, -1);
      draft = errorCode === 'ERR_LLM_ABORTED' ? '' : q;
    } finally {
      busy = false;
      live = '';
    }
  }

  function keep(i: number) {
    const q = lines[i - 1]?.player ? lines[i - 1].text : '';
    onkeep(q, lines[i].text);
    kept = new Set([...kept, i]);
  }

  function restart() {
    lines = [];
    kept = new Set();
    errorCode = '';
  }

  const name = $derived(fields().name || '…');
</script>

<div class="interview">
  <p class="hint">{t('interview.hint', { name })}</p>
  <div class="talk">
    {#each lines as l, i (i)}
      <div class="line" class:me={l.player}>
        <span class="who">{l.player ? playerName : name}</span>
        {#if l.player}
          <p>{l.text}</p>
        {:else}
          <div class="answer"><Prose text={l.text} /></div>
          <button class="link" onclick={() => keep(i)} disabled={kept.has(i)}>
            {kept.has(i) ? t('interview.kept') : t('interview.keep')}
          </button>
        {/if}
      </div>
    {/each}
    {#if busy}
      <div class="line">
        <span class="who">{name}</span>
        <div class="answer">{#if live}<Prose text={live} live />{:else}<span class="hint">…</span>{/if}</div>
      </div>
    {/if}
  </div>
  <form class="ask" onsubmit={ask}>
    <input class="input" bind:value={draft} placeholder={t('interview.placeholder')} disabled={busy} />
    {#if busy}
      <button class="btn small danger" type="button" onclick={() => ChatService.Abort()}>{t('chat.stop')}</button>
    {:else}
      <button class="btn small" type="submit" disabled={!draft.trim() || !fields().name?.trim()}>{t('interview.ask')}</button>
    {/if}
    {#if lines.length && !busy}
      <button class="btn small ghost" type="button" onclick={restart}>{t('interview.restart')}</button>
    {/if}
  </form>
  {#if errorCode && errorCode !== 'ERR_LLM_ABORTED'}<p class="error">{tError(errorCode)}</p>{/if}
</div>

<style>
  .interview {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }

  .hint {
    margin: 0;
  }

  .talk {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    max-block-size: 26rem;
    overflow-y: auto;
  }

  .line {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    padding: 0.5rem 0.7rem;
    border-radius: 8px;
    background: var(--bg);
  }

  .line.me {
    background: color-mix(in srgb, var(--accent) 10%, var(--bg));
  }

  .line p {
    margin: 0;
  }

  .who {
    font-size: 0.72rem;
    font-weight: 600;
    color: var(--fg-faint);
  }

  .ask {
    display: flex;
    gap: 0.4rem;
  }

  .ask .input {
    flex: 1;
  }

  .link {
    align-self: flex-start;
    padding: 0;
    border: none;
    background: none;
    font-size: 0.75rem;
    color: var(--fg-muted);
    cursor: pointer;
  }

  .link:hover:not(:disabled) {
    color: var(--accent);
  }

  .link:disabled {
    cursor: default;
    color: var(--fg-faint);
  }
</style>
