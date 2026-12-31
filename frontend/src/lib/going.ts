/**
 * Reads where the player's words say they are going: "After that I went directly to the Train
 * Station" gives "Train Station". No model call, so it errs towards saying nothing: only
 * narrated moves count, never speech, wishes, memories or other people's moves, and never a walk
 * to the window. English and Spanish, whichever the screen is in: stories are written in both.
 */

import { escapeRegExp } from './voices.ts';

export interface Going {
  /** The place, as a name for the map ("train station" gives "Train Station"). */
  name: string;
  /** Where in the text the place's name starts. */
  at: number;
  /** Whether it reads as a place to add when the map has none; false for "to work", "to bed". */
  addable: boolean;
}

/** Lowercase, without accents, every run of anything but letters and digits one space. */
export function fold(s: string): string {
  return s
    .normalize('NFD')
    .replace(/\p{M}/gu, '')
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, ' ')
    .trim();
}

/** The rest of the sentence the text is in at at. */
export const restOfSentence = (text: string, at: number) => text.slice(at).split(/[.!?\n]/)[0];

const words = (s: string) => new Set(s.split(/\s+/).filter(Boolean));

const EN_TO = words(`go goes going went gone head heads headed heading walk walks walked walking run runs ran
  running drive drives drove driving ride rides rode riding travel travels traveled travelled travelling traveling
  return returns returned returning hurry hurries hurried rush rushes rushed move moves moved moving step steps
  stepped stepping come comes came get gets got sneak sneaks sneaked stroll strolls strolled wander wanders
  wandered fly flies flew climb climbs climbed descend descends descended make makes made arrive arrives arrived
  take takes took catch catches caught follow follows followed jog jogs jogged continue continues continued sail sails sailed cycle cycles cycled`);
// "leave for", "set off to": only with the word right after, or "I leave a note for" would count.
const EN_FOR = words('leave leaves leaving left head heads headed heading make makes made off out');
const EN_SET = words('set sets setting');
const EN_DIRECT = words('enter enters entered entering reach reaches reached reaching visit visits visited');
const ES_TO = words(`voy vamos vayamos fui fuimos va van fue vuelvo volvemos volví vuelve volvió regreso regresamos
  regresé regresa regresó camino caminamos caminé camina caminó corro corremos corrí corre corrió entro entramos
  entré entra entró llego llegamos llegué llega llegó salgo salimos salí sale salió dirijo dirigimos dirigí dirige
  dirigió subo subimos subí sube subió bajo bajamos bajé baja bajó viajo viajamos viajé viaja viajó marcho marché
  marcha marchó conduzco conduje conduce condujo`);
const EN_PREP = words('to into inside onto toward towards at');
const ES_PREP = words('a al hacia hasta en');
const EN_ART = words('the a an my our his her their your this that');
const ES_ART = words('el la los las un una mi nuestro nuestra su tu ese esa este esta');

// What sets a condition or a memory, for all that follows in the clause.
const HOLDS = words(`if when whenever while before until unless hope hopes hoped wish wishes wished imagine imagined remember remembers
  remembered si cuando mientras antes ojalá recuerdo recordé`);
// "I move my hand to", "I take the key to": something else goes there, unless it carries the player.
const CARRIES = words('move moves moved moving run runs ran running take takes took get gets got make makes made catch catches caught return returns returned returning');
const RIDES = words(`train taxi cab bus car bike bicycle motorcycle horse boat ferry tram subway metro plane flight ship carriage
  cart wagon elevator lift stairs staircase escalator way road path route street trail tunnel bridge shortcut detour ride walk trip`);
// Before the verb in its clause, these make it no move of the player's now.
const NOT_NOW = new Set([
  ...HOLDS,
  ...words(`not never no don't didn't doesn't won't can't cannot couldn't wouldn't shouldn't isn't aren't
  want wants wanted would could should might may used plan plans planned think thinks thought about had later tomorrow
  yesterday after he she they you it
  nunca jamás quiero quiere quería querría quisiera podría debería pienso pensé había mañana ayer después él ella ellos
  ellas usted`),
]);
// "I do not linger and I go": a new subject begins anew, and what was denied before it is no
// part of it. In Spanish the verb alone says who.
const AND = words('and but so then or y e pero entonces');
const SELF = words('i we yo nosotros nosotras');
const ES_SELF = /(?:o|oy|mos|é|í|fui|duje)$/;
// "After that I went", "después fui": only these make "after" a place in time already past.
const AFTER_THAT = /\b(?:after (?:that|this|which|(?:a|some|the) \w+)|después(?: de (?:eso|esto))?|soon after|shortly after)\b/giu;

