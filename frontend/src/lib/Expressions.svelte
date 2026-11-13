<script lang="ts">
  import { Events } from '@wailsio/runtime';
  import { CharacterService, ChatService, PortraitService, SettingsService } from '../../bindings/ipg/internal/app';
  import type { Character } from '../../bindings/ipg/internal/store/models';
  import { expressionFor } from './portraits.svelte';
  import { faceFor, EXPRESSIONS } from './expression';
  import { t, tError } from './i18n/index.svelte';
  import { codeOf } from './errors';

  let { character, onchange }: { character: Character; onchange: (c: Character) => void } = $props();

  let input = $state<HTMLInputElement>();
  let cardInput = $state<HTMLInputElement>();
  // Downloading the card's linked images: done of total, and whether Stop was asked.
  let progress = $state<{ done: number; total: number } | null>(null);
  let stopping = false;
  let note = $state('');
  let busy = $state(false);
  let errorCode = $state('');
  let skipped = $state<string[]>([]);
  let tryMood = $state('');
  // Images whose expression could not be told, waiting for the user to name it.
  // Images nobody could label yet: the user picks; a model that can see suggests first.
  let unassigned = $state<{ name: string; url: string; label: string; suggested: boolean; asking: boolean }[]>([]);
  let canSee = $state(false);
  SettingsService.CanSee()
    .then((v) => (canSee = v))
    .catch(() => (canSee = false));

  // Checking the images against their look and label: warnings only, by label.
  let checking = $state(false);
  let checkProgress = $state({ done: 0, total: 0 });
  let checks = $state<Record<string, { ok: boolean; notes: string[] }>>({});
  let checkedFor = $state('');

  $effect(() => {
    const id = character.id;
    if (checkedFor && checkedFor !== id) {
      checks = {};
      checkedFor = '';
    }
    const off = Events.On('imagecheck.progress', (e: any) => {
      if (e.data?.characterId === id) checkProgress = { done: e.data.done, total: e.data.total };
    });
    return () => off();
  });

  async function checkPictures() {
    checking = true;
    errorCode = '';
    checkProgress = { done: 0, total: list.length };
    try {
      const res = (await ChatService.CheckExpressions(character.id)) ?? [];
      const next: Record<string, { ok: boolean; notes: string[] }> = {};
      for (const r of res) next[r.label] = { ok: r.lookOk && r.expressionOk, notes: r.notes ?? [] };
      checks = next;
      checkedFor = character.id;
    } catch (err) {
      errorCode = codeOf(err);
    } finally {
      checking = false;
    }
  }
  const flaggedCount = $derived(Object.values(checks).filter((c) => !c.ok).length);

  // Asks for a label for each unlabelled image in turn; a failure leaves the field to the user.
  async function suggest() {
    for (const u of unassigned) {
      if (!canSee || u.label || u.suggested || u.asking) continue;
      u.asking = true;
      try {
        const label = await ChatService.SuggestExpression(character.id, u.url);
        if (!u.label && label) {
          u.label = label;
          u.suggested = true;
        }
      } catch {
        // the user labels it
      } finally {
        u.asking = false;
      }
    }
  }

  async function assign(i: number) {
    const u = unassigned[i];
    if (!u?.label.trim()) return;
    busy = true;
    errorCode = '';
    try {
      await PortraitService.SetExpression(character.id, u.label, u.url);
      unassigned = unassigned.filter((_, j) => j !== i);
      await refresh();
    } catch (err) {
      errorCode = codeOf(err);
    } finally {
      busy = false;
    }
  }

  const list = $derived(character.expressions ?? []);
  const picked = $derived(faceFor(tryMood, list.map((e) => e.label)));
  const links = $derived(character.expressionLinks ?? {});
  // Linked expressions not downloaded yet, or kept only as an avatar crop (from before the
  // stage), and the sites they are on.
  const missing = $derived(Object.keys(links).filter((l) => !list.some((e) => e.label === l && e.sprite)).sort());
  const hosts = $derived(
    [...new Set(missing.map((l) => {
      try {
        return new URL(links[l] ?? '').host;
      } catch {
        return '';
      }
    }))].filter(Boolean).join(', '),
  );

  // One request per image, so the panel can show progress and stop between them.
  async function download() {
    busy = true;
    errorCode = '';
    skipped = [];
    note = '';
    stopping = false;
    const todo = [...missing];
    progress = { done: 0, total: todo.length };
    for (const l of todo) {
      if (stopping) break;
      try {
        await PortraitService.FetchExpression(character.id, l);
      } catch (err) {
        skipped.push(l);
        errorCode = codeOf(err);
      }
      progress = { done: progress.done + 1, total: todo.length };
    }
    progress = null;
    await refresh();
    busy = false;
  }

  // For a character imported before links were kept: read them from the card file again.
  async function readCard(e: Event) {
    const f = (e.currentTarget as HTMLInputElement).files?.[0];
    (e.currentTarget as HTMLInputElement).value = '';
    if (!f) return;
    errorCode = '';
    note = '';
    try {
      const res = await PortraitService.FromCard(character.id, await read(f));
      const added = res.added ?? [];
      const parts = [];
      if (added.length > 0) parts.push(t('cast.expressions.imagesFound', { n: added.length }));
      if (res.links > 0) parts.push(t('cast.expressions.linksFound', { n: res.links }));
      note = parts.length > 0 ? parts.join(' ') : t('cast.expressions.noLinks');
      skipped = res.skipped ?? [];
      await refresh();
    } catch (err) {
      errorCode = codeOf(err);
      note = tError(errorCode);
    }
  }

  function read(file: File): Promise<string> {
    return new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(String(reader.result ?? ''));
      reader.onerror = () => reject(reader.error);
      reader.readAsDataURL(file);
    });
  }

  async function refresh() {
    onchange(await CharacterService.Get(character.id));
  }

  // Each file is named after its expression ("joy.png"), as in SillyTavern's packs.
  async function add(e: Event) {
    const files = [...((e.currentTarget as HTMLInputElement).files ?? [])];
    (e.currentTarget as HTMLInputElement).value = '';
    if (files.length === 0) return;
    busy = true;
    errorCode = '';
    skipped = [];
    for (const f of files) {
      try {
        // A ZIP is a whole pack, as SillyTavern shares them; anything else is one image.
        if (/\.zip$/i.test(f.name)) {
          const res = await PortraitService.SetExpressionsFromZip(character.id, await read(f));
          skipped.push(...(res.skipped ?? []));
        } else {
          // Named after its expression, or made from one of our image prompts (InvokeAI keeps
          // the prompt in the file): Go tells which. Otherwise the user picks below.
          const url = await read(f);
          const res = await PortraitService.AddExpressionImage(character.id, f.name, url);
          if (!res.label) unassigned.push({ name: f.name, url, label: '', suggested: false, asking: false });
        }
      } catch (err) {
        skipped.push(f.name);
        errorCode = codeOf(err);
      }
    }
    await refresh();
    busy = false;
    void suggest();
  }

  async function remove(label: string) {
    busy = true;
    try {
      await PortraitService.ClearExpression(character.id, label);
      await refresh();
    } catch (err) {
      errorCode = codeOf(err);
    } finally {
      busy = false;
    }
  }
