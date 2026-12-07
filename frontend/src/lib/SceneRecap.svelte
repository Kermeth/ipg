<script lang="ts">
  // A past scene at the top of the transcript: in the reader, its title and summary; under
  // the open scene, the "Previously" card, folded, with the summary or the scene's last lines.
  import type { PreviousScene, SceneEntry } from '../../bindings/ipg/internal/app/models';
  import Prose from './Prose.svelte';
  import { sceneName, sceneWhen } from './scenes';
  import { t, locale } from './i18n/index.svelte';

  let {
    scene,
    reading = false,
    colourFor,
    open = $bindable(false),
    onback,
    onread,
  }: {
    /** A trail entry in the reader; the Previously card's scene also carries its last lines. */
    scene: SceneEntry | PreviousScene;
    /** The reader's header rather than the Previously card. */
    reading?: boolean;
    /** A speaker's colour, for the Previously card's lines. */
    colourFor?: (speakerId: string) => string;
    /** Whether the Previously card is opened out; the chat owns it, so it stays open across a
     *  visit to the reader and folds for a new scene or world. */
    open?: boolean;
    onback?: () => void;
    onread?: (s: SceneEntry) => void;
  } = $props();

  const tail = $derived('tail' in scene ? (scene.tail ?? []) : []);

  /** The reader's subtitle: the place (when the title is not it), when, how long. */
  function readingHint(s: SceneEntry): string {
    const place = s.title.trim() && s.place ? s.place : '';
    return [place, sceneWhen(s, locale(), t), t('trail.lines', { n: s.story })].filter(Boolean).join(' · ');
  }
</script>

{#if reading}
  <header class="reader-head">
    <div class="reader-title">
      <strong>{sceneName(scene, t)}</strong>
      <span class="hint">{readingHint(scene)}</span>
    </div>
    <button class="btn small ghost" onclick={() => onback?.()}>{t('trail.back')}</button>
  </header>
  <section class="recap">
    {#if scene.summary}
      <span class="recap-label">{t('trail.summary')}</span>
      <p>{scene.summary}</p>
    {:else}
      <p class="hint">{t(`trail.noSummary.${scene.summaryState}`)}</p>
    {/if}
  </section>
{:else}
  <section class="recap previous">
    <button class="recap-toggle" onclick={() => (open = !open)} aria-expanded={open}>
      <span class="recap-label">{t('trail.previously')}</span>
      <span class="recap-name">{sceneName(scene, t)}</span>
      <span class="chev" aria-hidden="true">{open ? '▾' : '▸'}</span>
    </button>
    {#if open}
      {#if scene.summary}
        <p>{scene.summary}</p>
      {:else}
        {#each tail as m (m.id)}
          <div class="tail">
            <span class="tail-name" style:color={colourFor?.(m.speakerId) || undefined}>{m.speakerName}</span>
            <Prose text={m.content} />
          </div>
        {/each}
        <p class="hint">{t('trail.tailHint')}</p>
      {/if}
      <button class="link" onclick={() => onread?.(scene)}>{t('trail.read')}</button>
    {/if}
  </section>
{/if}

<style>
  .reader-head {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding-block-end: 0.4rem;
    border-block-end: 1px solid var(--border);
  }

  .reader-title {
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
    flex: 1;
    min-inline-size: 0;
  }

  .recap {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    margin-block: 0.5rem;
    padding: 0.6rem 0.8rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-raised);
    font-size: 0.9rem;
  }

  .recap p {
    margin: 0;
    line-height: 1.5;
  }

  .recap.previous {
    padding-block: 0.35rem;
  }

  .recap-toggle {
    display: flex;
    align-items: baseline;
    gap: 0.5rem;
    padding: 0;
    border: none;
    background: transparent;
    color: var(--fg-muted);
    font: inherit;
    text-align: start;
    cursor: pointer;
  }

  .recap-label {
    font-size: 0.7rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--fg-faint);
  }

  .recap-name {
    flex: 1;
    min-inline-size: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .chev {
    display: inline-block;
    color: var(--fg-faint);
  }

  .tail {
    font-size: 0.86rem;
    color: var(--fg-muted);
  }

  .tail-name {
    font-weight: 600;
    font-size: 0.8rem;
  }

  .recap .link {
    align-self: flex-start;
    padding: 0;
    border: none;
    background: none;
    color: var(--accent);
    font: inherit;
    font-size: 0.85rem;
    cursor: pointer;
  }
</style>
