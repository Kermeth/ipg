<script lang="ts">
  import { SessionService } from '../../bindings/ipg';
  import type { SceneRecord } from '../../bindings/ipg/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';
  import Objectives from './Objectives.svelte';
  import Proposals from './Proposals.svelte';

  let { campaignId }: { campaignId: string } = $props();

  let scenes = $state<SceneRecord[]>([]);
  let errorCode = $state('');
  let loading = $state(true);

  // Bumped when accepting a proposal changes something this tab shows.
  let revision = $state(0);

  function reload() {
    revision += 1;
  }

  $effect(() => {
    const id = campaignId;
    void revision;
    void (async () => {
      loading = true;
      try {
        scenes = (await SessionService.Journal(id)) ?? [];
        errorCode = '';
      } catch (e) {
        errorCode = codeOf(e);
      } finally {
        loading = false;
      }
    })();
  });

  // Scenes are numbered from the start of the campaign, but the list reads backwards from
  // where the player is now — so the number has to be counted from the other end.
  function ordinal(i: number): number {
    return scenes.length - i;
  }
</script>

<section class="journal">
  <header>
    <h2>{t('journal.title')}</h2>
    <p>{t('journal.hint')}</p>
  </header>

  <!-- What the last scene end suggested, waiting to be ruled on. Above everything else
       because it is the only part of this tab that is asking the player a question. -->
  <Proposals {campaignId} onChange={reload} />

  <!-- What the player is working on sits above what has already happened, because it is the
       half they act on. Both are the campaign's memory of itself. -->
  <Objectives {campaignId} />

  {#if errorCode}
    <p class="error">{tError(errorCode)}</p>
  {:else if loading}
    <p class="muted">{t('journal.loading')}</p>
  {:else if scenes.length === 0}
    <p class="muted">{t('journal.empty')}</p>
  {:else}
    <ol class="scenes">
      {#each scenes as rec, i (rec.scene.id)}
        <li class="scene" class:current={rec.current}>
          <div class="head">
            <span class="ord">{t('journal.ordinal', { n: ordinal(i) })}</span>
            <h3>{rec.scene.title || t('journal.untitled')}</h3>
            {#if rec.current}<span class="badge">{t('journal.current')}</span>{/if}
          </div>
          <p class="meta">{t('journal.turns', { n: rec.turns })}</p>

          {#if rec.scene.summary}
            <p class="summary">{rec.scene.summary}</p>
          {:else if rec.current}
            <p class="muted">{t('journal.stillOpen')}</p>
          {:else}
            <!-- A scene with no summary is worth showing as such: it means the chronicler
                 never ran or never succeeded, and that is a fact about the campaign. -->
            <p class="muted">{t('journal.noSummary')}</p>
          {/if}

          {#if (rec.facts ?? []).length > 0}
            <p class="label">{t('journal.facts')}</p>
            <ul class="facts">
              {#each rec.facts ?? [] as fact, j (j)}
                <li>{fact}</li>
              {/each}
            </ul>
          {/if}
        </li>
      {/each}
    </ol>
  {/if}
</section>

<style>
  .journal {
    display: flex;
    flex-direction: column;
    gap: 1rem;
    max-inline-size: 48rem;
  }

  header h2 { margin: 0; font-size: 1.1rem; }
  header p { margin: 0.2rem 0 0; font-size: 0.85rem; color: var(--fg-faint); }

  .error { margin: 0; color: var(--bad); font-size: 0.9rem; }
  .muted { margin: 0; color: var(--fg-faint); font-size: 0.88rem; }

  .scenes {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .scene {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    padding: 0.8rem 0.95rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .scene.current { border-color: color-mix(in srgb, var(--accent) 45%, var(--border)); }

  .head { display: flex; align-items: baseline; gap: 0.6rem; flex-wrap: wrap; }
  .head h3 { margin: 0; font-size: 1rem; font-weight: 600; }

  .ord {
    font-size: 0.72rem;
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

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

  .meta { margin: 0; font-size: 0.76rem; color: var(--fg-faint); }
  .summary { margin: 0.15rem 0 0; line-height: 1.6; }

  .label {
    margin: 0.4rem 0 0;
    font-size: 0.72rem;
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .facts {
    margin: 0;
    padding-inline-start: 1.1rem;
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    font-size: 0.88rem;
    line-height: 1.5;
    color: var(--fg-muted);
  }
</style>