// What people walk to that is no place of its own.
const NOT_A_PLACE = words(`door doors doorway window windows bed table workbench tables chair chairs sofa couch counter fridge desk mirror
  wardrobe dresser shower sink stove oven fireplace fire bench stool side edge corner end back front left right middle
  center top bottom rest others other one ones two car bus train taxi cab bike horse wall floor ground bookshelf shelf
  box chest closet cupboard drawer altar throne stairs staircase elevator lift person man woman men women girl boy guy
  crowd group people sound noise source light voice same next first last point conclusion way place thing things
  work bed sleep school class home get see sake trouble seat exit entrance him her them me us you it someone somebody nobody
  mom mum mother dad father parents brother sister friend friends boss bartender barman waiter waitress guard guards
  police senses rhythm password agreement
  puerta ventana cama mesa silla sofá mostrador nevera escritorio espejo armario ducha chimenea fuego banco lado
  borde esquina fondo final frente izquierda derecha centro resto otro otra otros otras coche autobús tren taxi caballo
  pared suelo caja cofre altar trono escaleras escalera ascensor persona hombre mujer chica chico grupo gente ruido
  sonido luz voz trabajo casa mismo misma siguiente lugar sitio vez salida entrada asiento
  madre padre padres hermano hermana amigo amiga amigos jefe jefa camarero camarera policía conclusión acuerdo`);
const STOP = words(`and then to with where while who that which for in on from because so but as ready when before after
  again now together by at into until since if looking i we he she they you is are was were has have had without
  through via along near next behind across around instead alone first once whose just only every each
  y e luego con donde mientras quien que para por en desde porque pero como lista listo cuando antes después otra
  ahora juntos junto hasta sin a al hacia si yo nosotros él ella ellos es era está estaba más solo sola`);
const JOIN = words('of the de del la las los el');
// What kind of place a name says it is, as fold writes it. Rooms are apart: only a new room goes
// on the map inside a building (levelFor).
const ROOM = words(`room kitchen bath bathroom toilet bedroom hall hallway corridor cellar basement attic balcony pantry study
  office lounge garage terrace chamber vault crypt library
  habitacion cuarto cocina bano aseo dormitorio salon pasillo sotano atico desvan balcon despensa estudio oficina garaje
  terraza camara cripta biblioteca sala`);
const KIND = new Set([
  ...ROOM,
  ...words(`station depot stop shop store market mall park garden square street road avenue bridge pier harbour harbor
  port airport building tower house hotel inn tavern pub bar cafe restaurant club theatre theater cinema museum
  school university college hospital clinic pharmacy church temple chapel cathedral shrine cemetery graveyard
  castle palace fort prison jail barracks headquarters gym pool beach lake river forest woods cave mine mill farm ruins
  district quarter center centre village town city camp bank bakery
  estacion parada tienda mercado parque jardin plaza calle avenida puente muelle puerto aeropuerto edificio torre
  posada taberna restaurante teatro cine museo escuela universidad hospital clinica farmacia iglesia templo capilla
  catedral santuario cementerio castillo palacio fuerte prision carcel cuartel gimnasio piscina playa lago bosque cueva
  mina molino granja ruinas barrio pueblo ciudad banco panaderia`),
]);
const says = (name: string, kinds: Set<string>) => fold(name).split(' ').some((w) => kinds.has(w));
/** Whether a name is a room's ("Guest Bedroom"). */
export const saysRoom = (name: string) => says(name, ROOM);

// How a story speaks of a person: titles before the name, and what only they do or have after it.
const anyOf = (s: string) => `(?:${[...words(s)].join('|')})`;
const whole = (pattern: string) => new RegExp(`(?<![\\p{L}\\p{N}])(?:${pattern})(?![\\p{L}\\p{N}])`, 'iu');
const TITLE = anyOf(`mr mrs ms miss dr doctor sir lady lord officer captain sergeant detective chief father sister brother
  uncle aunt señor señora don doña doctora capitán sargento tío tía`);
