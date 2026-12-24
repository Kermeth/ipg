/** A world's story as Markdown, to read or keep outside the app. */

export interface StoryLine {
  role: string;
  speakerName: string;
  content: string;
}

export interface StoryScene {
  name: string;
  /** Place and time, under the heading; "" for none. */
  when: string;
  lines: StoryLine[];
}

const ROLL = '[🎲 ';

export function storyText(world: string, scenes: StoryScene[]): string {
  const out = [`# ${oneLine(world)}`];
  for (const s of scenes) {
    const lines = s.lines.map(lineText).filter(Boolean);
    if (!lines.length) continue;
    out.push(`## ${oneLine(s.name)}`);
    if (s.when) out.push(`*${oneLine(s.when)}*`);
    out.push(...lines);
  }
  return `${out.join('\n\n')}\n`;
}

function lineText(m: StoryLine): string {
  const text = m.content
    .replace(/\r\n/g, '\n')
    .split('\n')
    .map((l) => (l.startsWith(ROLL) && l.endsWith(']') ? `> ${l.slice(1, -1)}` : l))
    .join('\n')
    .trim();
  if (!text) return '';
  if (m.role === 'system') return text.startsWith('> ') ? text : `*${text}*`;
  return m.role === 'narrator' || !m.speakerName ? text : `**${m.speakerName}:** ${text}`;
}

const oneLine = (s: string) => s.replace(/\s+/g, ' ').trim();
