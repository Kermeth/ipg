<script lang="ts">
  // A world's name, description and rules, edited at any time over whatever is on screen. The
  // next reply reads them as saved.
  import { WorldService } from '../../bindings/ipg/internal/app';
  import type { World } from '../../bindings/ipg/internal/store/models';
  import { ask } from './asking.svelte';
  import { codeOf } from './errors';
  import { t, tError } from './i18n/index.svelte';
  import { estimateTokens } from './tokens';

  let { world, onsaved, onclose }: { world: World; onsaved: (w: World) => void; onclose: () => void } = $props();

  // Rules are in every reply, so a long list is called out.
  const MANY = 400;

  // Copied once: the dialog is made anew each time it opens.
  // svelte-ignore state_referenced_locally
  const was = { name: world.name, description: world.description, rules: world.rules };
  let name = $state(was.name);
  let description = $state(was.description);
  let rules = $state(was.rules);
  let busy = $state(false);
  let errorCode = $state('');
  let panel = $state<HTMLElement>();

  const dirty = $derived(name !== was.name || description !== was.description || rules !== was.rules);
  const cost = $derived(rules.trim() ? estimateTokens(rules) : 0);

  $effect(() => panel?.focus());

  async function close() {
    if (dirty && !(await ask(t('nav.discard'), { ok: t('confirm.discard'), danger: true }))) return;
    onclose();
  }

  async function save(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    errorCode = '';
    try {
      onsaved(await WorldService.Update(world.id, name, description, rules));
      onclose();
    } catch (err) {
      errorCode = codeOf(err);
    } finally {
      busy = false;
    }
  }
</script>

<div class="overlay" role="presentation" onclick={(e) => e.target === e.currentTarget && panel?.focus()}>
  <div class="panel" role="dialog" aria-modal="true" aria-label={t('worldEdit.title')} tabindex="-1" bind:this={panel}
    onkeydown={(e) => {
      // The chat's shortcuts stay out of the dialog.
      e.stopPropagation();
      if (e.key === 'Escape') void close();
    }}>
    <header>
      <strong>{t('worldEdit.title')}</strong>
      <button class="icon-btn" onclick={close} aria-label={t('chat.cancel')}>×</button>
    </header>
    <form onsubmit={save}>
      <label>
        <span>{t('worlds.name')}</span>
        <input class="input" bind:value={name} disabled={busy} required />
      </label>
      <label>
        <span>{t('worldEdit.description')}</span>
        <textarea class="input" rows="6" bind:value={description} disabled={busy}></textarea>
        <span class="hint">{t('worldEdit.description.hint')}</span>
      </label>
      <label>
        <span>{t('worldEdit.rules')}</span>
        <textarea class="input" rows="6" bind:value={rules} placeholder={t('worldEdit.rules.placeholder')}
          disabled={busy}></textarea>
        <span class="hint">{t('worldEdit.rules.hint')}</span>
        {#if cost > 0}
          <span class="hint" class:many={cost > MANY}>
            {t(cost > MANY ? 'worldEdit.rules.many' : 'worldEdit.rules.cost', { n: cost })}
          </span>
        {/if}
      </label>
      {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
      <div class="row">
        <button type="submit" class="btn" disabled={busy || !dirty || !name.trim()}>{t('cast.save')}</button>
        <button type="button" class="btn ghost" disabled={busy} onclick={close}>{t('chat.cancel')}</button>
      </div>
    </form>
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
    --wails-draggable: no-drag;
  }

  .panel {
    display: flex;
    flex-direction: column;
    gap: 0.8rem;
    inline-size: min(44rem, calc(100vw - 2rem));
    max-block-size: 90vh;
    overflow-y: auto;
    padding: 1rem 1.2rem 1.2rem;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--bg);
  }

  .panel:focus { outline: none; }
  header { display: flex; align-items: center; justify-content: space-between; }
  form { display: flex; flex-direction: column; gap: 0.9rem; }
  label { display: flex; flex-direction: column; gap: 0.3rem; font-size: 0.9rem; }
  textarea { resize: vertical; }
  .hint { color: var(--fg-muted); font-size: 0.85rem; line-height: 1.45; }
  .many, .error { color: var(--bad); }
  .error { margin: 0; }
  .row { display: flex; gap: 0.6rem; }
</style>
