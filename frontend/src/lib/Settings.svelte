<script lang="ts">
  import { SettingsService } from '../../bindings/ipg/internal/app';
  import OnlineModels from './OnlineModels.svelte';
  import type { CaptureStatus, ConnectionStatus, SlopOptions, TraceStatus } from '../../bindings/ipg/internal/app/models';
  import { setCapturing } from './capture.svelte';
  import { connection, PROFILES, switchProfile, type Profile } from './connection.svelte';
  import { codeOf } from './errors';
  import { LOCALES, t, tError, locale, setLocale, isLocale } from './i18n/index.svelte';
  import Backups from './Backups.svelte';
  import Palettes from './Palettes.svelte';
  import UpdateNotice from './UpdateNotice.svelte';

  // Local, OpenRouter or custom: each keeps its own address, key and models in Go.
  let { onbroughtback }: { onbroughtback?: () => void } = $props();

  let profile = $state<Profile>('local');
  let baseUrl = $state('');
  // Write-only: the saved key never comes back from Go, only whether one exists.
  let apiKey = $state('');
  let hasApiKey = $state(false);
  // A key is stored but does not open here (another account or computer, a locked or reset
  // keyring): it has to be entered again.
  let keyLost = $state(false);
  // How the stored key is kept: dpapi (Windows account), keyring (desktop keyring), plain (no
  // keyring could encrypt it), or '' with no key. With keyLost, the scheme that failed to open.
  let keyStorage = $state('');
  let version = $state('');
  let chatModel = $state('');
  let embedModel = $state('');

  let status = $state<ConnectionStatus | null>(null);
  let checking = $state(false);

  const models = $derived(status?.server.models ?? []);
  // Servers that list embedding models apart (OpenRouter) get them in their own field;
  // elsewhere the embeddings model is one of the models listed.
  const embedModels = $derived(status?.server.embedModels?.length ? status.server.embedModels : models);

  // Load persisted settings, then probe once so the screen opens with a real state
  // rather than an optimistic one.
  $effect(() => {
    void (async () => {
      // Empty only when a first launch could not save it: keep what is on screen.
      const lang = (await load()).uiLang;
      if (lang) setLocale(lang);
      await check();
    })();
  });

  async function load() {
    const s = await SettingsService.GetSettings();
    profile = s.profile as Profile;
    baseUrl = s.baseUrl;
    hasApiKey = s.hasApiKey;
    keyLost = s.keyLost;
    keyStorage = s.keyStorage;
    version = s.version;
    chatModel = s.chatModel;
    embedModel = s.embedModel;
    apiKey = '';
    return s;
  }

  // The header's switch changes the profile under an open Settings: follow it.
  $effect(() => {
    const p = connection.profile;
    if (p && p !== profile && !checking) {
      void load().then(() => (status = connection.status));
    }
  });

  async function changeProfile(e: Event) {
    const next = (e.currentTarget as HTMLSelectElement).value as Profile;
    checking = true;
    try {
      profile = next;
      status = await switchProfile(next);
      await load();
    } finally {
      checking = false;
    }
  }

  async function check() {
    checking = true;
    try {
      status = await SettingsService.CheckConnection();
    } finally {
      checking = false;
    }
  }

  async function save(clearApiKey = false) {
    checking = true;
    try {
      status = await SettingsService.SaveConnection({
        profile,
        baseUrl,
        apiKey,
        clearApiKey,
        chatModel,
        embedModel,
      });
      connection.status = status;
      const s = await SettingsService.GetSettings();
      baseUrl = s.baseUrl;
      hasApiKey = s.hasApiKey;
      keyLost = s.keyLost;
      keyStorage = s.keyStorage;
      apiKey = '';
    } finally {
      checking = false;
    }
  }

  // The replay bench: keep the model's answers as files, for debugging the code that reads them.
  let capture = $state<CaptureStatus | null>(null);
  let captureError = $state('');
  $effect(() => {
    void SettingsService.GetCapture().then((c) => (capture = c)).catch(() => {});
  });

  async function captureCall(fn: () => Promise<CaptureStatus | void>) {
    captureError = '';
    try {
      const c = await fn();
      if (c) {
        capture = c;
        setCapturing(c.on);
      }
    } catch (e) {
      captureError = codeOf(e);
    }
  }

  // The trace log: what the app did, never the story. Kept in every build.
  let traceStatus = $state<TraceStatus | null>(null);
  let traceError = $state('');
  $effect(() => {
    void SettingsService.GetTrace().then((s) => (traceStatus = s)).catch(() => {});
  });

  async function traceCall(fn: () => Promise<TraceStatus | void>) {
    traceError = '';
    try {
      const s = await fn();
      if (s) traceStatus = s;
    } catch (e) {
      traceError = codeOf(e);
    }
  }

  // Overused phrases: KoboldCpp bans them, other servers get a note naming them.
  let slop = $state<SlopOptions | null>(null);
  let slopText = $state('');
  let slopError = $state('');
  $effect(() => {
    void SettingsService.SlopOptions().then((o) => {
      slop = o;
      slopText = (o.phrases ?? []).join('\n');
    }).catch(() => {});
  });

  async function saveSlop(patch: Partial<SlopOptions>) {
    if (!slop) return;
    slopError = '';
    try {
      const o = await SettingsService.SaveSlopOptions({ ...slop, ...patch });
      slop = o;
      slopText = (o.phrases ?? []).join('\n');
    } catch (e) {
      slopError = codeOf(e);
    }
  }

  function slopLines(text: string): string[] {
    return text.split('\n').map((l) => l.trim()).filter((l) => l !== '');
  }

  async function restoreSlop() {
    await saveSlop({ phrases: await SettingsService.SlopDefaults() });
  }

  async function changeLanguage(e: Event) {
    const next = (e.currentTarget as HTMLSelectElement).value;
    if (!isLocale(next)) return;
    setLocale(next);
    await SettingsService.SetUILanguage(next);
  }
