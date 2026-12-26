// People the story knows: how a suggested person reads, and whom a leading "@Garrik" or
// "@innkeeper" addresses.

/** A suggested person or idea: a name, or a role at a place ("innkeeper · Rusty Anchor"). */
export function personLabel(p: { name: string; role?: string; place?: string }): string {
  if (p.name) return p.name;
  const role = p.role ?? '';
  return p.place && !role.toLowerCase().includes(p.place.toLowerCase()) ? `${role} · ${p.place}` : role;
}

const articles = ['the', 'a', 'an', 'el', 'la', 'los', 'las', 'un', 'una'];
const cuts = [' · ', ' of ', ' at ', ' from ', ' in ', ' de ', ' del ', ' en '];

/** The word a role is known by, as Go's prompt.RoleHead: "innkeeper at Rusty Anchor" is "innkeeper". */
export function roleHead(role: string): string {
  let s = role.toLowerCase().trim().replace(/\s+/g, ' ');
  const first = s.split(' ')[0];
  if (articles.includes(first)) s = s.slice(first.length).trim();
  const poss = s.lastIndexOf("'s ");
  if (poss >= 0) s = s.slice(poss + 3);
  for (const c of cuts) {
    const i = s.indexOf(c);
    if (i >= 0) s = s.slice(0, i);
  }
  const words = s.split(' ').filter(Boolean);
  return (words[words.length - 1] ?? '').replace(/[^\p{L}\p{N}]/gu, '');
}

/** The one character whose role the typed word names, preferring those present, or undefined. */
export function byRole<T extends { role?: string; id: string }>(said: string, people: T[], present: string[]): T | undefined {
  const head = roleHead(said);
  if (!head) return undefined;
  const hits = people.filter((p) => p.role && roleHead(p.role) === head);
  const here = hits.filter((p) => present.includes(p.id));
  if (here.length === 1) return here[0];
  return hits.length === 1 ? hits[0] : undefined;
}

type Person = { id: string; name: string; role?: string };

const firstWord = (s: string) => (s.trim().match(/^[\p{L}\p{N}'’-]+/u)?.[0] ?? '').toLowerCase();

/** The line after "@name", without the comma that may follow it. */
const rest = (raw: string, name: string) => raw.slice(1 + name.length).replace(/^[\s,:]+/, '');

/** The one character with that first name, preferring those present, or undefined. */
function byFirstName(word: string, people: Person[], present: string[]): Person | undefined {
  const hits = word ? people.filter((p) => firstWord(p.name) === word) : [];
  const here = hits.filter((p) => present.includes(p.id));
  if (here.length === 1) return here[0];
  return hits.length === 1 ? hits[0] : undefined;
}

/**
 * Whom a line starting with "@" addresses, and the line without it: a full name, a first name
 * only one of them has, or a role. `narrator` are the narrator's names. Undefined when nobody.
 */
export function mentioned(raw: string, people: Person[], present: string[], narrator: string[]):
  { to: string | null; body: string } | undefined {
  if (!raw.startsWith('@')) return undefined;
  const said = raw.slice(1).toLowerCase();
  const word = firstWord(said);
  if (narrator.some((n) => n.toLowerCase() === word)) return { to: null, body: rest(raw, word) };
  // Longest name first, so "@Torvin Black" beats "@Torvin".
  const full = [...people].sort((a, b) => b.name.length - a.name.length).find((p) => said.startsWith(p.name.toLowerCase()));
  if (full) return { to: full.id, body: rest(raw, full.name) };
  const hit = byFirstName(word, people, present) ?? byRole(word, people, present);
  return hit && { to: hit.id, body: rest(raw, word) };
}

/** The shortest "@" name that addresses this person: their first name when nobody shares it. */
export function mentionName(p: Person, people: Person[], present: string[]): string {
  const word = p.name.trim().split(/\s+/)[0];
  return mentioned('@' + word, people, present, [])?.to === p.id ? word : p.name;
}
