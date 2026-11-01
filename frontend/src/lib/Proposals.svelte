<script lang="ts">
  import { ProposalService } from '../../bindings/ipg/internal/app';
  import type { ProposalView, ProposalEntry } from '../../bindings/ipg/internal/app/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  let {
    campaignId,
    // Bumped by the caller after a scene ends, which is when new ones appear.
    revision = 0,
    onChange = undefined,
  }: {
    campaignId: string;
    revision?: number;
    onChange?: (() => void) | undefined;
  } = $props();

  let view = $state<ProposalView | null>(null);
  let errorCode = $state('');
  let busy = $state(false);

  // A proposed place's description and its conditions, by proposal id, once the player has
  // touched them. Held apart from `edits` because the fallback differs: an untouched
  // description keeps what was proposed, and an untouched condition list does too — but a list
  // the player has emptied has to be tellable from one they never opened, since a condition is
  // a rider on every roll made in that room.
  let descs = $state<Record<string, string>>({});
  let conds = $state<Record<string, string[]>>({});

  function condsOf(p: ProposalEntry): string[] {
    return conds[p.id] ?? p.conditions ?? [];
  }

  function dropCondition(p: ProposalEntry, slug: string) {
    conds[p.id] = condsOf(p).filter((c) => c !== slug);
  }

  // What the player has corrected, by proposal id. An EDITABLE review rather than yes/no is
  // the whole difference: it is also the manual fix for a name the model got slightly wrong,
  // which would otherwise have to be dismissed and typed in from scratch elsewhere.
  let edits = $state<Record<string, string>>({});

  const pending = $derived(view?.pending ?? []);

  $effect(() => {
    const id = campaignId;
    void revision;
    void refresh(id);
  });

  async function refresh(id = campaignId) {
    try {
      view = await ProposalService.View(id);
      errorCode = '';
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  function nameOf(p: ProposalEntry): string {
    return edits[p.id] ?? p.name;
  }

  async function accept(p: ProposalEntry) {
    if (busy) return;
    busy = true;
    errorCode = '';
    try {
      await ProposalService.Accept({
        campaignId,
        id: p.id,
        name: nameOf(p),
        description: descs[p.id] ?? '',
        // Null when untouched so the backend keeps what was proposed; an empty ARRAY is the
        // player having removed every condition, which has to be tellable from not looking.
        conditions: conds[p.id] ?? null,
      });
      delete edits[p.id];
      delete descs[p.id];
      delete conds[p.id];
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
    await refresh();
    onChange?.();
  }

  async function dismiss(p: ProposalEntry) {
    if (busy) return;
    busy = true;
    errorCode = '';
    try {
      await ProposalService.Dismiss(campaignId, p.id);
      delete edits[p.id];
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
    await refresh();
    onChange?.();
  }

  // What accepting one actually does, said in the panel rather than discovered afterwards.
  function consequence(p: ProposalEntry): string {
    switch (p.kind) {
      case 'place':
        return t('proposals.placeEffect');
      case 'item':
        return t('proposals.itemEffect', { holder: p.holder });
      case 'objective':
        return t('proposals.objectiveEffect', { status: t(`objectiveStatus.${p.status}`) });
      case 'quest':
        return t('proposals.questEffect');
      case 'stage':
        return t('proposals.stageEffect');
      default:
        return '';
    }
  }
</script>

{#if pending.length > 0 || errorCode}
  <section class="proposals">
    <header>
      <h3>{t('proposals.title')}</h3>
      <p class="hint">{t('proposals.hint')}</p>
    </header>

    {#if errorCode}
      <p class="error">{tError(errorCode)}</p>
    {/if}

    <ul>
      {#each pending as p (p.id)}
        <li>
          <div class="row">
            <span class="kind">{t(`proposalKind.${p.kind}`)}</span>
            {#if p.kind === 'objective' || p.kind === 'stage'}
              <!-- Neither has anything to edit. A close names a quest that already exists, and
                   the only question is whether the scene really settled it. A stage names a
                   stretch of the story the author already wrote, and which one is being closed
                   is a fact about the campaign rather than a field — an editable one would let
                   a click land on a stretch nobody was reading about. -->
              <span class="what">{p.name}</span>
            {:else}
              <input
                value={nameOf(p)}
                oninput={(e) => (edits[p.id] = (e.currentTarget as HTMLInputElement).value)}
                aria-label={t('proposals.name')}
              />
            {/if}
            {#if p.lost}
              <span class="badge">{t('proposals.lost')}</span>
            {/if}
          </div>

          {#if p.kind === 'quest'}
            <!-- A quest arrives with why it matters and the first concrete move, both editable:
                 they reach the Narrator's prompt on every turn as what the player is working
                 on. It arrives with NO progress and no place, which is deliberate and is why
                 there is nothing else here to edit. -->
            <textarea
              class="desc"
              rows="2"
              placeholder={t('proposals.detail')}
              value={descs[p.id] ?? p.detail ?? ''}
              oninput={(e) => (descs[p.id] = (e.currentTarget as HTMLTextAreaElement).value)}
            ></textarea>
            {#if p.nextStep}
              <p class="note">{t('proposals.nextStep', { step: p.nextStep })}</p>
            {/if}
          {/if}

          {#if p.kind === 'stage' && p.detail}
            <p class="note">{p.detail}</p>
          {/if}

          {#if p.kind === 'place'}
            <!-- A place arrives usable now rather than as a bare name. Both halves are shown
                 because both are mechanical: the description reaches the Narrator's prompt on
                 every turn, and each condition is a rider on every roll made in that room. -->
            <textarea
              class="desc"
              rows="2"
              placeholder={t('proposals.description')}
              value={descs[p.id] ?? p.description ?? ''}
              oninput={(e) => (descs[p.id] = (e.currentTarget as HTMLTextAreaElement).value)}
            ></textarea>
            {#if condsOf(p).length > 0}
              <ul class="conds">
                {#each condsOf(p) as slug (slug)}
                  <li>
                    <button
                      type="button"
                      onclick={() => dropCondition(p, slug)}
                      title={t('proposals.dropCondition')}
                    >
                      {slug} ×
                    </button>
                  </li>
                {/each}
              </ul>
            {/if}
          {/if}

          <p class="why">
            {#if p.reason}{p.reason} · {/if}{t('rail.turn', { n: p.atTurn })}
          </p>
          <p class="effect">{consequence(p)}</p>

          <div class="tools">
            <button onclick={() => accept(p)} disabled={busy || !nameOf(p).trim()}>
              {t('proposals.accept')}
            </button>
            <button class="link" onclick={() => dismiss(p)} disabled={busy}>
              {t('proposals.dismiss')}
            </button>
          </div>
        </li>
      {/each}
    </ul>
  </section>
{/if}

<style>
  .desc {
    width: 100%;
    font: inherit;
    font-size: 0.82rem;
    margin: 0.3rem 0 0.2rem;
  }

  .note {
    margin: 0.2rem 0 0;
    font-size: 0.78rem;
    color: var(--fg-faint);
  }

  .conds {
    display: flex;
    flex-wrap: wrap;
    gap: 0.3rem;
    list-style: none;
    margin: 0 0 0.3rem;
    padding: 0;
  }

  /* Each condition is removable, because each one is a rider on every roll made in that room. */
  .conds button {
    font-size: 0.72rem;
    padding: 0.05rem 0.35rem;
    border: 1px solid var(--line);
    border-radius: 999px;
    background: none;
    cursor: pointer;
  }

  .proposals { display: flex; flex-direction: column; gap: 0.6rem; }

  h3 { margin: 0; font-size: 1rem; }
  .hint { margin-block-start: 0.15rem; }

  ul { margin: 0; padding: 0; list-style: none; display: flex; flex-direction: column; gap: 0.55rem; }

  li {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    padding: 0.6rem 0.8rem;
    border: 1px solid color-mix(in srgb, var(--accent) 30%, var(--border));
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .row { display: flex; align-items: center; gap: 0.5rem; flex-wrap: wrap; }

  .kind {
    font-size: 0.66rem;
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .what { font-weight: 600; font-size: 0.92rem; }

  .badge {
    padding: 0.05rem 0.4rem;
    border-radius: 999px;
    border: 1px solid var(--border);
    font-size: 0.66rem;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .why { margin: 0; font-size: 0.78rem; color: var(--fg-faint); font-style: italic; }
  .effect { margin: 0; font-size: 0.78rem; color: var(--fg-muted); }

  .tools { display: flex; align-items: center; gap: 0.7rem; margin-block-start: 0.25rem; }

  input {
    flex: 1;
    min-inline-size: 8rem;
    padding-block: 0.3rem;
    padding-inline: 0.5rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
    font-size: 0.9rem;
    font-weight: 600;
  }

  button {
    padding-block: 0.35rem;
    padding-inline: 0.85rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: var(--accent);
    color: var(--accent-fg);
    font: inherit;
    font-size: 0.84rem;
    font-weight: 600;
    cursor: pointer;
  }
  button:disabled { opacity: 0.55; cursor: default; }

  button.link {
    padding: 0;
    border: 0;
    background: none;
    color: var(--fg-muted);
    font-weight: 400;
    font-size: 0.78rem;
    text-decoration: underline;
  }
</style>
