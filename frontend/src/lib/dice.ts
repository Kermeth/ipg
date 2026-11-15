/** Roll lines in the transcript ("[🎲 Aria — pick the lock (hard): 4 + 3 (−1) = 6, failure]"),
 *  written by Go (dice.Result.Line), shown as chips rather than prose. */

export const ROLL_PREFIX = '[🎲 ';

export interface Segment {
  kind: 'text' | 'roll';
  text: string;
}

/** Splits a message into prose and roll lines, keeping every character of the prose. */
export function splitRolls(content: string): Segment[] {
  const out: Segment[] = [];
  let text = '';
  for (const line of content.split('\n')) {
    const t = line.trim();
    if (t.startsWith(ROLL_PREFIX) && t.endsWith(']')) {
      if (text.trim()) out.push({ kind: 'text', text: text.replace(/\n+$/, '') });
      text = '';
      out.push({ kind: 'roll', text: t.slice(ROLL_PREFIX.length, -1) });
    } else {
      text += (text ? '\n' : '') + line;
    }
  }
  if (text.trim()) out.push({ kind: 'text', text: text.replace(/^\n+/, '') });
  return out;
}

/** Which band a roll line ended in, for colouring. */
export function bandOf(rollText: string): 'hit' | 'partial' | 'miss' | 'off' {
  if (/success at a cost\s*$/.test(rollText)) return 'partial';
  if (/success\s*$/.test(rollText)) return 'hit';
  if (/failure\s*$/.test(rollText)) return 'miss';
  return 'off';
}

/** Go's roll line, "Aria — pick the lock (hard): 4 + 3 (−1) = 6, failure" (dice.Result.Line),
 *  and its backed-off form, "Aria backs off from: pick the lock" (dice.BackOffLine). Go keeps
 *  them in English whatever the story's language, since it reads them back. */
const ROLL_LINE = /^(.+?) — (.+) \(([a-z ]+)\): (\d+ \+ \d+(?: \([+−]\d+\))?) = (-?\d+), (.+)$/;
const OFF_LINE = /^(.+?) backs off from: (.+)$/;
const DIFFS = ['easy', 'normal', 'hard'];

type Translate = (key: string, params?: Record<string, string | number>) => string;

/** A roll line in the screen's language. Who and action are the story's own words and stay;
 *  a line it cannot read is shown as written. */
export function rollText(text: string, t: Translate): string {
  const off = text.match(OFF_LINE);
  if (off) return t('dice.lineOff', { who: off[1], action: off[2] });
  const m = text.match(ROLL_LINE);
  const band = bandOf(text);
  if (!m || band === 'off') return text;
  const diff = DIFFS.includes(m[3]) ? t(`dice.diff.${m[3]}`) : m[3];
  return t('dice.line', {
    who: m[1], action: m[2], diff, dice: m[4], total: m[5],
    band: t(`dice.band.${band}`).toLocaleLowerCase(),
  });
}

/** A reply streaming in may end inside a roll marker; hide it until the stream settles. */
export function hidePartialMarker(text: string): string {
  return text.replace(/\[\[[\s\S]*$/, '').trimEnd();
}

/** "/roll climb the wall" asks for a manual roll; returns the action, or null. */
export function rollCommand(text: string): string | null {
  const m = text.match(/^\/roll\s+(.+)$/is);
  return m ? m[1].trim() : null;
}
