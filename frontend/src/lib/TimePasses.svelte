<script lang="ts">
  import { SessionService } from '../../bindings/ipg';
  import type { TickReport } from '../../bindings/ipg/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  let { campaignId, onDone }: { campaignId: string; onDone: () => void } = $props();

  let elapsed = $state('');
  let running = $state(false);
  let report = $state<TickReport | null>(null);
  let revealed = $state(false);
  let errorCode = $state('');

  async function advance() {
    running = true;
    revealed = false;
    errorCode = '';
    try {
      report = await SessionService.AdvanceWorld(campaignId, elapsed);
      onDone();
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      running = false;
    }
  }
</script>

<section class="panel">
  <h3>{t('tick.title')}</h3>
  <p class="hint">{t('tick.hint')}</p>

  {#if errorCode}
    <p class="error">{tError(errorCode)}</p>
  {/if}

  <div class="row">
    <input bind:value={elapsed} placeholder={t('tick.elapsedPlaceholder')}
           aria-label={t('tick.elapsed')} disabled={running} />
    <button onclick={advance} disabled={running}>
      {running ? t('tick.running') : t('tick.go')}
    </button>
  </div>

  {#if report}
    {#if report.moved === 0}
      <p class="result">{t('tick.nothing')}</p>
    {:else}
      <p class="result">
        {t('tick.moved', { n: report.moved })}
        {#if report.skipped > 0}<span class="faint"> · {t('tick.skipped', { n: report.skipped })}</span>{/if}
      </p>

      <!-- Hidden by default. Knowing what happened off-screen is exactly the discovery this
           feature exists to create, so revealing it is a deliberate act, not the default. -->
      <button class="ghost small" onclick={() => (revealed = !revealed)}>
        {revealed ? t('tick.hide') : t('tick.reveal')}
      </button>

      {#if revealed}
        <div class="spoiler">
          <p class="warn">{t('tick.spoiler')}</p>
          <ul>
            {#each report.events ?? [] as event, i (i)}
              <li>{event}</li>
            {/each}
          </ul>
        </div>
      {/if}
    {/if}
  {/if}
</section>

<style>
  .panel {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    padding: 1rem 1.1rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  h3 { margin: 0; font-size: 1rem; font-weight: 600; }
  .hint { margin: 0; font-size: 0.8rem; color: var(--fg-faint); line-height: 1.45; }
  .error { margin: 0; color: var(--bad); font-size: 0.9rem; }
  .result { margin: 0; font-size: 0.92rem; }
  .faint { color: var(--fg-faint); font-size: 0.85rem; }
  .warn { margin: 0 0 0.4rem; font-size: 0.78rem; color: var(--bad); }

  .row { display: flex; gap: 0.5rem; }
  .row input { flex: 1; }

  input {
    padding-block: 0.5rem;
    padding-inline: 0.7rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
  }

  button {
    padding-block: 0.5rem;
    padding-inline: 0.9rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: var(--accent);
    color: var(--accent-fg);
    font: inherit;
    font-weight: 600;
    cursor: pointer;
    white-space: nowrap;
  }

  button:disabled { opacity: 0.55; cursor: default; }
  button.ghost { background: transparent; border-color: var(--border); color: var(--fg); align-self: flex-start; }
  button.small { font-size: 0.82rem; padding-block: 0.3rem; }

  .spoiler {
    padding: 0.7rem 0.85rem;
    border: 1px dashed color-mix(in srgb, var(--bad) 40%, var(--border));
    border-radius: 8px;
  }

  .spoiler ul {
    margin: 0;
    padding-inline-start: 1.1rem;
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    font-size: 0.88rem;
    line-height: 1.5;
    color: var(--fg-muted);
  }
</style>
