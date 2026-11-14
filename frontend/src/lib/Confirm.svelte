<script lang="ts">
  // The one confirmation of the app (see confirm.svelte.ts): opens under the element that
  // asked, or above it when there is no room, and always inside the window.
  import { tick, untrack } from 'svelte';
  import { asking } from './asking.svelte';
  import { t } from './i18n/index.svelte';

  const q = $derived(asking.current);
  let box: HTMLDivElement | undefined = $state();
  let okBtn: HTMLButtonElement | undefined = $state();
  let cancelBtn: HTMLButtonElement | undefined = $state();
  let pos = $state({ top: 0, left: 0, placed: false });
  let checked = $state(false);
  let returnTo: Element | null = null;

  const GAP = 8;
  const EDGE = 12;

  async function place() {
    pos.placed = false;
    await tick();
    if (!box || !q) return;
    const w = box.offsetWidth;
    const h = box.offsetHeight;
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    const r = q.anchor?.getBoundingClientRect();
    let top: number;
    let left: number;
    if (r && r.width + r.height > 0) {
      top = r.bottom + GAP + h <= vh - EDGE ? r.bottom + GAP : r.top - GAP - h;
      left = r.left + r.width / 2 - w / 2;
    } else {
      top = (vh - h) / 2;
      left = (vw - w) / 2;
    }
    pos = {
      top: Math.min(Math.max(top, EDGE), vh - h - EDGE),
      left: Math.min(Math.max(left, EDGE), vw - w - EDGE),
      placed: true,
    };
    // Focus only once it is drawn: a hidden button cannot take it.
    await tick();
    requestAnimationFrame(() => (q?.danger ? cancelBtn : okBtn)?.focus());
  }

  // A new question: only that is tracked, since placing it writes the position.
  $effect(() => {
    const current = q;
    if (!current) return;
    untrack(() => {
      checked = current.check?.value ?? false;
      returnTo = current.anchor;
      void place();
    });
  });

  function answer(ok: boolean) {
    const current = q;
    if (!current) return;
    current.answer(ok, checked);
    if (returnTo instanceof HTMLElement && returnTo.isConnected) returnTo.focus();
    returnTo = null;
  }

  // Registered for the capture phase, so it runs before any screen's own key handling.
  $effect(() => {
    window.addEventListener('keydown', keydown, true);
    return () => window.removeEventListener('keydown', keydown, true);
  });

  // While it is open it owns the keyboard: Esc says no, and no screen's shortcut fires.
  function keydown(e: KeyboardEvent) {
    if (!q) return;
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      answer(false);
    } else if (e.altKey || e.key === 'F1' || (e.ctrlKey && e.key === '/')) {
      e.preventDefault();
      e.stopPropagation();
    }
  }
</script>

<svelte:window onresize={() => q && void place()} />

{#if q}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="catcher" onclick={() => answer(false)}></div>
  <div
    class="ask"
    bind:this={box}
    role="alertdialog"
    aria-modal="true"
    aria-labelledby="confirm-message"
    style:top="{pos.top}px"
    style:left="{pos.left}px"
    style:visibility={pos.placed ? 'visible' : 'hidden'}
  >
    <p id="confirm-message">{q.message}</p>
    {#if q.check}
      <label class="check">
        <input type="checkbox" bind:checked />
        <span>{q.check.label}</span>
      </label>
    {/if}
    <div class="row">
      <button class="btn small" class:danger={q.danger} bind:this={okBtn} onclick={() => answer(true)}>
        {q.ok || t('confirm.ok')}
      </button>
      <button class="btn small ghost" bind:this={cancelBtn} onclick={() => answer(false)}>{t('chat.cancel')}</button>
    </div>
  </div>
{/if}

<style>
  .catcher {
    position: fixed;
    inset: 0;
    z-index: 900;
  }

  .ask {
    position: fixed;
    z-index: 901;
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    inline-size: max-content;
    max-inline-size: min(24rem, calc(100vw - 24px));
    padding: 0.8rem 0.9rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
    box-shadow: 0 10px 30px rgb(0 0 0 / 0.45);
  }

  p {
    margin: 0;
    line-height: 1.4;
  }

  .check {
    display: flex;
    gap: 0.45rem;
    align-items: flex-start;
    font-size: 0.9rem;
    color: var(--fg-muted);
  }

  .row {
    display: flex;
    gap: 0.4rem;
  }

  /* A destructive answer is filled red here, so it reads as the answer and not a cancel. */
  .btn.danger {
    background: var(--bad);
    border-color: var(--bad);
    color: var(--bg);
    font-weight: 600;
  }
</style>
