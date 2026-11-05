<script lang="ts">
  import { PortraitService } from '../../bindings/ipg/internal/app';
  import Avatar from './Avatar.svelte';
  import { forgetPortrait } from './portraits.svelte';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  let {
    characterId,
    name,
    version = 0,
    hasPortrait = false,
    onchange,
  }: {
    characterId: string;
    name: string;
    version?: number;
    hasPortrait?: boolean;
    // Fired with the new version so the parent can update its own copy of the character;
    // 0 means the portrait was removed.
    onchange: (version: number) => void;
  } = $props();

  let input: HTMLInputElement | undefined = $state();
  let busy = $state(false);
  let errorCode = $state('');
  let dragging = $state(false);

  async function store(file: File | undefined) {
    if (!file || busy) return;
    busy = true;
    errorCode = '';
    try {
      const dataURL = await read(file);
      const next = await PortraitService.Set(characterId, dataURL);
      // The cached entry is keyed by the old version and can never be read again, so drop it
      // rather than leaving the bytes in memory for the session.
      forgetPortrait(characterId);
      onchange(next);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
      if (input) input.value = '';
    }
  }

  // FileReader rather than a Wails dialog: the webview can read the file itself, so there is
  // no native dialog to wire up and nothing platform-specific in the path.
  function read(file: File): Promise<string> {
    return new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(String(reader.result ?? ''));
      reader.onerror = () => reject(reader.error);
      reader.readAsDataURL(file);
    });
  }

  async function remove() {
    if (busy) return;
    busy = true;
    errorCode = '';
    try {
      await PortraitService.Clear(characterId);
      forgetPortrait(characterId);
      onchange(0);
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  function onDrop(event: DragEvent) {
    event.preventDefault();
    dragging = false;
    void store(event.dataTransfer?.files?.[0]);
  }
</script>

<div class="picker">
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="frame"
    class:dragging
    ondragover={(e) => {
      e.preventDefault();
      dragging = true;
    }}
    ondragleave={() => (dragging = false)}
    ondrop={onDrop}
    title={t('portrait.hint')}
  >
    <Avatar {characterId} {version} {name} size="lg" onclick={() => input?.click()} />
  </div>

  <div class="actions">
    <button type="button" class="ghost" title={t('portrait.hint')} onclick={() => input?.click()} disabled={busy}>
      {hasPortrait ? t('portrait.change') : t('portrait.set')}
    </button>
    {#if hasPortrait}
      <button type="button" class="ghost danger" onclick={remove} disabled={busy}>
        {t('portrait.remove')}
      </button>
    {/if}
    {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
  </div>

  <input
    bind:this={input}
    type="file"
    accept="image/png,image/jpeg,image/gif,image/webp"
    onchange={(e) => store(e.currentTarget.files?.[0])}
  />
</div>

<style>
  /* A column: the portrait over its buttons, so the picker keeps a narrow, fixed width beside
     the form it sits in. How to drop an image is in the tooltips. */
  .picker {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.6rem;
    flex: none;
    max-inline-size: 10rem;
  }

  .frame {
    border-radius: 50%;
    padding: 3px;
    border: 1px dashed transparent;
  }
  .frame.dragging {
    border-color: var(--accent);
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 0.4rem;
  }

  button {
    font: inherit;
    font-size: 0.85rem;
    padding: 0.3rem 0.65rem;
    border-radius: 6px;
    border: 1px solid var(--border);
    background: var(--bg-input);
    color: var(--fg-muted);
    cursor: pointer;
  }
  button:hover:not(:disabled) {
    color: var(--fg);
    border-color: var(--accent);
  }
  button:disabled {
    opacity: 0.5;
    cursor: default;
  }
  button.danger:hover:not(:disabled) {
    color: var(--bad);
    border-color: var(--bad);
  }

  .error { flex-basis: 100%; font-size: 0.8rem; text-align: center; }

  input[type='file'] {
    display: none;
  }
</style>
