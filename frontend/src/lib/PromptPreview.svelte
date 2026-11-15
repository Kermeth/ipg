<script lang="ts">
  import { ChatService } from '../../bindings/ipg/internal/app';
  import type { PromptPreview } from '../../bindings/ipg/internal/app/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  // Exactly what the next reply would send, built by the same code as a real turn.
  let { worldId, addressee, onclose }: { worldId: string; addressee: string; onclose: () => void } = $props();

  let preview = $state<PromptPreview | null>(null);
  let errorCode = $state('');
  let showBlocks = $state(false);

  $effect(() => {
    const [w, a] = [worldId, addressee];
    void (async () => {
      try {
        preview = await ChatService.Preview(w, a);
      } catch (e) {
        errorCode = codeOf(e);
      }
    })();
  });

  const room = $derived(preview ? preview.contextSize - preview.maxTokens : 0);
</script>

<div class="overlay" role="presentation" onclick={onclose}>
  <div class="panel" role="dialog" aria-modal="true" tabindex="-1" onclick={(e) => e.stopPropagation()} onkeydown={(e) => e.key === 'Escape' && onclose()}>
    <header>
      <strong>{t('preview.title')}</strong>
      <button class="icon-btn" onclick={onclose} aria-label={t('chat.cancel')}>×</button>
    </header>
    {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
    {#if preview}
      <div class="stats">
        <span>{t('preview.speaker', { name: preview.speakerName })}</span>
        <span>{t('preview.tokens', { n: preview.tokens, room })}</span>
        <span>{t('preview.history', { used: preview.historyUsed, dropped: preview.historyDropped })}</span>
        {#if preview.ghosted}<span>{t('preview.ghosted', { n: preview.ghosted })}</span>{/if}
        <button class="icon-btn" onclick={() => (showBlocks = !showBlocks)}>{t('preview.blocks')}</button>
      </div>
      {#if showBlocks}
        <table class="blocks">
          <tbody>
            {#each preview.blocks ?? [] as b (b.identifier)}
              <tr><td>{b.name}</td><td class="n">{b.tokens}</td></tr>
            {/each}
          </tbody>
        </table>
      {/if}
      {#if preview.banned?.length}
        <p class="banned">
          <strong>{preview.banMode === 'ban' ? t('preview.banned') : t('preview.avoided')}</strong>
          {#if preview.repeats}<span class="repeats">{t('preview.repeats', { n: preview.repeats })}</span>{/if}
          {preview.banned.join(' · ')}
        </p>
      {/if}
      <p class="hint">{t('preview.hint')}</p>
      <div class="messages">
        {#each preview.messages ?? [] as m, i (i)}
          <div class="msg {m.role}">
            <span class="role">{m.role}</span>
            <pre>{m.content}</pre>
          </div>
        {/each}
      </div>
    {/if}
  </div>
</div>

<style>
  .overlay {
    position: fixed;
    inset: 0;
    z-index: 20;
    display: grid;
    place-items: center;
    background: rgb(0 0 0 / 55%);
  }

  .panel {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    inline-size: min(56rem, 92vw);
    block-size: min(48rem, 88vh);
    padding: 1rem 1.1rem;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--bg);
  }

  header {
    display: flex;
    justify-content: space-between;
    align-items: center;
  }

  .stats {
    display: flex;
    flex-wrap: wrap;
    gap: 1rem;
    align-items: center;
    font-size: 0.88rem;
    color: var(--fg-muted);
  }

  .blocks {
    font-size: 0.85rem;
    border-collapse: collapse;
  }

  .blocks td {
    padding: 0.1rem 0.6rem 0.1rem 0;
  }

  .blocks .n {
    text-align: end;
    color: var(--fg-faint);
    font-variant-numeric: tabular-nums;
  }

  .banned {
    margin: 0;
    font-size: 0.82rem;
    color: var(--fg-muted);
    max-block-size: 5.5rem;
    overflow-y: auto;
  }

  .banned strong {
    color: var(--fg);
    margin-inline-end: 0.4rem;
  }

  .repeats {
    margin-inline-end: 0.4rem;
    color: var(--fg-faint);
  }

  .messages {
    flex: 1;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .msg {
    padding: 0.5rem 0.7rem;
    border-radius: 8px;
    border-inline-start: 3px solid var(--border);
    background: var(--bg-raised);
  }

  .msg.user {
    border-inline-start-color: var(--accent);
  }

  .msg.assistant {
    border-inline-start-color: var(--ok);
  }

  .role {
    font-size: 0.72rem;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--fg-faint);
  }

  pre {
    margin: 0.25rem 0 0;
    white-space: pre-wrap;
    word-break: break-word;
    font-family: ui-monospace, 'Cascadia Mono', Consolas, monospace;
    font-size: 0.82rem;
    line-height: 1.45;
  }
</style>
