<script lang="ts">
  import { onMount } from 'svelte';
  import { CharacterService, ChatService, MapService } from '../../bindings/ipg/internal/app';
  import type { Conceived } from '../../bindings/ipg/internal/app/models';
  import type { Character, Location } from '../../bindings/ipg/internal/store/models';
  import ConceivedReview from './ConceivedReview.svelte';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  // A character made from a lore entry: the entry is fleshed out into a whole card (its facts
  // kept, the rest invented to fit the world), reviewed, and stored linked to the entry, which
  // then leaves the prompt while they are in the scene. Used for the people the background
  // pass found (New character's ideas) and for any entry picked on the Lore screen.
  let {
    worldId,
    entryId,
    name,
    onadopted,
    onclose,
  }: {
    worldId: string;
    entryId: string;
    /** What to call them while the card is written. */
    name: string;
    /** They were added; id is theirs. */
    onadopted: (id: string) => void;
    onclose: () => void;
  } = $props();

  let conceived = $state<Conceived | null>(null);
  let locations = $state<Location[]>([]);
  let hereId = $state('');
  let cast = $state<Character[]>([]);
  let working = $state('');
  let errorCode = $state('');

  const player = $derived(cast.find((c) => c.isPlayer));
  const others = $derived(cast.filter((c) => !c.isPlayer).map((c) => c.name));

  async function run<T>(label: string, call: () => Promise<T>): Promise<T | undefined> {
    working = label;
    errorCode = '';
    try {
      return await call();
    } catch (e) {
      const code = codeOf(e);
      if (code !== 'ERR_LLM_ABORTED') errorCode = code;
    } finally {
      working = '';
    }
  }

  async function draft() {
    const got = await run(t('newchar.fleshingLore', { name }), () => ChatService.DraftFromLore(worldId, entryId));
    if (got) conceived = got;
  }

  async function adopt(bringIn: boolean) {
    if (!conceived) return;
    const c = conceived;
    const got = await run(t('newchar.adopting'), () => ChatService.AdoptFromLore(worldId, entryId, c, bringIn));
    if (got) onadopted(got.character.id);
  }

  onMount(async () => {
    try {
      const [m, list] = await Promise.all([MapService.View(worldId), CharacterService.List(worldId)]);
      locations = m.locations ?? [];
      hereId = m.hereId;
      cast = list ?? [];
    } catch (e) {
      errorCode = codeOf(e);
    }
    void draft();
  });
</script>

<div class="lore-char">
  <header>
    <h3>{t('lore.makeCharacterTitle', { name })}</h3>
    <button class="icon-btn" onclick={onclose} aria-label={t('chat.cancel')} disabled={!!working}>×</button>
  </header>
  {#if working}
    <div class="working" role="status" aria-live="polite">
      <span>{working}</span>
      <div class="bar" aria-hidden="true"><span></span></div>
      <button class="btn small danger" onclick={() => ChatService.Abort()}>{t('chat.stop')}</button>
    </div>
  {/if}
  {#if errorCode}
    <p class="error">{tError(errorCode)}</p>
    {#if !conceived && !working}
      <div class="row">
        <button class="btn small" onclick={draft}>{t('lore.makeCharacterRetry')}</button>
        <button class="btn small ghost" onclick={onclose}>{t('chat.cancel')}</button>
      </div>
    {/if}
  {/if}
  {#if conceived}
    <ConceivedReview
      {worldId}
      bind:conceived
      {locations}
      {hereId}
      {others}
      playerName={player?.name ?? ''}
      busy={!!working}
      onadopt={adopt}
      onagain={draft}
      onback={onclose}
    />
  {/if}
</div>

<style>
  .lore-char {
    display: flex;
    flex-direction: column;
    gap: 0.8rem;
    padding: 1rem 1.1rem;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--bg-raised);
  }

  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
  }

  h3 {
    margin: 0;
  }

  .row {
    display: flex;
    gap: 0.5rem;
  }

  .working {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    font-size: 0.85rem;
  }

  .bar {
    flex: 1;
    block-size: 3px;
    overflow: hidden;
    border-radius: 2px;
    background: var(--border);
  }

  .bar span {
    display: block;
    inline-size: 30%;
    block-size: 100%;
    background: var(--accent);
    animation: sweep 1.4s ease-in-out infinite;
  }

  @keyframes sweep {
    from {
      transform: translateX(-100%);
    }
    to {
      transform: translateX(340%);
    }
  }
</style>
