<script lang="ts">
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  // A small "Flag" control for the replay bench: asks what was wrong, then hands the note to
  // flag(), which marks the kept model answer behind the thing it sits on.
  let { flag, label = t('capture.flag') }: { flag: (note: string) => Promise<void>; label?: string } = $props();

  let open = $state(false);
  let note = $state('');
  let saving = $state(false);
  let done = $state(false);
  let errorCode = $state('');

  async function save() {
    saving = true;
    errorCode = '';
    try {
      await flag(note.trim());
      done = true;
      open = false;
      note = '';
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      saving = false;
    }
  }
</script>

{#if done}
  <span class="flagged">⚑ {t('capture.flagged')}</span>
{:else if open}
  <form class="flag" onsubmit={(e) => { e.preventDefault(); void save(); }}>
    <!-- svelte-ignore a11y_autofocus -->
    <input class="input" bind:value={note} placeholder={t('capture.notePlaceholder')} autofocus
      onkeydown={(e) => { if (e.key === 'Escape') { e.stopPropagation(); open = false; } }} />
    <button class="link" type="submit" disabled={saving}>{t('capture.save')}</button>
    <button class="link" type="button" onclick={() => (open = false)}>{t('capture.cancel')}</button>
    {#if errorCode}<span class="bad">{tError(errorCode)}</span>{/if}
  </form>
{:else}
  <button class="link flag-btn" title={t('capture.flagTitle')} onclick={() => (open = true)}>⚑ {label}</button>
{/if}

<style>
  .flag {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem;
    margin-block-start: 0.35rem;
  }

  .flag .input {
    flex: 1;
    min-inline-size: 10rem;
    padding: 0.3rem 0.5rem;
    font-size: 0.82rem;
  }

  .link {
    padding: 0;
    border: none;
    background: none;
    color: var(--fg-muted);
    font: inherit;
    font-size: 0.78rem;
    cursor: pointer;
  }

  .link:hover {
    color: var(--fg);
  }

  .flag-btn,
  .flagged {
    font-size: 0.75rem;
    color: var(--fg-faint);
  }

  .bad {
    color: var(--bad);
    font-size: 0.78rem;
  }
</style>
