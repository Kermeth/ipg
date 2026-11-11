<script lang="ts">
  // A place's backdrop, in the Map's side panel: the picture drawn behind the stage while a
  // scene is there. From a file or an https link; Go scales and checks it either way.
  import { ImageService, PortraitService } from '../../bindings/ipg/internal/app';
  import { copyText } from './clipboard';
  import type { Location } from '../../bindings/ipg/internal/store/models';
  import { backdropFor } from './portraits.svelte';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  let { place, onchange }: { place: Location; onchange: () => void } = $props();

  let busy = $state(false);
  let errorCode = $state('');
  let linking = $state(false);
  let link = $state('');
  let fileInput: HTMLInputElement | undefined = $state();

  const src = $derived(place.hasBackdrop ? backdropFor(place.id, place.backdropVersion) : '');

  async function run(call: () => Promise<unknown>) {
    busy = true;
    errorCode = '';
    try {
      await call();
      linking = false;
      link = '';
      onchange();
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  function read(file: File): Promise<string> {
    return new Promise((resolve, reject) => {
      const r = new FileReader();
      r.onload = () => resolve(String(r.result));
      r.onerror = () => reject(r.error);
      r.readAsDataURL(file);
    });
  }

  // A prompt for this place with nobody in it, lit for the story hour, to copy into an image
  // tool. Assembled in Go with no model call.
  let copied = $state(false);
  async function copyPrompt() {
    errorCode = '';
    try {
      const p = await ImageService.BackdropPrompt(place.id);
      if (await copyText(p.positive)) {
        copied = true;
        setTimeout(() => (copied = false), 1800);
      }
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function chosen(e: Event) {
    const input = e.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (file) await run(async () => PortraitService.SetBackdrop(place.id, await read(file)));
  }
</script>

<div class="backdrop">
  <span class="label">{t('map.backdrop')}</span>
  {#if src}
    <img {src} alt={t('map.backdrop')} />
  {:else if !place.hasBackdrop}
    <p class="hint">{t('map.backdrop.none')}</p>
  {/if}
  <div class="row">
    <button class="btn small ghost" disabled={busy} onclick={() => fileInput?.click()}>{t('map.backdrop.choose')}</button>
    <button class="btn small ghost" disabled={busy} onclick={() => (linking = !linking)}>{t('map.backdrop.link')}</button>
    {#if place.hasBackdrop}
      <button class="btn small ghost" disabled={busy} onclick={() => run(() => PortraitService.ClearBackdrop(place.id))}>
        {t('map.backdrop.remove')}
      </button>
    {/if}
    <button class="btn small ghost" disabled={busy} onclick={copyPrompt} title={t('map.backdrop.prompt.hint')}>
      {copied ? t('img.copied') : t('map.backdrop.prompt')}
    </button>
    <input bind:this={fileInput} type="file" accept="image/png,image/jpeg,image/webp,image/gif" hidden onchange={chosen} />
  </div>
  {#if linking}
    <form class="row" onsubmit={(e) => { e.preventDefault(); if (link.trim()) void run(() => PortraitService.FetchBackdrop(place.id, link)); }}>
      <input class="input grow" type="url" bind:value={link} placeholder="https://…" />
      <button class="btn small" disabled={busy || !link.trim()}>{t('map.backdrop.fetch')}</button>
    </form>
  {/if}
  {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}
</div>

<style>
  .backdrop {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
  }

  img {
    inline-size: 100%;
    aspect-ratio: 16 / 9;
    object-fit: cover;
    border-radius: 8px;
    border: 1px solid var(--border);
  }

  .row {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
  }

  .grow {
    flex: 1;
    min-inline-size: 0;
  }

  .label {
    font-size: 0.8rem;
    color: var(--fg-muted);
  }

  .hint {
    margin: 0;
  }
</style>
