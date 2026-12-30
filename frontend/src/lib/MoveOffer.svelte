<script lang="ts">
  // The player's words name a place nearby: offer to go, with whom they choose. Nothing moves
  // until they say so, and sending the message as it is remains one key away.
  import type { CastEntry } from '../../bindings/ipg/internal/app/models';
  import Companions from './Companions.svelte';
  import { t } from './i18n/index.svelte';

  let { name, present, ongo, ondismiss }: {
    name: string;
    present: CastEntry[];
    ongo: (companions: string[]) => void;
    ondismiss: () => void;
  } = $props();

  let going = $state<string[]>([]);
</script>

<div class="offer" role="group" aria-label={t('offer.go', { name })}>
  <button type="button" class="btn small" onclick={() => ongo(going)}>{t('offer.go', { name })}</button>
  <Companions {present} bind:going />
  <span class="grow"></span>
  <button type="button" class="icon-btn" onclick={ondismiss} title={t('offer.stay')} aria-label={t('offer.stay')}>×</button>
</div>

<style>
  .offer {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem 0.9rem;
    padding: 0.45rem 0.7rem;
    border: 1px solid color-mix(in srgb, var(--accent) 45%, var(--border));
    border-radius: 8px;
    background: color-mix(in srgb, var(--accent) 10%, transparent);
  }

  .grow {
    flex: 1;
  }
</style>
