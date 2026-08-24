<script lang="ts">
  import { t } from './i18n/index.svelte';
  import Proposals from './Proposals.svelte';

  // Everything the scene-end passes produce has always landed in a tab the player was not
  // looking at: the chronicler's proposals in the journal, the plot checker's notes in the
  // world. A scene that suggested three places and a finished quest looked, from the play
  // screen, exactly like a scene that suggested nothing.
  //
  // The counts come from PlayView rather than from a call of this component's own, so the bar
  // cannot disagree with the transcript it sits under.
  let {
    campaignId,
    proposals = 0,
    contradictions = 0,
    // Bumped by the caller when a scene ends, which is both when new ones appear and the one
    // moment the panel should open itself.
    revision = 0,
    onChange = undefined,
    onOpenWorld = undefined,
  }: {
    campaignId: string;
    proposals?: number;
    contradictions?: number;
    revision?: number;
    onChange?: (() => void) | undefined;
    onOpenWorld?: (() => void) | undefined;
  } = $props();

  let open = $state(false);
  // Opened on a scene end and not on an ordinary turn. A bar that unfolded itself every turn
  // would push the composer down the screen for something the player already ruled on; one
  // that never unfolded would be the journal again, one click closer.
  // Plain, not $state: nothing renders from it, and making it reactive would put the effect
  // in its own dependency list. Undefined until the first run, so mounting on a campaign that
  // already has proposals waiting shows the bar rather than unfolding over the composer.
  let seen: number | undefined;
  $effect(() => {
    const at = revision;
    if (seen !== undefined && at !== seen) open = true;
    seen = at;
  });

  const waiting = $derived(proposals + contradictions);
</script>

{#if waiting > 0}
  <section class="review" class:open>
    <button class="bar" onclick={() => (open = !open)} aria-expanded={open}>
      <span class="dot"></span>
      <span class="what">{t('review.waiting', { n: waiting })}</span>
      <span class="toggle">{open ? t('rail.less') : t('review.open')}</span>
    </button>

    {#if open}
      <div class="body">
        <Proposals {campaignId} {revision} {onChange} />

        {#if contradictions > 0}
          <!-- Counted here and reviewed in the World tab, deliberately: a continuity note
               cites a rule id and means nothing without the rule, so a dismiss button with
               that rule off screen would only ever be used to clear a warning unread. -->
          <div class="note">
            <p class="line">{t('review.contradictions', { n: contradictions })}</p>
            <p class="why">{t('review.contradictionsHint')}</p>
            {#if onOpenWorld}
              <button class="link" onclick={onOpenWorld}>{t('review.openWorld')}</button>
            {/if}
          </div>
        {/if}
      </div>
    {/if}
  </section>
{/if}

<style>
  .review {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    border: 1px solid color-mix(in srgb, var(--accent) 32%, var(--border));
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .bar {
    display: flex;
    align-items: center;
    gap: 0.55rem;
    inline-size: 100%;
    padding-block: 0.5rem;
    padding-inline: 0.8rem;
    border: 0;
    border-radius: 10px;
    background: none;
    color: var(--fg);
    font: inherit;
    font-size: 0.86rem;
    text-align: start;
    cursor: pointer;
  }

  .dot {
    flex: none;
    inline-size: 0.45rem;
    block-size: 0.45rem;
    border-radius: 50%;
    background: var(--accent);
  }

  .what {
    flex: 1;
    min-inline-size: 0;
  }

  .toggle {
    flex: none;
    color: var(--fg-muted);
    font-size: 0.78rem;
    text-decoration: underline;
  }

  .body {
    display: flex;
    flex-direction: column;
    gap: 0.7rem;
    padding-block-end: 0.8rem;
    padding-inline: 0.8rem;
  }

  .note {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
    padding-block-start: 0.6rem;
    border-block-start: 1px solid var(--border);
  }

  .line {
    margin: 0;
    font-size: 0.86rem;
  }

  .why {
    margin: 0;
    font-size: 0.78rem;
    color: var(--fg-faint);
  }

  .link {
    align-self: flex-start;
    margin-block-start: 0.2rem;
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg-muted);
    font: inherit;
    font-size: 0.8rem;
    text-decoration: underline;
    cursor: pointer;
  }

  .link:hover {
    color: var(--fg);
  }
</style>
