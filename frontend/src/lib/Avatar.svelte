<script lang="ts">
  import { portraitFor } from './portraits.svelte';
  import { t } from './i18n/index.svelte';

  let {
    characterId = '',
    version = 0,
    name = '',
    size = 'md',
    narrator = false,
    onclick = undefined,
  }: {
    characterId?: string;
    version?: number;
    name?: string;
    size?: 'sm' | 'md' | 'lg';
    // The Narrator is not a character and has no portrait, so they get a mark of their own
    // rather than initials that would read as a person.
    narrator?: boolean;
    onclick?: (() => void) | undefined;
  } = $props();

  const src = $derived(narrator ? '' : portraitFor(characterId, version));

  // Initials from the first two words, so "Torvin Blackhand" is TB and "Torvin" is T.
  const initials = $derived(
    name
      .trim()
      .split(/\s+/)
      .slice(0, 2)
      .map((w) => [...w][0] ?? '')
      .join('')
      .toUpperCase(),
  );

  // A stable hue per name: the same character keeps the same colour for the whole campaign,
  // which is most of what makes a placeholder readable as an identity.
  const hue = $derived.by(() => {
    let h = 0;
    for (const ch of name) h = (h * 31 + ch.codePointAt(0)!) % 360;
    return h;
  });
</script>

{#snippet face()}
  {#if src}
    <img {src} alt={t('portrait.of', { name })} />
  {:else if narrator}
    <span class="glyph" aria-hidden="true">✒</span>
  {:else}
    <span class="initials" aria-hidden="true">{initials}</span>
  {/if}
{/snippet}

{#if onclick}
  <button
    class="avatar {size}"
    class:narrator
    style="--hue: {hue}"
    {onclick}
    title={narrator ? t('portrait.narrator') : name}
    aria-label={narrator ? t('portrait.narrator') : name}
  >
    {@render face()}
  </button>
{:else}
  <span
    class="avatar {size}"
    class:narrator
    style="--hue: {hue}"
    title={narrator ? t('portrait.narrator') : name}
  >
    {@render face()}
  </span>
{/if}

<style>
  .avatar {
    display: grid;
    place-items: center;
    inline-size: var(--portrait-size);
    block-size: var(--portrait-size);
    flex: none;
    border-radius: 50%;
    overflow: hidden;
    background: hsl(var(--hue) 30% 22%);
    color: hsl(var(--hue) 55% 82%);
    border: 1px solid var(--border);
    font-weight: 700;
    /* Initials scale with the frame so one component serves the transcript and the sheet. */
    font-size: calc(var(--portrait-size) * 0.38);
    line-height: 1;
    user-select: none;
    padding: 0;
  }

  .sm {
    --portrait-size: 1.75rem;
  }
  .md {
    --portrait-size: 2.5rem;
  }
  .lg {
    --portrait-size: 6rem;
  }

  .narrator {
    background: var(--bg-input);
    color: var(--fg-faint);
  }

  button.avatar {
    cursor: pointer;
    transition: border-color 120ms ease;
  }
  button.avatar:hover {
    border-color: var(--accent);
  }

  img {
    inline-size: 100%;
    block-size: 100%;
    object-fit: cover;
    display: block;
  }

  .glyph {
    font-size: calc(var(--portrait-size) * 0.45);
  }
</style>
