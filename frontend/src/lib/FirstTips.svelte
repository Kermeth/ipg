<script lang="ts">
  // What to do once the opening scene is written, for somebody who has never played: shown until
  // their first message in any world, or until they close it. Never part of the story.
  import { ChatService } from '../../bindings/ipg/internal/app';
  import type { CastEntry, ChatView } from '../../bindings/ipg/internal/app/models';
  import { t } from './i18n/index.svelte';
  import { mentionName } from './people';

  let { view, npcs, present }: { view: ChatView; npcs: CastEntry[]; present: CastEntry[] } = $props();

  const KEY = 'ipg.tips.first';
  function closed(): boolean {
    try {
      return localStorage.getItem(KEY) !== null;
    } catch {
      return false;
    }
  }

  // Until Go says they have never played, nothing shows.
  let fresh = $state(false);
  const opened = $derived((view.messages ?? []).length > 0 && !(view.messages ?? []).some((m) => m.role === 'player'));
  $effect(() => {
    if (!opened || closed()) return;
    void ChatService.Played().then((yes) => (fresh = !yes)).catch(() => {});
  });

  const who = $derived(present[0] ? mentionName(present[0], npcs, present.map((c) => c.id)) : '');

  function close() {
    fresh = false;
    try {
      localStorage.setItem(KEY, '1');
    } catch {
      // Not kept: they go away with the first message all the same.
    }
  }
</script>

{#if fresh && opened}
  <section class="tips" aria-label={t('tips.title')}>
    <strong>{t('tips.title')}</strong>
    <ul>
      <li>{t('tips.write')}</li>
      {#if who}<li>{t('tips.who', { name: who })}</li>{/if}
      {#if view.location && (view.destinations ?? []).length > 0}<li>{t('tips.travel', { place: view.location.name })}</li>{/if}
    </ul>
    <button type="button" class="btn small ghost" onclick={close}>{t('tips.close')}</button>
  </section>
{/if}

<style>
  .tips {
    display: flex;
    flex-direction: column;
    align-items: start;
    gap: 0.4rem;
    padding: 0.7rem 0.9rem;
    border: 1px solid color-mix(in srgb, var(--accent) 45%, var(--border));
    border-radius: 8px;
    background: color-mix(in srgb, var(--accent) 10%, transparent);
    font-size: 0.9rem;
  }

  ul { margin: 0; padding-inline-start: 1.1rem; line-height: 1.5; }
</style>