</script>

<section class="panel">
  <div class="heading">
    <h2>{t('settings.title')}</h2>
    {#if version}<span class="hint">{t('settings.version', { version })}</span>{/if}
  </div>

  <label class="field">
    <span class="label">{t('settings.language')}</span>
    <select value={locale()} onchange={changeLanguage}>
      {#each Object.entries(LOCALES) as [code, name] (code)}
        <option value={code}>{name}</option>
      {/each}
    </select>
    <span class="hint">{t('settings.language.hint')}</span>
  </label>

  <form class="connection" onsubmit={(e) => { e.preventDefault(); void save(); }}>
    <h3>{t('settings.connection')}</h3>

    <label class="field">
      <span class="label">{t('settings.profile')}</span>
      <select value={profile} onchange={changeProfile} disabled={checking}>
        {#each PROFILES as p (p)}
          <option value={p}>{t(`settings.profile.${p}`)}</option>
        {/each}
      </select>
      <span class="hint">{t('settings.profile.hint')}</span>
    </label>

    {#if profile === 'openrouter'}
      <div class="field">
        <span class="label">{t('settings.baseUrl')}</span>
        <code class="dir">{baseUrl}</code>
      </div>
    {:else}
      <label class="field">
        <span class="label">{t('settings.baseUrl')}</span>
        <input
          type="url"
          bind:value={baseUrl}
          placeholder={profile === 'local' ? 'http://localhost:5001' : 'https://…/v1'}
          spellcheck="false"
          autocomplete="off"
        />
        <span class="hint">{t(profile === 'local' ? 'settings.baseUrl.hint' : 'settings.baseUrl.customHint')}</span>
      </label>
    {/if}

    <label class="field">
      <span class="label">{t('settings.apiKey')}</span>
      <div class="row">
        <input
          type="password"
          bind:value={apiKey}
          placeholder={hasApiKey ? t('settings.apiKey.saved') : ''}
          spellcheck="false"
          autocomplete="off"
        />
        {#if hasApiKey}
          <button type="button" class="ghost" onclick={() => save(true)} disabled={checking}>
            {t('settings.apiKey.clear')}
          </button>
        {/if}
      </div>
      {#if keyLost}
        <span class="bad-text">{t(keyStorage === 'keyring' ? 'settings.apiKey.lostKeyring' : 'settings.apiKey.lost')}</span>
      {:else if keyStorage === 'plain'}
        <span class="bad-text">{t('settings.apiKey.plain')}</span>
      {/if}
      <span class="hint">
        {t('settings.apiKey.hint')}
        {#if !keyLost && keyStorage === 'dpapi'}{t('settings.apiKey.dpapi')}{/if}
        {#if !keyLost && keyStorage === 'keyring'}{t('settings.apiKey.keyring')}{/if}
      </span>
    </label>

    <div class="pair">
      <label class="field">
        <span class="label">{t('settings.chatModel')}</span>
        <input
          bind:value={chatModel}
          list="ipg-models"
          placeholder={t(profile === 'openrouter' ? 'settings.model.choose' : 'settings.model.default')}
          spellcheck="false"
          autocomplete="off"
        />
      </label>
      <label class="field">
        <span class="label">{t('settings.embedModel')}</span>
        <input
          bind:value={embedModel}
          list="ipg-embed-models"
          placeholder={t('settings.model.default')}
          spellcheck="false"
          autocomplete="off"
        />
      </label>
    </div>
    {#if profile === 'openrouter'}
      <OnlineModels bind:model={chatModel} listed={status?.connected || status?.errorCode === 'ERR_CHOOSE_MODEL' ? models : []} />
    {/if}
    <datalist id="ipg-models">
      {#each models as m (m)}<option value={m}></option>{/each}
    </datalist>
    <datalist id="ipg-embed-models">
      {#each embedModels as m (m)}<option value={m}></option>{/each}
    </datalist>
    <span class="hint">{t(profile === 'openrouter' ? 'settings.model.openrouterHint' : 'settings.model.hint')}</span>

    <button type="submit" disabled={checking}>{t('settings.save')}</button>
  </form>

  <!-- The answer to "Save and connect", so it sits right under it. -->
  <div class="status" class:ok={status?.connected} class:bad={status && !status.connected}>
    {#if checking}
      <span class="dot pending"></span>
      <span>{t('settings.checking')}</span>
    {:else if status?.connected}
      <span class="dot ok"></span>
      <div class="status-body">
        <strong>{t('status.connected')}</strong>
        <dl>
          <dt>{t('status.models')}</dt>
          <!-- OpenRouter lists hundreds: name the one in use. -->
          <dd>{models.length > 5 ? chatModel || models.length : models.join(', ')}</dd>
          {#if status.server.maxContext}
            <dt>{t('status.context')}</dt>
            <dd>{t('status.tokens', { n: status.server.maxContext })}</dd>
          {/if}
          {#if status.server.version}
            <dt>{t('status.version')}</dt>
            <dd>KoboldCpp {status.server.version}</dd>
          {/if}
          <dt>{t('status.embeddings')}</dt>
          <dd class:muted={!status.server.embeddings}>
            {status.server.embeddings
              ? t('status.embeddings.on', { model: status.server.embedModel, dims: status.server.embedDims })
              : t('status.embeddings.off')}
          </dd>
        </dl>
      </div>
    {:else if status}
      <span class="dot bad"></span>
      <div class="status-body">
        <strong>{t('status.disconnected')}</strong>
        <p>{tError(status.errorCode)}</p>
        <button class="ghost" onclick={check}>{t('settings.recheck')}</button>
      </div>
    {/if}
  </div>

  <Palettes />

  {#if slop}
    <div class="capture">
      <h3>{t('slop.title')}</h3>
      <span class="hint">{t('slop.hint')}</span>
      <label class="check">
        <input type="checkbox" checked={slop.on} onchange={(e) => saveSlop({ on: e.currentTarget.checked })} />
        <span>{t('slop.on')}</span>
      </label>
      <label class="check">
        <input type="checkbox" checked={slop.auto} disabled={!slop.on}
          onchange={(e) => saveSlop({ auto: e.currentTarget.checked })} />
        <span>{t('slop.auto')}</span>
      </label>
      <label class="field">
        <span>{t('slop.phrases')}</span>
        <textarea class="input" rows="6" disabled={!slop.on} bind:value={slopText}
          onblur={() => saveSlop({ phrases: slopLines(slopText) })}></textarea>
      </label>
      <span class="hint">{t('slop.phrasesHint')}</span>
      <div class="row">
        <button type="button" class="ghost" disabled={!slop.on} onclick={restoreSlop}>{t('slop.restore')}</button>
      </div>
      {#if slopError}<p class="bad-text">{tError(slopError)}</p>{/if}
    </div>
  {/if}

  <div class="capture">
    <h3>{t('update.title')}</h3>
    <UpdateNotice settings />
  </div>

  <div class="capture">
    <h3>{t('backup.title')}</h3>
    <span class="hint">{t('backup.hint')}</span>
    <Backups {onbroughtback} />
  </div>

  {#if capture?.available}
    <div class="capture">
      <h3>{t('capture.title')}</h3>
      <label class="check">
        <input type="checkbox" checked={capture.on}
          onchange={(e) => captureCall(() => SettingsService.SetCapture(e.currentTarget.checked))} />
        <span>{t('capture.toggle')}</span>
      </label>
      <span class="hint">{t('capture.hint')}</span>
      <code class="dir">{capture.dir}</code>
      <span class="hint">{t('capture.count', { records: capture.records, flagged: capture.flagged })}</span>
      <div class="row">
        <button type="button" class="ghost" onclick={() => captureCall(() => SettingsService.OpenCaptureFolder())}>{t('capture.open')}</button>
        <button type="button" class="ghost" disabled={!capture.records}
          onclick={() => captureCall(() => SettingsService.ClearCaptures())} title={t('capture.clearHint')}>{t('capture.clear')}</button>
      </div>
      {#if captureError}<p class="bad-text">{tError(captureError)}</p>{/if}
    </div>
  {/if}

  {#if traceStatus?.dir}
    <div class="capture">
      <h3>{t('trace.title')}</h3>
      <span class="hint">{t('trace.hint')}</span>
      <code class="dir">{traceStatus.dir}</code>
      <label class="check">
        <input type="checkbox" checked={traceStatus.detailed}
          onchange={(e) => traceCall(() => SettingsService.SetTraceDetailed(e.currentTarget.checked))} />
        <span>{t('trace.detailed')}</span>
      </label>
      <div class="row">
        <button type="button" class="ghost" onclick={() => traceCall(() => SettingsService.OpenLogFolder())}>{t('trace.open')}</button>
      </div>
      {#if traceError}<p class="bad-text">{tError(traceError)}</p>{/if}
    </div>
  {/if}
</section>

<style>
  .panel {
    display: flex;
    flex-direction: column;
    gap: 1.5rem;
    max-inline-size: 44rem;
  }

  .heading {
    display: flex;
    align-items: baseline;
    gap: 0.75rem;
    flex-wrap: wrap;
  }

  h2 {
    margin: 0;
    font-size: 1.25rem;
    font-weight: 600;
  }

  h3 {
    margin: 0;
    font-size: 1rem;
    font-weight: 600;
  }

  .connection {
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }

  .pair {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0.75rem;
  }

  button[type='submit'] {
    align-self: start;
  }

  dd.muted {
    color: var(--fg-faint);
  }

  .row {
    display: flex;
    gap: 0.5rem;
  }

  input,
  select {
    flex: 1;
    padding-block: 0.55rem;
    padding-inline: 0.7rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
  }

  input:focus-visible,
  select:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }

  button {
    padding-block: 0.55rem;
    padding-inline: 1rem;
    border: 1px solid transparent;
    border-radius: 8px;
    background: var(--accent);
    color: var(--accent-fg);
    font: inherit;
    font-weight: 600;
    cursor: pointer;
  }

  button:disabled {
    opacity: 0.55;
    cursor: default;
  }

  button.ghost {
    background: transparent;
    border-color: var(--border);
    color: var(--fg);
    align-self: start;
  }

  .status {
    display: flex;
    gap: 0.7rem;
    padding: 0.9rem 1rem;
    border: 1px solid var(--border);
    border-radius: 10px;
    background: var(--bg-raised);
  }

  .status.ok {
    border-color: color-mix(in srgb, var(--ok) 45%, var(--border));
  }

  .status.bad {
    border-color: color-mix(in srgb, var(--bad) 45%, var(--border));
  }

  .status-body {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .dot {
    inline-size: 0.6rem;
    block-size: 0.6rem;
    border-radius: 50%;
    margin-block-start: 0.35rem;
    flex: none;
  }
  .dot.ok { background: var(--ok); }
  .dot.bad { background: var(--bad); }
  .dot.pending { background: var(--fg-faint); }

  dl {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 0.15rem 0.8rem;
    margin: 0;
    font-size: 0.9rem;
  }

  dt { color: var(--fg-muted); }
  dd { margin: 0; font-variant-numeric: tabular-nums; }

  p { margin: 0; font-size: 0.9rem; line-height: 1.5; }

  .capture {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }

  .check {
    display: flex;
    align-items: center;
    gap: 0.5rem;
  }

  .check input {
    flex: none;
    padding: 0;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }

  .field textarea {
    resize: vertical;
    font-size: 0.85rem;
  }

  .dir {
    font-size: 0.8rem;
    color: var(--fg-muted);
    overflow-wrap: anywhere;
  }

  .bad-text {
    color: var(--bad);
  }
</style>
