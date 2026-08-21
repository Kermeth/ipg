<script lang="ts">
  import type { Palette } from '../../bindings/ipg/internal/theme/models';
  import { palettes, activeId, choose, save, remove, preview, revert } from './theme.svelte';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import Prose from './Prose.svelte';

  let errorCode = $state('');
  let busy = $state(false);
  // The palette being edited, or null when the list is just being browsed. A draft with an
  // empty id is a new palette; one with an id is an edit of an existing custom palette.
  let draft = $state<Palette | null>(null);

  // A line that exercises all three colours at once. Written here rather than pulled from the
  // transcript so the editor shows the same thing every time and the choice is comparable.
  const sample = $derived(t('palette.sample'));

  const swatches = $derived([
    { key: 'action' as const, label: t('palette.action') },
    { key: 'speech' as const, label: t('palette.speech') },
    { key: 'plain' as const, label: t('palette.plain') },
  ]);

  async function run(fn: () => Promise<void>) {
    busy = true;
    errorCode = '';
    try {
      await fn();
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  function startNew() {
    // Seeded from whatever is in force, so a new palette begins as a readable one rather
    // than as three arbitrary colours the user has to fix before they can see anything.
    const base = palettes().find((p) => p.id === activeId()) ?? palettes()[0];
    draft = { ...base, id: '', name: t('palette.newName'), builtIn: false };
    preview(draft);
  }

  function startCopy(p: Palette) {
    // The only way to change a built-in: take a copy and edit that.
    draft = { ...p, id: '', name: t('palette.copyName', { name: p.name }), builtIn: false };
    preview(draft);
  }

  function startEdit(p: Palette) {
    draft = { ...p };
    preview(draft);
  }

  function cancel() {
    draft = null;
    errorCode = '';
    revert();
  }

  // Every keystroke on a colour input repaints the document, so the transcript behind the
  // settings screen is the preview. Nothing is written until Save.
  function touch() {
    if (draft) preview(draft);
  }

  async function commit() {
    if (!draft) return;
    const p = draft;
    await run(async () => {
      await save(p);
      draft = null;
    });
    // A save the backend refused leaves the document painted with a palette that was never
    // stored, so put the real one back.
    if (errorCode) revert();
  }

  async function del(p: Palette) {
    if (!confirm(t('palette.confirmDelete', { name: p.name }))) return;
    await run(() => remove(p.id));
  }
</script>

<section class="palettes">
  <div class="head">
    <span class="label">{t('palette.title')}</span>
    {#if !draft}
      <button class="ghost" onclick={startNew} disabled={busy}>{t('palette.new')}</button>
    {/if}
  </div>
  <span class="hint">{t('palette.hint')}</span>

  {#if errorCode}
    <p class="error">{tError(errorCode)}</p>
  {/if}

  {#if draft}
    {@const editing = draft}
    <div class="editor">
      <label class="field">
        <span class="label">{t('palette.name')}</span>
        <input bind:value={editing.name} maxlength="40" spellcheck="false" />
      </label>

      <div class="swatches">
        {#each swatches as swatch (swatch.key)}
          <label class="swatch">
            <input type="color" bind:value={editing[swatch.key]} oninput={touch} />
            <span>{swatch.label}</span>
            <code>{editing[swatch.key]}</code>
          </label>
        {/each}
      </div>

      <div class="preview"><Prose text={sample} /></div>

      <div class="row">
        <button onclick={commit} disabled={busy || !editing.name.trim()}>
          {t('palette.save')}
        </button>
        <button class="ghost" onclick={cancel} disabled={busy}>{t('palette.cancel')}</button>
      </div>
    </div>
  {:else}
    <ul class="list">
      {#each palettes() as p (p.id)}
        <li class="item" class:active={p.id === activeId()}>
          <button
            class="pick"
            onclick={() => run(() => choose(p.id))}
            disabled={busy}
            aria-pressed={p.id === activeId()}
          >
            <span class="chips">
              <span class="chip" style:background={p.action}></span>
              <span class="chip" style:background={p.speech}></span>
              <span class="chip" style:background={p.plain}></span>
            </span>
            <span class="name">{p.name}</span>
            {#if p.id === activeId()}<span class="badge">{t('palette.inUse')}</span>{/if}
          </button>
          <span class="actions">
            {#if p.builtIn}
              <!-- A built-in is a fixed point: it can be taken as a starting point but never
                   changed, so "Ink" always means Ink. -->
              <button class="link" onclick={() => startCopy(p)} disabled={busy}>
                {t('palette.duplicate')}
              </button>
            {:else}
              <button class="link" onclick={() => startEdit(p)} disabled={busy}>
                {t('palette.edit')}
              </button>
              <button class="link" onclick={() => del(p)} disabled={busy}>
                {t('palette.delete')}
              </button>
            {/if}
          </span>
        </li>
      {/each}
    </ul>

    <div class="preview"><Prose text={sample} /></div>
  {/if}
</section>

<style>
  .palettes { display: flex; flex-direction: column; gap: 0.6rem; }

  .head { display: flex; align-items: center; justify-content: space-between; gap: 1rem; }

  .label { font-size: 0.85rem; font-weight: 600; color: var(--fg-muted); }
  .hint { font-size: 0.8rem; color: var(--fg-faint); line-height: 1.45; }
  .error { margin: 0; color: var(--bad); font-size: 0.9rem; }

  .list {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .item {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding-inline: 0.5rem;
    border: 1px solid transparent;
    border-radius: 9px;
  }

  .item.active { border-color: color-mix(in srgb, var(--accent) 45%, var(--border)); }

  .pick {
    flex: 1;
    display: flex;
    align-items: center;
    gap: 0.6rem;
    padding-block: 0.5rem;
    padding-inline: 0.15rem;
    border: 0;
    background: none;
    color: var(--fg);
    font: inherit;
    text-align: start;
    cursor: pointer;
  }

  .chips { display: flex; gap: 0.15rem; flex: none; }

  .chip {
    inline-size: 0.85rem;
    block-size: 1.1rem;
    border-radius: 3px;
    border: 1px solid var(--border);
  }

  .name { flex: 1; }

  .badge {
    padding-block: 0.1rem;
    padding-inline: 0.45rem;
    border-radius: 999px;
    background: color-mix(in srgb, var(--accent) 22%, transparent);
    color: var(--accent);
    font-size: 0.7rem;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.05em;
  }

  .actions { display: flex; gap: 0.6rem; flex: none; }

  .editor {
    display: flex;
    flex-direction: column;
    gap: 0.8rem;
    padding: 0.9rem 1rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .field { display: flex; flex-direction: column; gap: 0.4rem; }

  .swatches { display: flex; flex-wrap: wrap; gap: 1rem; }

  .swatch {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    font-size: 0.85rem;
    color: var(--fg-muted);
    cursor: pointer;
  }

  .swatch code {
    font-family: ui-monospace, 'Cascadia Code', Consolas, monospace;
    font-size: 0.78rem;
    color: var(--fg-faint);
  }

  input[type='color'] {
    inline-size: 2.4rem;
    block-size: 1.8rem;
    padding: 2px;
    border: 1px solid var(--border);
    border-radius: 6px;
    background: var(--bg-input);
    cursor: pointer;
  }

  input:not([type='color']) {
    padding-block: 0.5rem;
    padding-inline: 0.7rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
  }

  .preview {
    padding: 0.75rem 0.9rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-input);
  }

  .row { display: flex; gap: 0.5rem; }

  button {
    padding-block: 0.5rem;
    padding-inline: 1rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: var(--accent);
    color: var(--accent-fg);
    font: inherit;
    font-weight: 600;
    cursor: pointer;
  }

  button:disabled { opacity: 0.55; cursor: default; }
  button.ghost { background: transparent; border-color: var(--border); color: var(--fg); }

  button.link {
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg-muted);
    font: inherit;
    font-size: 0.82rem;
    text-decoration: underline;
    cursor: pointer;
  }
</style>
