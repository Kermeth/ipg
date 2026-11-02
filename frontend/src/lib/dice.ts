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

/** A reply streaming in may end inside a roll marker; hide it until the stream settles. */
export function hidePartialMarker(text: string): string {
  return text.replace(/\[\[[\s\S]*$/, '').trimEnd();
}

/** "/roll climb the wall" asks for a manual roll; returns the action, or null. */
export function rollCommand(text: string): string | null {
  const m = text.match(/^\/roll\s+(.+)$/is);
  return m ? m[1].trim() : null;
}
