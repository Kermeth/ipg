<script lang="ts">
  // The copies of the database, and the deleted worlds that can come back: in Settings, and on
  // the recovery screen when the database will not open.
  import { BackupService } from '../../bindings/ipg/internal/app';
  import type { BackupStatus } from '../../bindings/ipg/internal/app/models';
  import type { Backup } from '../../bindings/ipg/internal/store/models';
  import { ask } from './asking.svelte';
  import { codeOf } from './errors';
  import { locale, t, tError } from './i18n/index.svelte';

  let { recovery = false, onbroughtback }: { recovery?: boolean; onbroughtback?: () => void } = $props();

  let status = $state<BackupStatus | null>(null);
  let errorCode = $state('');
  let note = $state('');
  let busy = $state(false);

  const copies = $derived(status?.backups ?? []);
  const deleted = $derived(status?.deleted ?? []);

  $effect(() => {
    void run(async () => void (status = await BackupService.Status()));
  });

  async function run(call: () => Promise<void>) {
    busy = true;
    errorCode = '';
    note = '';
    try {
      await call();
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  const when = (at: number) =>
    new Date(at * 1000).toLocaleString(locale(), { dateStyle: 'medium', timeStyle: 'short' });
  const size = (n: number) => `${(n / 1048576).toLocaleString(locale(), { maximumFractionDigits: 1 })} MB`;

  async function restore(b: Backup) {
    const text = t(recovery ? 'backup.confirmRecover' : 'backup.confirmRestore', { when: when(b.at) });
    if (!(await ask(text, { ok: t('backup.restore'), danger: !recovery }))) return;
    await run(async () => {
      await BackupService.Restore(b.name);
      note = t('backup.restarting');
    });
  }

  async function startEmpty() {
    if (!(await ask(t('recovery.confirmEmpty'), { ok: t('recovery.empty'), danger: true }))) return;
    await run(async () => {
      await BackupService.Restore('');
      note = t('backup.restarting');
    });
  }

  const bringBack = (file: string) =>
    run(async () => {
      const w = await BackupService.BringBack(file);
      status = await BackupService.Status();
      note = t('backup.back', { name: w.name });
      onbroughtback?.();
    });
</script>

<div class="backups">
  {#if status?.errorCode && !recovery}<p class="bad">{tError(status.errorCode)}</p>{/if}
  {#if copies.length}
    <ul>
      {#each copies as b (b.name)}
        <li>
          <span class="when">{when(b.at)}</span>
          <span class="hint">{t(`backup.kind.${b.kind}`)} · {size(b.size)}</span>
          <button type="button" class="btn small ghost" disabled={busy} onclick={() => restore(b)}>{t('backup.restore')}</button>
        </li>
      {/each}
    </ul>
  {:else if status}
    <p class="hint">{t('backup.none')}</p>
  {/if}

  {#if deleted.length && !recovery}
    <h4>{t('backup.deleted')}</h4>
    <ul>
      {#each deleted as d (d.file)}
        <li>
          <span class="when">{d.name}</span>
          <span class="hint">{when(d.at)}</span>
          <button type="button" class="btn small ghost" disabled={busy} onclick={() => bringBack(d.file)}>{t('backup.bringBack')}</button>
        </li>
      {/each}
    </ul>
  {/if}

  <div class="row">
    {#if !recovery}
      <button type="button" class="btn small ghost" disabled={busy}
        onclick={() => run(async () => void (status = await BackupService.BackUpNow()))}>{t('backup.now')}</button>
    {/if}
    <button type="button" class="btn small ghost" onclick={() => run(() => BackupService.OpenFolder())}>{t('backup.open')}</button>
    {#if recovery && status?.startError === 'ERR_DATABASE_DAMAGED'}
      <button type="button" class="btn small ghost" disabled={busy} onclick={startEmpty}>{t('recovery.empty')}</button>
    {/if}
  </div>
  {#if note}<p class="hint" role="status">{note}</p>{/if}
  {#if errorCode}<p class="bad" role="alert">{tError(errorCode)}</p>{/if}
</div>

<style>
  .backups { display: flex; flex-direction: column; gap: 0.6rem; }
  ul { display: flex; flex-direction: column; gap: 0.35rem; margin: 0; padding: 0; list-style: none; max-block-size: 18rem; overflow-y: auto; }
  li { display: flex; align-items: center; gap: 0.75rem; }
  .when { min-inline-size: 11rem; overflow-wrap: anywhere; }
  li .hint { flex: 1; }
  h4 { margin: 0.4rem 0 0; font-size: 0.92rem; font-weight: 600; }
  p { margin: 0; }
  .hint { color: var(--fg-muted); font-size: 0.85rem; }
  .bad { color: var(--bad); }
  .row { display: flex; flex-wrap: wrap; gap: 0.5rem; }
</style>
