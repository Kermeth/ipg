<script lang="ts">
  // A new scene's title card: how long after, the title, and where and when, fading in over the
  // stage and out again. It is presentation only; the transcript keeps its own line.
  import { fade } from 'svelte/transition';
  import type { SceneStarted } from '../../bindings/ipg/internal/app/models';
  import { calendarLabel } from './clock';
  import { t, locale } from './i18n/index.svelte';

  let { card, ondismiss }: { card: SceneStarted; ondismiss: () => void } = $props();

  const still = typeof window !== 'undefined' && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
  const fadeIn = { duration: still ? 0 : 700 };
  const fadeOut = { duration: still ? 0 : 900 };

  const heading = $derived(
    card.title || (card.kind === 'opening' ? card.world : '') || card.place || t('titleCard.newScene'),
  );
  const kicker = $derived(later(card.kind === 'opening' ? 0 : card.elapsed));
  const sub = $derived(
    [
      card.place && card.place !== heading ? card.place : '',
      calendarLabel(card.clock.date, locale()) ?? t('scene.day', { n: card.clock.day }),
      t(`clock.${card.clock.part}`),
    ].filter(Boolean).join(' · '),
  );

  function later(min: number): string {
    if (min <= 0) return '';
    if (min < 60) return t('titleCard.minutesLater', { n: min });
    const h = Math.round(min / 60);
    if (h < 24) return h === 1 ? t('titleCard.hourLater') : t('titleCard.hoursLater', { n: h });
    const d = Math.round(min / (24 * 60));
    return d === 1 ? t('titleCard.dayLater') : t('titleCard.daysLater', { n: d });
  }
</script>

<button class="card" onclick={ondismiss} title={t('titleCard.dismiss')} in:fade={fadeIn} out:fade={fadeOut}>
  {#if kicker}<span class="kicker">{kicker}</span>{/if}
  <span class="heading">{heading}</span>
  <span class="rule" aria-hidden="true"></span>
  <span class="sub">{sub}</span>
</button>

<style>
  .card {
    position: absolute;
    inset: 0;
    z-index: 3;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 0.45rem;
    padding: 1rem 1.5rem;
    border: 0;
    background: radial-gradient(ellipse at center, rgb(0 0 0 / 0.55), rgb(0 0 0 / 0.78));
    color: #f4f1ea;
    font: inherit;
    text-align: center;
    cursor: pointer;
  }

  .kicker {
    font-size: 0.78rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.18em;
    opacity: 0.75;
  }

  .heading {
    max-inline-size: 90%;
    font-size: clamp(1.3rem, 3.2vw, 2rem);
    font-weight: 600;
    letter-spacing: 0.04em;
    line-height: 1.2;
    text-shadow: 0 2px 12px rgb(0 0 0 / 0.6);
  }

  .rule {
    inline-size: min(10rem, 40%);
    block-size: 1px;
    background: linear-gradient(to right, transparent, color-mix(in srgb, var(--accent) 80%, #fff), transparent);
  }

  .sub {
    font-size: 0.85rem;
    opacity: 0.8;
    letter-spacing: 0.04em;
  }
</style>
