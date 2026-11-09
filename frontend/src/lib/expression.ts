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

const NEGATIONS = new Set(['not', 'no', 'never', 'hardly', 'less']);

/**
 * The expression a mood shows, among the labels a character has, or '' for their main
 * portrait. The mood's words are read in order and the first that means something the
 * character has a picture for wins: the label itself ("flustered.png" for "flustered"),
 * then the expression the word means, then the nearest one they have. A negated word
 * ("not angry") is skipped.
 */
export function faceFor(mood: string, labels: readonly string[]): string {
  if (!mood || labels.length === 0) return '';
  const have = new Set(labels);
  const words = mood.toLowerCase().match(/[a-z]+(?:-[a-z]+)*/g) ?? [];
  for (let i = 0; i < words.length; i++) {
    const w = words[i];
    if (i > 0 && NEGATIONS.has(words[i - 1])) continue;
    if (have.has(w)) return w;
    const meant = BY_WORD.get(w);
    if (!meant) continue;
    for (const l of [meant, ...(NEAR[meant] ?? [])]) {
      if (have.has(l)) return l;
    }
  }
  return '';
}
