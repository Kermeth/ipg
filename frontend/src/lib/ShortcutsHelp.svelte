<script lang="ts">
  // The keyboard shortcuts, listed. F1 or Ctrl+/ opens it; Esc, a click outside or × closes it.
  import { SHORTCUT_GROUPS } from './shortcuts';
  import { t } from './i18n/index.svelte';

  let { onclose }: { onclose: () => void } = $props();

  let panel = $state<HTMLElement>();
  $effect(() => panel?.focus());
</script>

<div class="overlay" role="presentation" onclick={onclose}>
  <div class="panel" role="dialog" aria-modal="true" aria-label={t('keys.title')} tabindex="-1" bind:this={panel}
    onclick={(e) => e.stopPropagation()}
    onkeydown={(e) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        onclose();
      }
    }}>
    <header>
      <strong>{t('keys.title')}</strong>
      <button class="icon-btn" onclick={onclose} aria-label={t('chat.cancel')}>×</button>
    </header>
    <div class="groups">
      {#each SHORTCUT_GROUPS as g (g.id)}
        <section>
          <h3>{t(`keys.group.${g.id}`)}</h3>
          <dl>
            {#each g.items as it (it.id)}
              <dt>
                {#each it.keys as k, i (i)}{#if i > 0}<span class="plus">+</span>{/if}<kbd>{k}</kbd>{/each}
              </dt>
              <dd>{t(`keys.${it.id}`)}</dd>
            {/each}
          </dl>
        </section>
      {/each}
    </div>
  </div>
</div>

<style>
  .overlay {
    position: fixed;
    inset: 0;
    z-index: 30;
    display: grid;
    place-items: center;
    background: rgb(0 0 0 / 55%);
  }

  .panel {
    display: flex;
    flex-direction: column;
    gap: 0.8rem;
    inline-size: min(44rem, calc(100vw - 2rem));
    max-block-size: 88vh;
    overflow-y: auto;
    padding: 1rem 1.2rem 1.2rem;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--bg);
    outline: none;
  }

  header {
    display: flex;
    justify-content: space-between;
    align-items: center;
  }

  .groups {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(12.5rem, 1fr));
    gap: 1rem 1.5rem;
  }

  h3 {
    margin: 0 0 0.5rem;
    font-size: 0.72rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--fg-faint);
  }

  dl {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 0.4rem 0.75rem;
    margin: 0;
    align-items: baseline;
  }

  dt {
    white-space: nowrap;
  }

  dd {
    margin: 0;
    font-size: 0.88rem;
    color: var(--fg-muted);
  }

  kbd {
    display: inline-block;
    min-inline-size: 1.5em;
    padding: 0.05rem 0.4rem;
    border: 1px solid var(--border);
    border-block-end-width: 2px;
    border-radius: 5px;
    background: var(--bg-raised);
    font: inherit;
    font-size: 0.78rem;
    text-align: center;
  }

  .plus {
    margin-inline: 0.2rem;
    font-size: 0.75rem;
    color: var(--fg-faint);
  }
</style>