const DOES = anyOf(`say says said ask asks asked reply replies replied nod nods nodded shrug shrugs shrugged smile smiles
  smiled grin grins grinned frown frowns frowned laugh laughs laughed sigh sighs sighed mutter mutters muttered whisper
  whispers whispered look looks looked glance glances glanced stare stares stared turn turns turned lean leans leaned
  step steps stepped walk walks walked shakes shook raise raises raised wipe wipes wiped speak speaks spoke think thinks
  thought himself herself
  dice dijo pregunta preguntó responde respondió asiente asintió sonríe sonrió suspira suspiró murmura murmuró mira miró
  susurra susurró`);
const HAS = anyOf(`eye eyes face hand hands voice head shoulder shoulders gaze smile jaw lips brow arm arms expression`);
const PERSON_AFTER = ` ${DOES}| stands? up| crosses (?:his|her)| ?['’]s (?:\\w+ )?${HAS}`;
// What is said of a person walked up to.
const WALKED_UP_TO = whole(
  [
    '(?:in front of|beside|next to|behind|facing|face|hug|kiss|greet) (?:him|her|them)',
    '(?:him|her|them) in the eyes?',
    '(?:his|her|their) (?:eyes?|face|hands?|shoulders?|arms?|side|collar)',
    '(?:frente|junto|al lado|detrás|delante) (?:a|de) (?:él|ella|ellos|ellas)',
    'a los ojos|sus ojos|su (?:lado|hombro|mano|cara)',
  ].join('|'),
);

/** Whether the name the text has at at, on no map, is somebody's rather than a place's: a person
 *  the story noted (mentioned), one the text goes on to treat as such, or whom the latest
 *  messages (story) speak of. A name that says its kind of place is a place whoever shares it. */
export function isSomebody(name: string, text: string, at: number, mentioned: string[], story: string[]): boolean {
  if (says(name, KIND)) return false;
  const said = fold(name);
  if (mentioned.some((m) => fold(m) === said || fold(m).split(' ').at(0) === said || fold(m).split(' ').at(-1) === said)) return true;
  if (new RegExp(`^${TITLE} `, 'iu').test(name) || WALKED_UP_TO.test(restOfSentence(narrated(text), at))) return true;
  const told = escapeRegExp(name);
  const spoken = whole(`${TITLE}\\.? ${told}|${told}(?:${PERSON_AFTER})`);
  return story.some((s) => spoken.test(s));
}

const ENDING_IN_ING = words('building landing parking living dining shopping training waiting meeting changing dressing sitting swimming clearing crossing wedding');

