// Which expression portrait a tracked mood shows.
//
// The tracker writes moods as free text ("cynical and desperate", "irritated but serene");
// a character's expression portraits are named by label, usually SillyTavern's 28 (so its
// expression packs work as they are), or anything the user named a file. This only decides
// which picture to draw: the prompts never see it.

/** SillyTavern's expression labels, in its own order. */
export const EXPRESSIONS = [
  'admiration', 'amusement', 'anger', 'annoyance', 'approval', 'caring', 'confusion', 'curiosity',
  'desire', 'disappointment', 'disapproval', 'disgust', 'embarrassment', 'excitement', 'fear',
  'gratitude', 'grief', 'joy', 'love', 'nervousness', 'neutral', 'optimism', 'pride',
  'realization', 'relief', 'remorse', 'sadness', 'surprise',
] as const;

// Words of a mood, by the expression they mean.
const WORDS: Record<string, string[]> = {
  admiration: ['admiring', 'admire', 'admires', 'impressed', 'awed', 'awe', 'respectful', 'reverent', 'starstruck'],
  amusement: ['amused', 'amusing', 'entertained', 'playful', 'teasing', 'mischievous', 'smirking', 'giggly', 'laughing', 'cheeky', 'wry'],
  anger: ['angry', 'furious', 'enraged', 'rage', 'livid', 'hostile', 'wrathful', 'seething', 'outraged', 'aggressive', 'fierce', 'vengeful', 'defiant', 'murderous'],
  annoyance: ['annoyed', 'irritated', 'irritable', 'exasperated', 'impatient', 'frustrated', 'grumpy', 'cranky', 'bothered', 'peeved', 'testy', 'cross', 'snappish', 'bitter', 'sullen'],
  approval: ['approving', 'satisfied', 'pleased', 'agreeable', 'accepting'],
  caring: ['caring', 'tender', 'protective', 'concerned', 'nurturing', 'compassionate', 'gentle', 'kind', 'sympathetic', 'motherly', 'soothing', 'pitying'],
  confusion: ['confused', 'puzzled', 'perplexed', 'bewildered', 'disoriented', 'baffled', 'uncertain', 'unsure', 'lost', 'dazed'],
  curiosity: ['curious', 'intrigued', 'inquisitive', 'interested', 'fascinated', 'probing'],
  desire: ['desire', 'desiring', 'lustful', 'lust', 'aroused', 'flirtatious', 'flirty', 'seductive', 'sultry', 'longing', 'yearning', 'horny'],
  disappointment: ['disappointed', 'dejected', 'crestfallen', 'deflated', 'let'],
  disapproval: ['disapproving', 'judgmental', 'judgemental', 'stern', 'disdainful', 'contemptuous', 'cynical', 'skeptical', 'sceptical', 'scornful', 'cold', 'dismissive', 'critical', 'distrustful', 'unimpressed', 'icy', 'aloof'],
  disgust: ['disgusted', 'revolted', 'repulsed', 'nauseated', 'grossed', 'sickened'],
  embarrassment: ['embarrassed', 'flustered', 'sheepish', 'blushing', 'shy', 'awkward', 'bashful', 'mortified', 'self-conscious'],
  excitement: ['excited', 'eager', 'thrilled', 'enthusiastic', 'energetic', 'giddy', 'elated', 'exhilarated', 'pumped', 'keen'],
  fear: ['afraid', 'scared', 'frightened', 'terrified', 'fearful', 'panicked', 'panicking', 'desperate', 'horrified', 'alarmed', 'trembling', 'cornered'],
  gratitude: ['grateful', 'thankful', 'appreciative', 'indebted'],
  grief: ['grieving', 'mournful', 'heartbroken', 'devastated', 'bereaved', 'despairing', 'despair', 'anguished', 'broken', 'shattered'],
  joy: ['happy', 'joyful', 'cheerful', 'glad', 'delighted', 'ecstatic', 'jubilant', 'merry', 'upbeat', 'content', 'warm', 'bright', 'beaming', 'smiling', 'carefree'],
  love: ['loving', 'affectionate', 'adoring', 'devoted', 'infatuated', 'smitten', 'romantic', 'fond', 'enamored', 'enamoured', 'doting'],
  nervousness: ['nervous', 'anxious', 'tense', 'uneasy', 'worried', 'apprehensive', 'jittery', 'wary', 'edgy', 'restless', 'hesitant', 'guarded', 'defensive', 'suspicious', 'skittish', 'paranoid', 'insecure'],
  neutral: ['neutral', 'calm', 'composed', 'serene', 'impassive', 'indifferent', 'stoic', 'focused', 'relaxed', 'tired', 'bored', 'sleepy', 'weary', 'exhausted', 'blank', 'collected', 'professional', 'quiet'],
  optimism: ['optimistic', 'hopeful', 'encouraged', 'upbeat', 'positive'],
  pride: ['proud', 'smug', 'confident', 'triumphant', 'haughty', 'arrogant', 'dignified', 'self-assured', 'determined', 'resolute', 'victorious', 'cocky', 'regal'],
  realization: ['realizing', 'realising', 'enlightened', 'dawning', 'understanding', 'epiphany'],
  relief: ['relieved', 'reassured', 'soothed', 'unburdened'],
  remorse: ['remorseful', 'guilty', 'regretful', 'sorry', 'apologetic', 'ashamed', 'contrite'],
  sadness: ['sad', 'unhappy', 'melancholy', 'melancholic', 'depressed', 'sorrowful', 'gloomy', 'downcast', 'hurt', 'lonely', 'wistful', 'tearful', 'crying', 'upset', 'miserable', 'hollow', 'forlorn', 'glum'],
  surprise: ['surprised', 'shocked', 'astonished', 'startled', 'stunned', 'amazed', 'speechless', 'taken'],
};

