<script lang="ts">
  // Renders one transcript line in the *actions and narration* / "dialogue" convention.
  //
  // Kept apart from Play.svelte because the streaming line and the persisted turns must be
  // coloured by exactly the same code — a partial reply that reads differently from the
  // finished one would make every turn appear to change as it lands.
  import { parseProse } from './prose';
  import { voiceColours, type Voice } from './voices';

  // `live` marks a reply still arriving, which draws the caret. It lives here rather than in
  // the caller because the caret has to follow the last run's text, and only this component
  // knows where that ends.
  // Speech takes a character's colour: `voice` is the speaker's own (every quote is theirs);
  // `voices` lets a narrator's quotes each go to whoever voiceColours places them with.
  let {
    text,
    live = false,
    voice = '',
    voices = [],
  }: { text: string; live?: boolean; voice?: string; voices?: Voice[] } = $props();

  const runs = $derived(parseProse(text));
  const colours = $derived(
    voice ? runs.map((r) => (r.kind === 'speech' ? voice : '')) : voices.length ? voiceColours(runs, voices) : [],
  );
</script>

<p class:live>{#each runs as run, i (i)}<span class={run.kind} style:color={colours[i] || undefined}>{run.text}</span>{/each}</p>

<style>
  /* white-space: pre-wrap keeps the paragraph breaks a model writes; overflow-wrap stops one
     long unbroken word widening the transcript column. */
  p {
    margin: 0;
    line-height: 1.6;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  /* The fallbacks are not decoration: they are what renders before the palette has loaded,
     and what renders if it never does. */
  .plain { color: var(--prose-plain, var(--fg)); }
  .speech { color: var(--prose-speech, var(--fg)); }

  /* Italic is in the stylesheet rather than in the palette, so a palette stays a set of
     colours and cannot be used to make the transcript unreadable. It also means the two
     kinds are still distinguishable when a palette's colours are close together. */
  .action {
    color: var(--prose-action, var(--fg-muted));
    font-style: italic;
  }

  /* A soft cursor so it is obvious the text is still arriving. */
  p.live::after {
    content: '▌';
    margin-inline-start: 0.15rem;
    color: var(--accent);
    animation: blink 1s steps(2, start) infinite;
  }

  @keyframes blink {
    to {
      visibility: hidden;
    }
  }
</style>
