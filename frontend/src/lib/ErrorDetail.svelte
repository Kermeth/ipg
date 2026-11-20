<script lang="ts">
  import { t } from './i18n/index.svelte';
  import { copyText } from './clipboard';

  // What the server said about a failure, folded away: the translated message is what the
  // user reads, this is for finding out why.
  let { text }: { text: string } = $props();
  let copied = $state(false);

  async function copy() {
    copied = await copyText(text);
    if (copied) setTimeout(() => (copied = false), 1500);
  }
</script>

{#if text}
  <details class="detail">
    <summary>{t('error.details')}</summary>
    <pre>{text}</pre>
    <button class="link" onclick={copy}>{copied ? t('img.copied') : t('error.copy')}</button>
  </details>
{/if}

<style>
  .detail {
    font-size: 0.8rem;
    color: var(--fg-muted);
  }

  summary {
    cursor: pointer;
  }

  pre {
    margin: 0.3rem 0;
    padding: 0.4rem 0.5rem;
    max-block-size: 12rem;
    overflow: auto;
    white-space: pre-wrap;
    word-break: break-word;
    user-select: text;
    background: var(--bg-input);
    border-radius: 4px;
  }

  .link {
    background: none;
    border: none;
    padding: 0;
    color: var(--accent);
    cursor: pointer;
    font: inherit;
  }
</style>