// Spanish words, accents optional (they are folded away before matching). An adjective is
// written once, in the masculine: -o gives -a, -or gives -ora, -on gives -ona.
const PALABRAS: Record<string, string[]> = {
  admiration: ['admirado', 'impresionado', 'respetuoso', 'reverente', 'maravillado', 'embelesado', 'admiracion'],
  amusement: ['divertido', 'jugueton', 'burlon', 'travieso', 'risueno', 'picaro', 'socarron', 'bromista', 'diversion'],
  anger: ['enfadado', 'enojado', 'furioso', 'colerico', 'iracundo', 'rabioso', 'hostil', 'airado', 'indignado', 'agresivo', 'feroz', 'vengativo', 'desafiante', 'rabia', 'ira', 'furia'],
  annoyance: ['molesto', 'irritado', 'irritable', 'exasperado', 'impaciente', 'frustrado', 'grunon', 'malhumorado', 'fastidiado', 'amargado', 'hosco', 'mosqueado', 'harto', 'fastidio'],
  approval: ['satisfecho', 'complacido', 'conforme', 'aprobador'],
  caring: ['tierno', 'protector', 'compasivo', 'amable', 'bondadoso', 'maternal', 'comprensivo', 'atento', 'dulce', 'carinoso'],
  confusion: ['confundido', 'confuso', 'perplejo', 'desconcertado', 'desorientado', 'aturdido', 'dudoso', 'perdido', 'confusion'],
  curiosity: ['curioso', 'intrigado', 'interesado', 'fascinado', 'inquisitivo', 'curiosidad'],
  desire: ['deseo', 'lujurioso', 'excitado', 'coqueto', 'seductor', 'sensual', 'anhelante', 'cachondo', 'provocativo', 'deseoso'],
  disappointment: ['decepcionado', 'desilusionado', 'desanimado', 'chafado', 'decepcion'],
  disapproval: ['desaprobador', 'severo', 'desdenoso', 'despectivo', 'cinico', 'esceptico', 'frio', 'distante', 'critico', 'desconfiado', 'seco', 'gelido', 'altanero'],
  disgust: ['asqueado', 'repugnado', 'asco', 'repugnancia'],
  embarrassment: ['avergonzado', 'ruborizado', 'sonrojado', 'timido', 'cohibido', 'azorado', 'abochornado', 'apurado', 'incomodo', 'verguenza'],
  excitement: ['emocionado', 'entusiasmado', 'euforico', 'exaltado', 'animado', 'ilusionado', 'entusiasmo', 'emocion'],
  fear: ['asustado', 'aterrado', 'aterrorizado', 'temeroso', 'atemorizado', 'espantado', 'desesperado', 'horrorizado', 'alarmado', 'tembloroso', 'acorralado', 'miedo', 'panico', 'terror'],
  gratitude: ['agradecido', 'gratitud'],
  grief: ['afligido', 'desconsolado', 'destrozado', 'devastado', 'desolado', 'angustiado', 'roto', 'duelo', 'desesperanzado'],
  joy: ['feliz', 'alegre', 'contento', 'encantado', 'jubiloso', 'radiante', 'sonriente', 'calido', 'despreocupado', 'dichoso', 'alegria', 'felicidad'],
  love: ['enamorado', 'afectuoso', 'devoto', 'amoroso', 'apasionado', 'amor'],
  nervousness: ['nervioso', 'ansioso', 'tenso', 'inquieto', 'preocupado', 'receloso', 'cauteloso', 'suspicaz', 'intranquilo', 'asustadizo', 'inseguro', 'alerta', 'vigilante', 'defensivo', 'nervios', 'ansiedad'],
  neutral: ['tranquilo', 'sereno', 'calmado', 'impasible', 'indiferente', 'estoico', 'concentrado', 'relajado', 'cansado', 'aburrido', 'somnoliento', 'agotado', 'exhausto', 'serio', 'profesional', 'callado', 'ocupado', 'pensativo'],
  optimism: ['optimista', 'esperanzado', 'positivo', 'esperanza'],
  pride: ['orgulloso', 'engreido', 'confiado', 'seguro', 'triunfante', 'altivo', 'arrogante', 'digno', 'decidido', 'resuelto', 'victorioso', 'chulo', 'regio', 'orgullo'],
  realization: ['comprendiendo', 'iluminado', 'revelacion'],
  relief: ['aliviado', 'tranquilizado', 'reconfortado', 'alivio'],
  remorse: ['arrepentido', 'culpable', 'apenado', 'contrito', 'compungido', 'culpa', 'remordimiento'],
  sadness: ['triste', 'infeliz', 'melancolico', 'deprimido', 'apesadumbrado', 'sombrio', 'dolido', 'herido', 'nostalgico', 'lloroso', 'llorando', 'miserable', 'desdichado', 'abatido', 'tristeza'],
  surprise: ['sorprendido', 'asombrado', 'atonito', 'estupefacto', 'pasmado', 'boquiabierto', 'sobresaltado', 'sorpresa'],
};