</script>

<div class="panel">
  <h3>{t('cast.section.expressions')}</h3>
  <p class="hint">{t('cast.expressions.hint')}</p>
  {#if list.length > 0}
    <div class="grid">
      {#each list as e (e.label)}
        <figure class:picked={picked === e.label}>
          <button class="icon-btn remove" disabled={busy} onclick={() => remove(e.label)}
            aria-label={t('cast.expressions.remove', { label: e.label })} title={t('cast.expressions.remove', { label: e.label })}>×</button>
          <img src={expressionFor(character.id, e.label, e.version)} alt={e.label} />
          <figcaption>
            {#if checks[e.label] && !checks[e.label].ok}<span class="warn" title={checks[e.label].notes.join('; ')}>⚠</span>{/if}
            {e.label}
          </figcaption>
        </figure>
      {/each}
    </div>
  {/if}
  {#if progress}
    <div class="row">
      <span class="hint">{t('cast.expressions.downloading', { done: progress.done, total: progress.total })}</span>
      <button class="btn small ghost" onclick={() => (stopping = true)}>{t('cast.expressions.stop')}</button>
    </div>
  {:else if missing.length > 0}
    <div class="row offer">
      <span class="hint">{t('cast.expressions.linked', { n: missing.length, hosts })}</span>
      <button class="btn small" disabled={busy} onclick={download}>{t('cast.expressions.download')}</button>
    </div>
  {/if}
  <div class="row">
    <button class="btn small ghost" disabled={busy} onclick={() => input?.click()}>{t('cast.expressions.add')}</button>
    <button class="btn small ghost" disabled={busy} onclick={() => cardInput?.click()}>{t('cast.expressions.fromCard')}</button>
    <input bind:this={cardInput} type="file" accept=".png,.json,.charx,image/png,application/json" hidden onchange={readCard} />
    <input bind:this={input} type="file" accept="image/*,.zip,application/zip" multiple hidden onchange={add} />
    {#if canSee && list.length > 0}
      {#if checking}
        <span class="hint">{t('cast.expressions.checking', checkProgress)}</span>
        <button class="btn small danger" onclick={() => ChatService.Abort()}>{t('chat.stop')}</button>
      {:else}
        <button class="btn small ghost" disabled={busy} onclick={checkPictures} title={t('cast.expressions.checkHint')}>
          {t('cast.expressions.check')}
        </button>
      {/if}
    {/if}
    {#if list.length > 0}
      <label class="try">
        <span class="hint">{t('cast.expressions.try')}</span>
        <input class="input" bind:value={tryMood} placeholder={t('cast.expressions.tryPlaceholder')} />
      </label>
      {#if tryMood.trim()}
        <span class="hint">{picked ? t('cast.expressions.shows', { label: picked }) : t('cast.expressions.main')}</span>
      {/if}
    {/if}
  </div>
  {#if checkedFor === character.id && !checking}
    {#if flaggedCount === 0}
      <p class="hint">{t('cast.expressions.checkedFine')}</p>
    {:else}
      <div class="checks">
        <p class="hint">{t('cast.expressions.checkedFlagged', { n: flaggedCount })}</p>
        {#each Object.entries(checks).filter(([, c]) => !c.ok) as [label, c] (label)}
          <p class="hint"><strong>{label}</strong>: {c.notes.length ? c.notes.join('; ') : t('cast.expressions.checkNoNotes')}</p>
        {/each}
      </div>
    {/if}
  {/if}
  {#if unassigned.length > 0}
    <div class="unassigned">
      <p class="hint">{t('cast.expressions.unassigned')}</p>
      {#each unassigned as u, i (u.url)}
        <div class="row">
          <img src={u.url} alt={u.name} />
          <input class="input" list="expression-labels" bind:value={u.label} placeholder={u.asking ? t('cast.expressions.looking') : t('cast.expressions.labelPlaceholder')}
            oninput={() => (u.suggested = false)} aria-label={t('cast.expressions.labelFor', { name: u.name })} />
          {#if u.suggested}<span class="hint" title={t('cast.expressions.suggestedHint')}>{t('cast.expressions.suggested')}</span>{/if}
          <button class="btn small" disabled={busy || !u.label.trim()} onclick={() => assign(i)}>{t('cast.expressions.assign')}</button>
          <button class="icon-btn" onclick={() => (unassigned = unassigned.filter((_, j) => j !== i))}
            aria-label={t('cast.expressions.discard')} title={t('cast.expressions.discard')}>×</button>
        </div>
      {/each}
      <datalist id="expression-labels">
        {#each EXPRESSIONS as l (l)}<option value={l}></option>{/each}
      </datalist>
    </div>
  {/if}
  {#if note}<p class="hint">{note}</p>{/if}
  {#if skipped.length > 0}
    <p class="error">{t('cast.expressions.skipped', { names: skipped.join(', ') })} {tError(errorCode)}</p>
  {/if}
</div>

<style>
  .panel {
    display: flex;
    flex-direction: column;
    gap: 0.9rem;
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

  .hint {
    margin: 0;
  }

  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(5.5rem, 1fr));
    gap: 0.6rem;
  }

  figure {
    position: relative;
    margin: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.3rem;
    padding: 0.4rem;
    border: 1px solid var(--border);
    border-radius: 10px;
  }

  figure.picked {
    border-color: var(--accent);
    box-shadow: 0 0 0 1px var(--accent);
  }

  img {
    inline-size: 4.5rem;
    block-size: 4.5rem;
    border-radius: 50%;
    object-fit: cover;
    background: color-mix(in srgb, var(--fg) 6%, transparent);
  }

  figcaption {
    font-size: 0.78rem;
    color: var(--fg-muted);
    overflow-wrap: anywhere;
    text-align: center;
  }

  .remove {
    position: absolute;
    inset-block-start: 0.1rem;
    inset-inline-end: 0.1rem;
    opacity: 0;
  }

  figure:hover .remove,
  .remove:focus-visible {
    opacity: 1;
  }

  .row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.6rem;
  }

  .offer {
    padding: 0.6rem 0.75rem;
    border-radius: 10px;
    background: color-mix(in srgb, var(--accent) 12%, transparent);
  }

  .try {
    display: flex;
    align-items: center;
    gap: 0.4rem;
  }

  .try .input {
    inline-size: 12rem;
  }

  .unassigned {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    padding: 0.6rem 0.75rem;
    border-radius: 10px;
    background: color-mix(in srgb, var(--accent) 12%, transparent);
  }

  .unassigned img {
    inline-size: 2.5rem;
    block-size: 2.5rem;
  }

  .unassigned .input {
    inline-size: 12rem;
  }

  .error {
    margin: 0;
    color: var(--bad);
    font-size: 0.85rem;
  }

  .warn {
    color: var(--bad);
    margin-inline-end: 0.2rem;
  }

  .checks p {
    margin: 0.15rem 0;
  }
</style>
