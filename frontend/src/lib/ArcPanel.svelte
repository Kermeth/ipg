<script lang="ts">
  import { Events } from '@wailsio/runtime';
  import { ArcService } from '../../bindings/ipg/internal/app';
  import type { ArcEntry, ArcView } from '../../bindings/ipg/internal/app/models';
  import type { Character } from '../../bindings/ipg/internal/store/models';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  // How the story has changed a character, kept beside the card (which it never touches):
  // lasting changes, opinions, earned knacks and scars, a want, and their own reflections.
  let {
    character,
    worldId,
    playerName = '',
    onchange,
  }: {
    character: Character;
    worldId: string;
    playerName?: string;
    /** Told after a hand edit, so the Bonds panel can show the opinion as it now is. */
    onchange?: () => void;
  } = $props();

  let view = $state<ArcView | null>(null);
  let errorCode = $state('');
  let editing = $state('');
  let editText = $state('');
  let adding = $state(false);
  let newKind = $state('change');
  let newText = $state('');
  let resetting = $state(false);
  let keepPinned = $state(true);

  const kinds = $derived(character.isPlayer ? ['knack', 'scar'] : ['change', 'want', 'knack', 'scar']);

  $effect(() => {
    const id = character.id;
    void load(id);
    const off = Events.On('arc.updated', (e: any) => {
      if (e.data?.worldId === worldId) void load(id);
    });
    return off;
  });

  async function load(id = character.id) {
    try {
      view = await ArcService.View(worldId, id);
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  async function act(fn: () => Promise<ArcView>) {
    errorCode = '';
    try {
      view = await fn();
      onchange?.();
    } catch (e) {
      errorCode = codeOf(e);
    }
  }

  /** Lines keep {{user}}; show the player's name. */
  function shown(s: string) {
    return playerName ? s.replaceAll('{{user}}', playerName) : s;
  }

  function startEdit(e: ArcEntry) {
    editing = e.id;
    editText = e.text;
  }

  async function saveEdit(e: ArcEntry) {
    await act(() => ArcService.Save(worldId, e.id, { kind: e.kind, text: editText, aboutId: e.aboutId, closeness: e.closeness, pinned: e.pinned }));
    editing = '';
  }

  async function add() {
    await act(() => ArcService.Add(worldId, character.id, { kind: newKind, text: newText, aboutId: '', closeness: 0, pinned: false }));
    newText = '';
    adding = false;
  }

  function label(e: ArcEntry) {
    if (e.kind === 'opinion') return t('arc.kind.opinionOf', { name: e.about, n: e.closeness > 0 ? `+${e.closeness}` : String(e.closeness) });
    return t(`arc.kind.${e.kind}`);
  }

  const live = $derived(view?.live ?? []);
  const goals = $derived(view?.goals ?? []);
  const empty = $derived(!!view && live.length === 0 && goals.length === 0 && (view.reflections ?? []).length === 0 && (view.offers ?? []).length === 0);
</script>

<div class="panel">
  <h3>{t('arc.title')}</h3>
  <p class="hint">{character.isPlayer ? t('arc.hintPlayer') : t('arc.hint')}</p>
  {#if errorCode}<p class="error">{tError(errorCode)}</p>{/if}

  {#if empty}
    <p class="hint">{t('arc.empty')}</p>
  {/if}

  {#each live as e (e.id)}
    <div class="line" class:tag={e.kind === 'knack' || e.kind === 'scar'}>
      <span class="kind" class:good={e.kind === 'knack'} class:bad={e.kind === 'scar'}>{label(e)}</span>
      {#if editing === e.id}
        <input class="input grow" bind:value={editText} onkeydown={(k) => k.key === 'Enter' && saveEdit(e)} />
        <button class="btn small" onclick={() => saveEdit(e)}>{t('arc.save')}</button>
        <button class="btn small ghost" onclick={() => (editing = '')}>{t('chat.cancel')}</button>
      {:else}
        <span class="text grow" title={(e.causeTexts ?? []).map(shown).join('\n')}>
          {shown(e.text)}
          {#if e.note}<span class="hint"> · {e.note}</span>{/if}
          {#if !e.passId}<span class="hint"> · {t('arc.byHand')}</span>{/if}
        </span>
        <button class="icon-btn" class:on={e.pinned} title={t('arc.pin')} aria-label={t('arc.pin')}
          onclick={() => act(() => ArcService.Save(worldId, e.id, { kind: e.kind, text: e.text, aboutId: e.aboutId, closeness: e.closeness, pinned: !e.pinned }))}>📌</button>
        <button class="icon-btn" title={t('arc.edit')} aria-label={t('arc.edit')} onclick={() => startEdit(e)}>✎</button>
        <button class="icon-btn" title={t('arc.delete')} aria-label={t('arc.delete')} onclick={() => act(() => ArcService.Delete(worldId, e.id))}>×</button>
      {/if}
    </div>
  {/each}

  {#if (view?.offers ?? []).length > 0}
    <p class="hint">{t('arc.offersWaiting', { n: view?.offers?.length ?? 0 })}</p>
  {/if}

  {#if goals.length > 0}
    <details open>
      <summary>{t('arc.goals', { n: goals.length })}</summary>
      {#each goals as e (e.id)}
        <div class="line goal">
          <span class="kind" class:good={e.kind === 'achieved'} class:bad={e.kind === 'lost'}>{label(e)}</span>
          <span class="text grow" title={(e.causeTexts ?? []).map(shown).join('\n')}>{shown(e.text)}</span>
          <button class="btn small ghost" title={t('arc.reopenHint')}
            onclick={() => act(() => ArcService.ReopenWant(worldId, e.id))}>{t('arc.reopen')}</button>
        </div>
      {/each}
    </details>
  {/if}

  {#if (view?.reflections ?? []).length > 0}
    <details>
      <summary>{t('arc.reflections', { n: view?.reflections?.length ?? 0 })}</summary>
      <ul>
        {#each view?.reflections ?? [] as r (r.id)}<li>{shown(r.text)}</li>{/each}
      </ul>
      <p class="hint">{t('arc.reflectionsHint')}</p>
    </details>
  {/if}

  {#if (view?.earlier ?? []).length > 0 || (view?.declined ?? []).length > 0}
    <details>
      <summary>{t('arc.earlier', { n: (view?.earlier?.length ?? 0) + (view?.declined?.length ?? 0) })}</summary>
      <ul>
        {#each view?.earlier ?? [] as e (e.id)}<li><span class="hint">{label(e)}:</span> {shown(e.text)}</li>{/each}
        {#each view?.declined ?? [] as e (e.id)}<li><span class="hint">{t('arc.declined')}:</span> {shown(e.text)}</li>{/each}
      </ul>
    </details>
  {/if}

  {#if adding}
    <div class="row">
      <select class="input narrow" bind:value={newKind}>
        {#each kinds as k (k)}<option value={k}>{t(`arc.kind.${k}`)}</option>{/each}
      </select>
      <input class="input grow" bind:value={newText} placeholder={t(`arc.placeholder.${newKind}`)} onkeydown={(k) => k.key === 'Enter' && newText.trim() && add()} />
      <button class="btn small" disabled={!newText.trim()} onclick={add}>{t('arc.add')}</button>
      <button class="btn small ghost" onclick={() => (adding = false)}>{t('chat.cancel')}</button>
    </div>
  {:else if resetting}
    <div class="row">
      <span>{t('arc.resetConfirm', { name: character.name })}</span>
      <label class="hint"><input type="checkbox" bind:checked={keepPinned} /> {t('arc.keepPinned')}</label>
      <button class="btn small danger" onclick={async () => { await act(() => ArcService.Reset(worldId, character.id, keepPinned)); resetting = false; }}>{t('arc.reset')}</button>
      <button class="btn small ghost" onclick={() => (resetting = false)}>{t('chat.cancel')}</button>
    </div>
  {:else}
    <div class="row">
      <button class="btn small ghost" onclick={() => (adding = true)}>{t('arc.addLine')}</button>
      {#if !empty}<button class="btn small ghost" onclick={() => (resetting = true)}>{t('arc.reset')}</button>{/if}
    </div>
  {/if}
</div>

<style>
  .panel {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    padding: 1rem 1.1rem;
    border: 1px solid var(--border);
    border-radius: 12px;
    background: var(--bg-raised);
  }

  h3 {
    margin: 0;
    font-size: 0.75rem;
    font-weight: 700;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: var(--fg-faint);
  }

  .line,
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
  }

  .goal {
    margin-block-start: 0.4rem;
  }

  .grow {
    flex: 1;
    min-inline-size: 12rem;
  }

  .kind {
    padding: 0.05rem 0.5rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    font-size: 0.75rem;
    color: var(--fg-muted);
    white-space: nowrap;
  }

  .kind.good {
    border-color: var(--ok);
  }

  .kind.bad {
    border-color: var(--bad);
  }

  .icon-btn.on {
    opacity: 1;
  }

  .icon-btn:not(.on)[title] {
    opacity: 0.55;
  }

  .narrow {
    inline-size: auto;
  }

  details summary {
    cursor: pointer;
    font-size: 0.85rem;
    color: var(--fg-muted);
  }

  ul {
    margin: 0.4rem 0 0;
    padding-inline-start: 1.2rem;
    font-size: 0.9rem;
  }

  .error {
    color: var(--bad);
  }
</style>
