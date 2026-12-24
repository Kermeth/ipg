<script lang="ts">
  // On the world list: asks once whether ipg may look for new versions, and says when there is
  // one. In Settings: the same, always there, with a button to look now.
  import { Browser } from '@wailsio/runtime';
  import { SettingsService } from '../../bindings/ipg/internal/app';
  import type { UpdateStatus } from '../../bindings/ipg/internal/app/models';
  import { codeOf } from './errors';
  import { t, tError } from './i18n/index.svelte';

  let { settings = false, askNow = true }: {
    settings?: boolean;
    /** False keeps the question back: a first start has enough on it. */
    askNow?: boolean;
  } = $props();

  let status = $state<UpdateStatus | null>(null);
  let hidden = $state(false);
  let busy = $state(false);
  let looked = $state(false);
  let errorCode = $state('');

  $effect(() => {
    SettingsService.Updates().then((s) => {
      status = s;
      daily();
    }, () => {});
  });

  // GitHub may take long to answer, so what is known shows first and nothing waits for this.
  function daily() {
    if (status?.check !== 'on') return;
    SettingsService.DailyUpdateCheck().then((s) => (status = s), () => {});
  }

  async function turn(on: boolean) {
    if (await run(() => SettingsService.SetUpdateCheck(on))) daily();
  }

  async function run(call: () => Promise<UpdateStatus>): Promise<boolean> {
    busy = true;
    errorCode = '';
    looked = false;
    try {
      status = await call();
      return true;
    } catch (e) {
      errorCode = codeOf(e);
      return false;
    } finally {
      busy = false;
    }
  }

  async function open() {
    if (!status) return;
    try {
      await Browser.OpenURL(status.page);
    } catch {
      errorCode = 'ERR_INTERNAL';
    }
  }
</script>

{#if status}
  {#if settings}
    <label class="check">
      <input type="checkbox" checked={status.check === 'on'} disabled={busy}
        onchange={(e) => turn(e.currentTarget.checked)} />
      <span>{t('update.toggle')}</span>
    </label>
    <span class="hint">{t('update.hint')}</span>
    <div class="row">
      <button type="button" class="btn small ghost" disabled={busy}
        onclick={async () => (looked = await run(() => SettingsService.CheckUpdates()))}>{t('update.now')}</button>
      {#if status.newer}
        <span>{t('update.newer', { version: status.newer })}</span>
        <button type="button" class="btn small" onclick={open}>{t('update.open')}</button>
      {:else if looked}
        <span class="hint" role="status">{t('update.none')}</span>
      {/if}
      {#if errorCode}<span class="bad" role="alert">{tError(errorCode)}</span>{/if}
    </div>
  {:else if status.newer && !hidden}
    <p class="notice" role="status">
      {t('update.newer', { version: status.newer })}
      <button class="btn small" onclick={open}>{t('update.open')}</button>
      <button class="icon-btn" onclick={() => (hidden = true)} aria-label={t('cast.dismiss')}>×</button>
    </p>
  {:else if status.check === '' && askNow}
    <p class="notice">
      {t('update.ask')}
      <button class="btn small ghost" disabled={busy} onclick={() => turn(true)}>{t('update.yes')}</button>
      <button class="btn small ghost" disabled={busy} onclick={() => turn(false)}>{t('update.no')}</button>
    </p>
  {/if}
{/if}

<style>
  .notice, .row { display: flex; align-items: center; flex-wrap: wrap; gap: 0.6rem; margin: 0; }
  .notice { color: var(--fg-muted); font-size: 0.9rem; }
  .check { display: flex; align-items: center; gap: 0.5rem; }
  .hint { color: var(--fg-muted); font-size: 0.85rem; }
  .bad { color: var(--bad); font-size: 0.85rem; }
</style>
