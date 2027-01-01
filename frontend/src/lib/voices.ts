// Who says each quoted line of a narrator's message, so it can take that character's colour.
//
// Presentation only, and a guess: the narrator writes "Rin turns. "Move."" without saying who
// speaks. A speech tag decides first: right after the quote (""Move," Rin snaps.") or leading
// into it ("Rin snaps: "Move.""); a tag whose speaker is nameless ("the dockworker bellows",
// "someone shouts") is someone outside the cast, and the quote stays uncoloured. Otherwise
// the quote goes to the first name of the nearest sentence before it in its paragraph that
// names anyone, else to the last person named earlier in the message. Nobody named: no colour,
// and the line keeps the palette's speech colour.
// Callers leave the player out: the narrator names them mostly as the one being spoken to.

import type { Run } from './prose';

export type Voice = { name: string; colour: string };

type Mention = { at: number; colour: string };

const LETTER = /[\p{L}\p{N}]/u;

export function escapeRegExp(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

// Every whole-word mention of a voice in text: by full name, or by a multi-word name's first
// word ("Rin" for "Rin Tohsaka").
function mentions(text: string, voices: Voice[]): Mention[] {
  const out: Mention[] = [];
  for (const v of voices) {
    if (!v.colour) continue;
    const forms = new Set([v.name.trim()]);
    const first = v.name.trim().split(/\s+/)[0];
    if (first.length >= 3) forms.add(first);
    for (const form of forms) {
      if (!form) continue;
      const re = new RegExp(escapeRegExp(form), 'giu');
      // A name written with a capital needs one where it appears, as Go's namedIn: "Odo mira
      // a Aria" ("looks at") does not name Mira.
      const capital = form[0] !== form[0].toLowerCase();
      for (const m of text.matchAll(re)) {
        const before = text[m.index - 1] ?? '';
        const after = text[m.index + m[0].length] ?? '';
        if (LETTER.test(before) || LETTER.test(after)) continue;
        if (capital && m[0][0] === m[0][0].toLowerCase()) continue;
        out.push({ at: m.index, colour: v.colour });
      }
    }
  }
  return out.sort((a, b) => a.at - b.at);
}

// A tag or sentence opening with a speaker who has no name: an uncarded extra. A tag may open
// with its verb, lowercase ("said the dockworker"), as a Spanish tag always does ("—gritó el
// estibador"), so Spanish articles and pronouns count too.
const ARTICLE =
  /^(the|a|an|another|one of|someone|somebody|a voice|el|la|los|las|un|una|unos|unas|otro|otra|alguien|una voz)(?![\p{L}\p{N}])/iu;
const VERB = /^\p{Ll}+\s+/u;
const NAMELESS = {
  test(s: string): boolean {
    const rest = s.replace(/^[\s*,;:—–-]*/, '');
    const verb = VERB.exec(rest);
    return ARTICLE.test(rest) || (verb !== null && ARTICLE.test(rest.slice(verb[0].length)));
  },
};

// Where the sentence ending at position p starts, never before from. The sentence's own end
// (its stop and the space after it) is stepped over first.
function sentenceStart(text: string, p: number, from: number): number {
  let q = p;
  while (q > from && /[\s.!?…]/.test(text[q - 1])) q--;
  for (let i = q - 1; i > from; i--) {
    if (/[.!?…]/.test(text[i]) && /\s/.test(text[i + 1] ?? '')) return i + 1;
  }
  return from;
}

/** One colour per run: the speaker's for a speech run that can be placed, '' otherwise. */
export function voiceColours(runs: Run[], voices: Voice[]): string[] {
  // Positions in the joined text; quotes are kept out of the text names are looked for in,
  // since a name inside a quote is someone being spoken to or about.
  let text = '';
  const spans: { start: number; end: number }[] = [];
  for (const r of runs) {
    const start = text.length;
    text += r.kind === 'speech' ? ' '.repeat(r.text.length) : r.text;
    spans.push({ start, end: text.length });
  }
  const found = mentions(text, voices);
  if (found.length === 0) return runs.map(() => '');

  return runs.map((r, i) => {
    if (r.kind !== 'speech') return '';
    const { start, end } = spans[i];
    const para = Math.max(text.lastIndexOf('\n\n', start), 0);
    const paraEnd = (() => {
      const n = text.indexOf('\n\n', end);
      return n < 0 ? text.length : n;
    })();
    // A speech tag right after it: the first words after the quote, in its paragraph.
    const tail = text.slice(end, paraEnd);
    const firstWord = end + tail.length - tail.replace(/^[\s*,;:—–-]*/, '').length;
    // Or the word after a lowercase verb: "says Rin", "dijo Juan".
    const verb = VERB.exec(text.slice(firstWord, paraEnd));
    const tag = found.find((m) => m.at === firstWord || (verb !== null && m.at === firstWord + verb[0].length));
    if (tag) return tag.colour;
    if (NAMELESS.test(tail)) return '';
    // A tag leading into it: the sentence the quote finishes (no stop before the quote).
    const lead = text.slice(para, start).trimEnd();
    if (lead && !/[.!?…]$/.test(lead)) {
      const s = sentenceStart(text, start, para);
      const inLead = found.filter((m) => m.at >= s && m.at < start);
      if (inLead.length) return inLead[0].colour;
      if (NAMELESS.test(text.slice(s, start))) return '';
    }
    // The nearest sentence before it in its paragraph that names someone: its first name.
    let p = start;
    while (p > para) {
      const s = sentenceStart(text, p, para);
      const inSentence = found.filter((m) => m.at >= s && m.at < p);
      if (inSentence.length) return inSentence[0].colour;
      if (s === p) break;
      p = s;
    }
    // A speech tag after it in its paragraph.
    const after = found.find((m) => m.at >= end && m.at < paraEnd);
    if (after) return after.colour;
    // The last person named before it.
    const before = found.filter((m) => m.at < start);
    return before.length ? before[before.length - 1].colour : '';
  });
}
