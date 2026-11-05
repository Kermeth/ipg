<script lang="ts">
  import { t } from './i18n/index.svelte';

  // Short tags as removable chips. Enter, a comma or leaving the field adds what was typed;
  // Backspace in an empty field takes the last chip back into the field for editing.
  let {
    tags = $bindable([]),
    placeholder = '',
    tone = 'neutral',
    label,
  }: {
    tags: string[] | null;
    placeholder?: string;
    tone?: 'good' | 'bad' | 'neutral';
    label: string;
  } = $props();

  const list = $derived(tags ?? []);
  let text = $state('');
  let field: HTMLInputElement | undefined = $state();

  function add(raw: string) {
    const next = raw.split(',').map((x) => x.trim()).filter(Boolean);
    const lower = new Set(list.map((x) => x.toLowerCase()));
    const fresh = next.filter((x) => !lower.has(x.toLowerCase()) && (lower.add(x.toLowerCase()), true));
    if (fresh.length) tags = [...list, ...fresh];
    text = '';
  }

  function remove(i: number) {
    tags = list.filter((_, j) => j !== i);
    field?.focus();
  }

  function onkeydown(e: KeyboardEvent) {
    if (e.key === 'Enter' || e.key === ',') {
      e.preventDefault();
      add(text);
    } else if (e.key === 'Backspace' && text === '' && list.length) {
      e.preventDefault();
      text = list[list.length - 1];
      tags = list.slice(0, -1);
    }
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="tags input {tone}" onclick={() => field?.focus()}>
  {#each list as tag, i (i)}
    <span class="chip">
      {tag}
      <button type="button" class="x" aria-label={t('cast.removeTag', { tag })} onclick={(e) => { e.stopPropagation(); remove(i); }}>×</button>
    </span>
  {/each}
  <input
    bind:this={field}
    bind:value={text}
    aria-label={label}
    placeholder={list.length ? '' : placeholder}
    {onkeydown}
    onblur={() => add(text)}
  />
</div>

<style>
  .tags {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.35rem;
    min-block-size: 2.6rem;
    cursor: text;
  }

  .tags:focus-within {
    border-color: var(--accent);
  }

  input {
    flex: 1;
    min-inline-size: 6rem;
    border: none;
    outline: none;
    background: transparent;
    color: var(--fg);
    font: inherit;
    padding: 0.1rem 0;
  }

  .chip {
    --tint: var(--fg-muted);
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    padding: 0.1rem 0.2rem 0.1rem 0.6rem;
    border-radius: 999px;
    border: 1px solid color-mix(in srgb, var(--tint) 45%, transparent);
    background: color-mix(in srgb, var(--tint) 14%, transparent);
    color: var(--fg);
    font-size: 0.85rem;
    line-height: 1.5;
  }

  .good .chip {
    --tint: var(--ok);
  }

  .bad .chip {
    --tint: var(--bad);
  }

  .x {
    display: grid;
    place-items: center;
    inline-size: 1.2rem;
    block-size: 1.2rem;
    padding: 0;
    border: none;
    border-radius: 50%;
    background: transparent;
    color: var(--fg-muted);
    font-size: 0.95rem;
    line-height: 1;
    cursor: pointer;
  }

  .x:hover {
    background: color-mix(in srgb, var(--tint) 30%, transparent);
    color: var(--fg);
  }
</style>
