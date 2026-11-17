// People the story knows: how a suggested person reads, and whether "@innkeeper" names
// somebody by their role.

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