/** A Spanish adjective's feminine, or '' when it has none of its own. */
function feminine(w: string): string {
  if (w.endsWith('o')) return w.slice(0, -1) + 'a';
  if (w.endsWith('or') || w.endsWith('on')) return w + 'a';
  return '';
}

/** Lower case with accents folded away: "Enfadada", "tímido" and "timido" compare alike. */
function fold(s: string): string {
  return s.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '');
}

// What to show when a character lacks the expression a mood means, nearest first.
const NEAR: Record<string, string[]> = {
  admiration: ['love', 'joy'],
  amusement: ['joy'],
  anger: ['annoyance', 'disapproval'],
  annoyance: ['anger', 'disapproval'],
  approval: ['joy'],
  caring: ['love', 'joy'],
  confusion: ['surprise'],
  curiosity: ['surprise'],
  desire: ['love'],
  disappointment: ['sadness'],
  disapproval: ['annoyance', 'disgust'],
  disgust: ['disapproval'],
  embarrassment: ['nervousness'],
  excitement: ['joy'],
  fear: ['nervousness'],
  gratitude: ['joy', 'relief'],
  grief: ['sadness'],
  joy: ['amusement', 'excitement'],
  love: ['desire', 'caring', 'joy'],
  nervousness: ['fear'],
  optimism: ['joy'],
  pride: ['approval', 'joy'],
  realization: ['surprise'],
  relief: ['joy'],
  remorse: ['sadness', 'embarrassment'],
  sadness: ['grief', 'disappointment'],
  surprise: [],
  neutral: [],
};

const BY_WORD = new Map<string, string>();
for (const [label, words] of Object.entries(WORDS)) {
  BY_WORD.set(label, label);
  for (const w of words) if (!BY_WORD.has(w)) BY_WORD.set(w, label);
}
for (const [label, words] of Object.entries(PALABRAS)) {
  for (const w of words) {
    for (const f of [w, feminine(w)]) if (f && !BY_WORD.has(f)) BY_WORD.set(f, label);
  }
}

const NEGATIONS = new Set(['not', 'no', 'never', 'hardly', 'less', 'sin', 'nada', 'nunca', 'poco', 'ni']);

/**
 * The expression a mood shows, among the labels a character has, or '' for their main
 * portrait. The mood's words are read in order and the first that means something the
 * character has a picture for wins: the label itself ("flustered.png" for "flustered"),
 * then the expression the word means, then the nearest one they have. A negated word
 * ("not angry") is skipped.
 */
export function faceFor(mood: string, labels: readonly string[]): string {
  if (!mood || labels.length === 0) return '';
  // A label by its folded spelling, so "alegría.png" answers "alegria" and "Alegría".
  const have = new Map(labels.map((l) => [fold(l), l]));
  const words = fold(mood).match(/\p{L}+(?:-\p{L}+)*/gu) ?? [];
  for (let i = 0; i < words.length; i++) {
    const w = words[i];
    if (i > 0 && NEGATIONS.has(words[i - 1])) continue;
    const own = have.get(w);
    if (own) return own;
    const meant = BY_WORD.get(w);
    if (!meant) continue;
    for (const l of [meant, ...(NEAR[meant] ?? [])]) {
      const got = have.get(l);
      if (got) return got;
    }
  }
  return '';
}
