<script lang="ts">
  // All there is when the database will not open: what happened, and the copies to go back to.
  // Only BackupService answers here.
  import { BackupService } from '../../bindings/ipg/internal/app';
  import Backups from './Backups.svelte';
  import Confirm from './Confirm.svelte';
  import { t } from './i18n/index.svelte';

  let code = $state('');
  $effect(() => {
    void BackupService.Status().then((s) => (code = s.startError), () => {});
  });
</script>

<main>
  <h1>{t('recovery.title')}</h1>
  <p>{t(code === 'ERR_DATABASE_DAMAGED' ? 'recovery.damaged' : 'recovery.other')}</p>
  <h2>{t('recovery.pick')}</h2>
  <p class="hint">{t('recovery.hint')}</p>
  <Backups recovery />
</main>
<Confirm />

<style>
  main { display: flex; flex-direction: column; gap: 0.8rem; max-inline-size: 44rem; margin: 3rem auto; padding-inline: 1.5rem; }
  h1 { margin: 0; font-size: 1.4rem; }
  h2 { margin: 0.8rem 0 0; font-size: 1.05rem; }
  p { margin: 0; line-height: 1.5; }
  .hint { color: var(--fg-muted); font-size: 0.9rem; }
</style>
