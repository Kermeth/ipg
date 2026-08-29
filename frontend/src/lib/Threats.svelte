<script lang="ts">
  import { ThreatService } from '../../bindings/ipg/internal/app';
  import type { ThreatView, ThreatEntry, Embodiment } from '../../bindings/ipg/internal/app/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  let { campaignId }: { campaignId: string } = $props();

  let view = $state<ThreatView | null>(null);
  let errorCode = $state('');
  let busy = $state(false);
  // Which threat is open for editing: an id, or 'new' for one that does not exist yet.
  let editing = $state('');
  let showLog = $state(false);

  // The draft. Held apart from the row so an abandoned edit changes nothing — the same shape
  // the rule editor uses, and the reason nothing here writes until Save.
  let draft = $state({ id: '', name: '', detail: '', entityId: '', status: 'active', filled: 0, segments: 6 });

  // The body under review, and which of its traits are ticked.
  //
  // Held apart from the row exactly as `draft` is, and for the same reason: nothing here is
  // written until the player presses the button. Embody itself writes nothing at all — the
  // generation happens, the answer comes back, and AcceptBody is the only thing that makes a
  // character out of it.
  let body = $state<Embodiment | null>(null);
  let takeTrait = $state<Record<string, boolean>>({});
  // Its own busy flag, because this one is a model call of some seconds and the panel has to
  // say so rather than merely disabling a button.
  let embodying = $state('');

  // Positives and negatives are the same list read twice, which is the whole shape of this
  // feature: a target's tags invert, so what makes the thing hard and what makes it beatable
  // are one vocabulary with two signs.
  const strengths = $derived((body?.traits ?? []).filter((t) => t.polarity > 0));
  const waysIn = $derived((body?.traits ?? []).filter((t) => t.polarity < 0));
  const takenWaysIn = $derived(waysIn.filter((t) => takeTrait[t.slug]).length);

  $effect(() => {
    void campaignId;
    load();
  });

  async function load() {
    try {
      view = await ThreatService.View(campaignId);
      errorCode = '';
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function run(fn: () => Promise<unknown>) {
    if (busy) return;
    busy = true;
    errorCode = '';
    try {
      await fn();
      await load();
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      busy = false;
    }
  }

  function open(th: ThreatEntry | null) {
    if (th === null) {
      editing = 'new';
      draft = { id: '', name: '', detail: '', entityId: '', status: 'active', filled: 0, segments: 6 };
      return;
    }
    editing = th.id;
    draft = {
      id: th.id,
      name: th.name,
      detail: th.detail,
      entityId: th.entityId ?? '',
      status: th.status,
      filled: th.filled,
      segments: th.segments,
    };
  }

  async function save() {
    await run(() => ThreatService.Save({ campaignId, ...draft }));
    editing = '';
  }

  // Ask what the thing actually is. One generation on the shared queue, so it cannot overlap a
  // turn — a turn in progress comes back as ErrorCode ERR_BUSY rather than as an exception.
  async function embody(th: ThreatEntry) {
    if (embodying || busy) return;
    embodying = th.id;
    errorCode = '';
    try {
      const got = await ThreatService.Embody(campaignId, th.id);
      if (got.errorCode) {
        errorCode = got.errorCode;
        return;
      }
      body = got;
      // Every trait ticked by default, unlike the character reader's proposals. Nothing here is
      // being added to somebody the author already wrote: the whole character is this one
      // answer, and an untangled subset of it is a monster missing the half that made it one.
      takeTrait = Object.fromEntries((got.traits ?? []).map((t) => [t.slug, true]));
    } catch (e) {
      errorCode = codeOf(e);
    } finally {
      embodying = '';
    }
  }

  async function acceptBody() {
    if (!body) return;
    const taking = body;
    await run(() =>
      ThreatService.AcceptBody({
        ...taking,
        traits: (taking.traits ?? []).filter((t) => takeTrait[t.slug]),
      }),
    );
    body = null;
  }

  // Pips rather than a bar: a clock is counted, and six of eight filled is a thing the player
  // should be able to read at a glance without doing arithmetic on a percentage.
  function pips(filled: number, segments: number): boolean[] {
    return Array.from({ length: Math.max(segments, 1) }, (_, i) => i < filled);
  }
</script>

<section class="group">
  <h3>{t('threat.title')}</h3>
  <p class="hint">{t('threat.hint')}</p>

  {#if errorCode}
    <p class="error">{tError(errorCode)}</p>
  {/if}

  {#if view}
    {#if (view.threats ?? []).length === 0 && editing !== 'new'}
      <p class="hint empty">{t('threat.empty')}</p>
    {/if}

    {#each view.threats ?? [] as th (th.id)}
      {#if editing === th.id}
        <article class="card editing">
          <label>
            <span>{t('threat.name')}</span>
            <input bind:value={draft.name} />
          </label>
          <label>
            <span>{t('threat.detail')}</span>
            <textarea bind:value={draft.detail} rows="2"></textarea>
          </label>
          <div class="row">
            <label class="grow">
              <span>{t('threat.who')}</span>
              <select bind:value={draft.entityId}>
                <option value="">{t('threat.nobody')}</option>
                {#each view.cast ?? [] as person (person.id)}
                  <option value={person.id}>{person.name}</option>
                {/each}
              </select>
            </label>
            <label>
              <span>{t('threat.segments')}</span>
              <input type="number" bind:value={draft.segments}
                     min={view.minSegments} max={view.maxSegments} />
            </label>
            <label>
              <span>{t('threat.status')}</span>
              <select bind:value={draft.status}>
                {#each view.statuses ?? [] as s (s)}
                  <option value={s}>{t(`threat.status.${s}`)}</option>
                {/each}
              </select>
            </label>
          </div>
          <div class="row">
            <button class="primary small" disabled={busy} onclick={save}>{t('threat.save')}</button>
            <button class="ghost small" disabled={busy} onclick={() => (editing = '')}>
              {t('threat.cancel')}
            </button>
            <button class="ghost small danger" disabled={busy}
                    onclick={() => run(() => ThreatService.Drop(campaignId, th.id))}>
              {t('threat.delete')}
            </button>
          </div>
        </article>
      {:else}
        <article class="card" class:arrived={th.landed}>
          <div class="head">
            <h4>{th.name}</h4>
            <span class="nearness">{t(`nearness.${th.nearnessWord}`)}</span>
          </div>
          {#if th.detail}<p class="text">{th.detail}</p>{/if}
          <div class="clock" aria-label={`${th.filled}/${th.segments}`}>
            {#each pips(th.filled, th.segments) as full, i (i)}
              <span class="pip" class:full></span>
            {/each}
            <span class="count">{th.filled}/{th.segments}</span>
          </div>
          <div class="meta">
            {#if th.entityName}<span class="kind">{th.entityName}</span>{/if}
            <span class="kind">{t(`threat.status.${th.status}`)}</span>
          </div>
          <div class="row">
            <button class="ghost small" disabled={busy}
                    onclick={() => run(() => ThreatService.Wind(campaignId, th.id, 1))}>
              {t('threat.wind')}
            </button>
            <button class="ghost small" disabled={busy}
                    onclick={() => run(() => ThreatService.Wind(campaignId, th.id, -1))}>
              {t('threat.ease')}
            </button>
            <button class="ghost small" disabled={busy} onclick={() => open(th)}>
              {t('threat.edit')}
            </button>
            <!-- Offered only to a threat that is not already somebody. entity_id is one column,
                 so a second body would silently orphan the first character — and the backend
                 refuses it either way. -->
            {#if !th.entityId}
              <button class="ghost small" disabled={busy || embodying !== ''}
                      onclick={() => embody(th)}>
                {embodying === th.id ? t('threat.embodying') : t('threat.embody')}
              </button>
            {/if}
          </div>
        </article>
      {/if}
    {/each}

    {#if editing === 'new'}
      <article class="card editing">
        <label>
          <span>{t('threat.name')}</span>
          <input bind:value={draft.name} placeholder={t('threat.namePlaceholder')} />
        </label>
        <label>
          <span>{t('threat.detail')}</span>
          <textarea bind:value={draft.detail} rows="2"></textarea>
        </label>
        <div class="row">
          <label class="grow">
            <span>{t('threat.who')}</span>
            <select bind:value={draft.entityId}>
              <option value="">{t('threat.nobody')}</option>
              {#each view.cast ?? [] as person (person.id)}
                <option value={person.id}>{person.name}</option>
              {/each}
            </select>
          </label>
          <label>
            <span>{t('threat.segments')}</span>
            <input type="number" bind:value={draft.segments}
                   min={view.minSegments} max={view.maxSegments} />
          </label>
        </div>
        <div class="row">
          <button class="primary small" disabled={busy} onclick={save}>{t('threat.save')}</button>
          <button class="ghost small" disabled={busy} onclick={() => (editing = '')}>
            {t('threat.cancel')}
          </button>
        </div>
      </article>
    {:else}
      <button class="ghost small" disabled={busy} onclick={() => open(null)}>{t('threat.add')}</button>
    {/if}

    <!-- The body under review. Below the list rather than inside the card it came from,
         because it is a page of reading and a threat card is four lines — and because the
         list reloads underneath it while it is open. -->
    {#if body}
      <article class="card body">
        <div class="head">
          <h4>{t('threat.body.title', { name: body.threatName })}</h4>
        </div>
        <p class="hint">{t('threat.body.hint')}</p>

        <label>
          <span>{t('threat.body.name')}</span>
          <input bind:value={body.name} />
        </label>
        <label>
          <span>{t('threat.body.persona')}</span>
          <textarea bind:value={body.persona} rows="3"></textarea>
        </label>

        {#if strengths.length > 0}
          <p class="legend">{t('threat.body.strengths')}</p>
          <ul class="traits">
            {#each strengths as tr (tr.slug)}
              <li>
                <label class="tick">
                  <input type="checkbox" bind:checked={takeTrait[tr.slug]} />
                  <span class="slug hard">{tr.label || tr.slug}</span>
                  {#if tr.why}<span class="why">{tr.why}</span>{/if}
                </label>
              </li>
            {/each}
          </ul>
        {/if}

        {#if waysIn.length > 0}
          <p class="legend">{t('threat.body.waysIn')}</p>
          <ul class="traits">
            {#each waysIn as tr (tr.slug)}
              <li>
                <label class="tick">
                  <input type="checkbox" bind:checked={takeTrait[tr.slug]} />
                  <span class="slug soft" class:key={tr.slug === body.weakness}>
                    {tr.label || tr.slug}
                  </span>
                  {#if tr.why}<span class="why">{tr.why}</span>{/if}
                </label>
              </li>
            {/each}
          </ul>
        {/if}

        {#if body.how}
          <p class="legend">{t('threat.body.how')}</p>
          <p class="text how">{body.how}</p>
        {/if}

        <!-- Untick every way in and the thing becomes unbeatable, because a target's tags
             invert: what is left is nothing but modifiers against whoever tries. Said plainly
             rather than refused, since a player who wants an unstoppable thing may have one. -->
        {#if takenWaysIn === 0}
          <p class="warn">{t('threat.body.noWayIn')}</p>
        {/if}

        <div class="row">
          <button class="primary small" disabled={busy} onclick={acceptBody}>
            {t('threat.body.accept')}
          </button>
          <button class="ghost small" disabled={busy} onclick={() => (body = null)}>
            {t('threat.body.discard')}
          </button>
        </div>
      </article>
    {/if}

    <!-- The log is this panel's whole justification: it is the answer to "why did that scene
         open with a disaster". Folded away because it is a forensic tool rather than something
         to read every visit. -->
    {#if (view.movements ?? []).length > 0}
      <button class="link" onclick={() => (showLog = !showLog)}>
        {showLog ? t('threat.hideLog') : t('threat.showLog')}
      </button>
      {#if showLog}
        <ul class="log">
          {#each view.movements ?? [] as m (m.id)}
            <li>
              <span class="turn">{t('threat.atTurn', { n: m.atTurn })}</span>
              <span class="who">{m.threatName || t('threat.gone')}</span>
              <span class="src">{t(`threat.source.${m.source}`)}</span>
              <span class="applied">{m.applied}</span>
            </li>
          {/each}
        </ul>
      {/if}
    {/if}
  {/if}
</section>

<style>
  .card {
    border: 1px solid var(--line);
    border-radius: 4px;
    padding: 0.6rem 0.7rem;
    margin-bottom: 0.5rem;
  }

  /* A threat that has landed and is waiting for a scene to say so. Marked rather than moved:
     it is still the thing the player is about to walk into. */
  .card.arrived {
    border-color: var(--danger, #b4544a);
  }

  .head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 0.5rem;
  }

  h4 {
    margin: 0;
    font-size: 0.95rem;
  }

  .nearness {
    font-size: 0.78rem;
    opacity: 0.75;
  }

  .text {
    margin: 0.3rem 0;
    font-size: 0.85rem;
  }

  /* Pips and a count together, which is the one place the two appear side by side. Every
     prompt gets the word alone — "almost here" drives prose and "4 of 6" does not — but a
     player reading their own engine is a different audience. */
  .clock {
    display: flex;
    align-items: center;
    gap: 0.2rem;
    margin: 0.4rem 0;
  }

  .pip {
    width: 0.55rem;
    height: 0.55rem;
    border: 1px solid var(--line);
    border-radius: 50%;
  }

  .pip.full {
    background: var(--ink, currentColor);
  }

  .count {
    margin-left: 0.4rem;
    font-size: 0.72rem;
    opacity: 0.6;
  }

  .meta {
    display: flex;
    gap: 0.4rem;
    font-size: 0.72rem;
    opacity: 0.7;
  }

  .row {
    display: flex;
    gap: 0.4rem;
    align-items: flex-end;
    margin-top: 0.4rem;
  }

  .grow {
    flex: 1;
    min-width: 0;
  }

  label {
    display: block;
    margin-bottom: 0.4rem;
    font-size: 0.8rem;
  }

  label span {
    display: block;
    opacity: 0.7;
    margin-bottom: 0.15rem;
  }

  input,
  textarea,
  select {
    width: 100%;
    font: inherit;
    font-size: 0.85rem;
  }

  .log {
    list-style: none;
    margin: 0.4rem 0 0;
    padding: 0;
    font-size: 0.75rem;
    opacity: 0.8;
  }

  .log li {
    display: flex;
    gap: 0.5rem;
    padding: 0.15rem 0;
  }

  .log .turn {
    opacity: 0.6;
    min-width: 4.5rem;
  }

  .log .who {
    flex: 1;
    min-width: 0;
  }

  .empty {
    font-style: italic;
  }

  /* The body under review. Marked like an arrival, because that is usually what produced it. */
  .card.body {
    border-color: var(--danger, #b4544a);
  }

  .legend {
    margin: 0.6rem 0 0.2rem;
    font-size: 0.75rem;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    opacity: 0.6;
  }

  .traits {
    list-style: none;
    margin: 0;
    padding: 0;
  }

  .traits li {
    padding: 0.1rem 0;
  }

  .tick {
    display: flex;
    align-items: baseline;
    gap: 0.4rem;
    margin: 0;
  }

  .tick input {
    width: auto;
    flex: none;
  }

  /* The sign carries the meaning, so it is shown as a colour rather than as a number: these
     are the same list read twice, and a player has to be able to tell at a glance which half
     of it is working against them. */
  .slug.hard {
    font-weight: 600;
  }

  .slug.soft {
    font-weight: 600;
    opacity: 0.85;
  }

  .slug.soft.key {
    text-decoration: underline;
    text-underline-offset: 0.15em;
  }

  .why {
    font-size: 0.78rem;
    opacity: 0.7;
  }

  .how {
    font-style: italic;
  }

  .warn {
    margin: 0.4rem 0 0;
    font-size: 0.78rem;
    color: var(--danger, #b4544a);
  }
</style>