/** Speech blanked out, every other character where it was. */
function narrated(text: string): string {
  const blank = (m: string) => ' '.repeat(m.length);
  return text.replace(/"[^"]*(?:"|$)/g, blank).replace(/[“«„][^”»“]*(?:[”»“]|$)/g, blank);
}

interface Token {
  /** The word as written, and lowercase with straight apostrophes. */
  w: string;
  l: string;
  at: number;
}

/** Where the subject a word joins on begins, when it is the player again ("and I go", "y voy"),
 *  or -1. */
function selfAfter(toks: Token[], i: number, self: Set<string>): number {
  if (!AND.has(toks[i].l) || toks.slice(0, i).some((k) => HOLDS.has(k.l))) return -1;
  let s = i + 1;
  while (AND.has(toks[s]?.l)) s++;
  const verb = /^(?:me|nos)$/.test(toks[s]?.l ?? '') ? toks[s + 1] : toks[s];
  const again = SELF.has(toks[s]?.l) || self.has(toks[s]?.l) || (!!verb && ES_TO.has(verb.l) && ES_SELF.test(verb.l));
  return again ? s : -1;
}

/** Whether an English move that needs a preposition starts here, idioms included. */
function movesTo(toks: Token[], i: number): boolean {
  const { l } = toks[i];
  const next = toks[i + 1]?.l;
  return (
    EN_TO.has(l) ||
    (EN_SET.has(l) && (next === 'off' || next === 'out')) ||
    (EN_FOR.has(l) && next === 'for') ||
    (l === 'way' && /^(?:my|our)$/.test(toks[i - 1]?.l ?? ''))
  );
}

/** Whether the words between a verb and its preposition say that some thing is what moves. */
function movesThing(verb: string, between: Token[]): boolean {
  return CARRIES.has(verb) && between.some((k, i) => k.l === 'it' || (EN_ART.has(k.l) && i < between.length - 1)) && !between.some((k) => RIDES.has(k.l));
}

const upper = (w: string) => /^\p{Lu}/u.test(w);
/** Part of a name in capitals: "Room 10". A number alone begins none ("the 3rd floor"). */
const capital = (w: string) => upper(w) || /^\p{N}/u.test(w);

/** The last place the text says the player goes to, or null. player is their name; others are
 *  the cast's, whose moves are not the player's and who are no place themselves. */
export function goingTo(text: string, player = '', others: string[] = []): Going | null {
  const lower = (s: string) => s.toLowerCase().replace(/’/g, "'");
  const self = words(lower(player));
  const cast = new Set(others.flatMap((n) => [...words(lower(n))]).filter((w) => !self.has(w) && !JOIN.has(w)));
  let found: Going | null = null;

  // Each clause apart, so a wish in one does not hide a move in the next.
  for (const clause of narrated(text).matchAll(/[^.,;:!?\n()*—…]+/g)) {
    const toks: Token[] = [...clause[0].matchAll(/[\p{L}\p{N}](?:[\p{L}\p{N}]|['’-](?=[\p{L}\p{N}]))*/gu)].map((m) => ({
      w: m[0],
      l: lower(m[0]),
      at: clause.index + m.index,
    }));
    const past = new Set<number>();
    for (const m of clause[0].matchAll(AFTER_THAT)) {
      toks.forEach((k, i) => {
        if (k.at >= clause.index + m.index && k.at < clause.index + m.index + m[0].length) past.add(i);
      });
    }
    let from = 0;
    for (let i = 0; i < toks.length; i++) {
      const anew = selfAfter(toks, i, self);
      if (anew >= 0) from = anew;
      const es = ES_TO.has(toks[i].l);
      const direct = EN_DIRECT.has(toks[i].l);
      if (!es && !direct && !movesTo(toks, i)) continue;
      const before = toks.slice(from, i).filter((_, j) => !past.has(from + j));
      if (before.some((k) => NOT_NOW.has(k.l) || cast.has(k.l.replace(/'s$/, '')))) continue;

      // The place follows a preposition a few words on: "went directly to", "make my way to".
      let p = i + 1;
      if (!direct) {
        const prep = es ? ES_PREP : EN_PREP;
        const leads = (q: number) => prep.has(toks[q].l) || (toks[q].l === 'for' && EN_FOR.has(toks[q - 1].l));
        while (p < toks.length && p <= i + 4 && !leads(p)) p++;
        if (p >= toks.length || !leads(p) || movesThing(toks[i].l, toks.slice(i + 1, p))) continue;
        p++;
        // "back in to", "voy hasta en"; and "a" of "a la".
        if (p < toks.length && prep.has(toks[p].l)) p++;
      }
      const contracted = toks[p - 1]?.l === 'al';
      const apart = !!toks[p] && (es ? ES_ART : EN_ART).has(toks[p].l);
      if (apart) p++;

      const name: Token[] = [];
      for (let q = p; q < toks.length && name.length < 6; q++) {
        const { w, l } = toks[q];
        const last = name.at(-1);
        const joins = JOIN.has(l) && !!last;
        // A name in capitals ends where they do; "Greta's room" goes on past the owner.
        if (last && upper(name[0].w) && !capital(w) && !joins && !/['’]s$/.test(last.w) && !JOIN.has(last.l) && !says(l, KIND)) break;
        if (!joins && !capital(w) && (STOP.has(l) || (/ing$/.test(l) && !ENDING_IN_ING.has(l)) || (last && /ly$|mente$/.test(l)))) break;
        name.push(toks[q]);
      }
      while (name.length && JOIN.has(name.at(-1)!.l)) name.pop();
      if (!name.length) continue;
      from = p + name.length;

      // What it is comes first in Spanish and last in English, but before an "of".
      const of = name.findIndex((k) => k.l === 'of');
      const head = es ? name[0].l : name[of > 0 ? of - 1 : name.length - 1].l;
      const proper = upper(name[0].w);
      const isPerson = name.every((k) => cast.has(k.l) || self.has(k.l));
      found = {
        name: named(name.map((k) => k.w), es),
        at: name[0].at,
        addable: (contracted || apart || proper) && !isPerson && !NOT_A_PLACE.has(head),
      };
    }
  }
  return found;
}

/** Written as a map writes it: every word in English, the first in Spanish. */
function named(ws: string[], es: boolean): string {
  return ws
    .map((w, i) => (i > 0 && (es || JOIN.has(w.toLowerCase())) ? w : w[0].toUpperCase() + w.slice(1)))
    .join(' ');
}
