<script lang="ts">
  import { CampaignService } from '../../bindings/ipg/internal/app';
  import { t } from './i18n/index.svelte';

  /**
   * A campaign's name, pitch, narrative language and register — the four fields SaveCampaign
   * writes, and the whole of what a campaign is before anything is played.
   *
   * It exists because those four are edited from three places: the new-campaign form, the
   * Edit button on the campaigns list, and the World tab. Rendered separately, they had
   * acquired two vocabularies — "Premise" against "The pitch", "Narrative language" against
   * "Story language", and two hint sentences saying the same thing in both catalogs. A field
   * with two names on two screens is the drift copy-paste produces; one component is the
   * only fix that holds.
   */

  let { fields, existing = false, disabled = false }: {
    /**
     * MUST be a $state object: the child binds straight into it, which a Svelte 5 state
     * proxy carries back to the parent. store.Campaign and store.NewCampaign both satisfy
     * these three fields structurally, which is why one component serves both forms.
     *
     * Deliberately simpler than CharacterCard's seeded-draft-plus-onchange: that exists
     * because a card arrives asynchronously after the component is already on screen, and
     * every caller here already owns the object it wants edited.
     */
    fields: { name: string; brief: string; narrativeLang: string; register: string };
    /** An existing campaign has memory written in its language, so it gets the warning. */
    existing?: boolean;
    disabled?: boolean;
  } = $props();

  // Go slices arrive as T[] | null: a nil slice crosses the boundary as null.
  let languages = $state<string[]>(['en']);
  let registers = $state<string[]>(['standard']);

  // Both vocabularies are constants Go owns, and neither call depends on the other, so they go
  // out together rather than one after the other. Settled independently: a failed fetch must
  // leave its own field editable rather than empty, so neither rejection may sink the other.
  $effect(() => {
    void (async () => {
      const [langs, regs] = await Promise.allSettled([
        CampaignService.Languages(),
        CampaignService.Registers(),
      ]);
      if (langs.status === 'fulfilled') languages = langs.value ?? ['en'];
      if (regs.status === 'fulfilled') registers = regs.value ?? ['standard'];
    })();
  });
</script>

<label class="field">
  <span class="label">{t('campaignFields.name')}</span>
  <input bind:value={fields.name} placeholder={t('campaignFields.namePlaceholder')}
         {disabled} required />
</label>

<label class="field">
  <span class="label">{t('campaignFields.brief')}</span>
  <textarea bind:value={fields.brief} rows="3"
            placeholder={t('campaignFields.briefPlaceholder')} {disabled}></textarea>
  <span class="hint">{t('campaignFields.briefHint')}</span>
</label>

<label class="field">
  <span class="label">{t('campaignFields.lang')}</span>
  <select bind:value={fields.narrativeLang} {disabled}>
    {#each languages as code (code)}
      <option value={code}>{t(`lang.${code}`)}</option>
    {/each}
  </select>
  {#if existing}
    <!-- Said plainly rather than prevented: the memory store is written in this language and
         is never rewritten, so switching leaves it bilingual. -->
    <span class="warn">{t('campaignFields.langWarning')}</span>
  {:else}
    <span class="hint">{t('campaignFields.langHint')}</span>
  {/if}
</label>

<label class="field">
  <span class="label">{t('campaignFields.register')}</span>
  <select bind:value={fields.register} {disabled}>
    {#each registers as code (code)}
      <option value={code}>{t(`register.${code}`)}</option>
    {/each}
  </select>
  <!-- No warning on an existing campaign, unlike the language above. Switching this changes
       what is OFFERED next turn and rewrites nothing already recorded, so it is reversible in
       a way a language change is not. -->
  <span class="hint">{t('campaignFields.registerHint')}</span>
</label>

<style>
  .warn { color: var(--bad); font-size: 0.82rem; line-height: 1.45; }

  input, textarea, select {
    inline-size: 100%;
    padding-block: 0.5rem;
    padding-inline: 0.7rem;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg-input);
    color: var(--fg);
    font: inherit;
    resize: vertical;
  }

  select { inline-size: auto; }
</style>
