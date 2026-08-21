/**
 * Splits a transcript line into the runs the *actions and narration* / "dialogue" convention
 * describes, so each can be coloured separately.
 *
 * The one rule that matters: **this never loses a character.** Model output is untrusted text
 * — the same assumption the Go side makes about every grammar-constrained reply — and every
 * turn recorded before the convention existed has no markers at all. An unclosed asterisk, a
 * stray quote, a model that ignores the format entirely: all of it still has to reach the
 * screen in full. Anything the parser cannot classify comes back as `plain`, which is a
 * perfectly good reading colour rather than an error state.
 */

export type RunKind = 'action' | 'speech' | 'plain';

export interface Run {
  kind: RunKind;
  /** The text between the markers. The markers themselves are dropped for action and
   *  speech runs, since the colour is what replaces them. */
  text: string;
}

/** Openers mapped to the closer that ends them.
 *
 *  Typographic quotes are here because a model asked for "double quotes" will produce curly
 *  ones often enough to matter, and because a player may paste them. A straight quote closes
 *  a straight quote; a curly opener is closed by either curly or straight, since models mix
 *  them within a single sentence. */
const SPEECH_OPEN = new Set(['"', '“', '‟', '«']);
const SPEECH_CLOSE: Record<string, string[]> = {
  '"': ['"', '”'],
  '“': ['”', '"'],
  '‟': ['”', '"'],
  '«': ['»', '"'],
};

const ASTERISK = '*';

/**
 * Parse one line of transcript into coloured runs.
 *
 * Adjacent runs of the same kind are merged and empty runs are dropped, so the caller can
 * render the result directly without filtering.
 */
export function parseProse(input: string): Run[] {
  const runs: Run[] = [];
  let plain = '';

  const flushPlain = () => {
    if (plain) runs.push({ kind: 'plain', text: plain });
    plain = '';
  };
  const push = (kind: RunKind, text: string) => {
    if (!text) return;
    flushPlain();
    const last = runs[runs.length - 1];
    if (last && last.kind === kind) last.text += text;
    else runs.push({ kind, text });
  };

  let i = 0;
  while (i < input.length) {
    const ch = input[i];

    if (ch === ASTERISK) {
      // A run of asterisks is one marker. Models emit ** for bold often enough that treating
      // the second one as content would litter the transcript with stray symbols.
      const openEnd = runEnd(input, i, ASTERISK);
      const close = findAsteriskClose(input, openEnd);
      if (close < 0) {
        // Nothing closes it. The asterisks are content, not markup.
        plain += input.slice(i, openEnd);
        i = openEnd;
        continue;
      }
      push('action', input.slice(openEnd, close));
      i = runEnd(input, close, ASTERISK);
      continue;
    }

    if (SPEECH_OPEN.has(ch)) {
      const close = findSpeechClose(input, i + 1, ch);
      if (close < 0) {
        plain += ch;
        i += 1;
        continue;
      }
      // The quotes are kept. Unlike asterisks they are punctuation a reader expects to see,
      // and speech stripped of them reads as narration in a different colour.
      push('speech', input.slice(i, close + 1));
      i = close + 1;
      continue;
    }

    plain += ch;
    i += 1;
  }

  flushPlain();
  return runs.filter((r) => r.text.length > 0);
}

/** Index just past a run of the same character starting at `from`. */
function runEnd(s: string, from: number, ch: string): number {
  let i = from;
  while (i < s.length && s[i] === ch) i += 1;
  return i;
}

/**
 * Find the asterisk that closes one opened before `from`, or -1.
 *
 * An empty pair (`**` alone, or `* *` with nothing but spaces) is not a close: it is either
 * bold markup with no content or a lone bullet, and treating it as an empty action run would
 * swallow the following text into the wrong colour.
 */
function findAsteriskClose(s: string, from: number): number {
  const at = s.indexOf(ASTERISK, from);
  if (at < 0) return -1;
  if (!s.slice(from, at).trim()) return -1;
  return at;
}

/** Find the quote closing the one at `open`, or -1 when the line never closes it. */
function findSpeechClose(s: string, from: number, opener: string): number {
  const closers = SPEECH_CLOSE[opener] ?? ['"'];
  for (let i = from; i < s.length; i += 1) {
    if (closers.includes(s[i])) {
      // An empty quotation is not speech; leave it as plain punctuation.
      return s.slice(from, i).trim() ? i : -1;
    }
  }
  return -1;
}
