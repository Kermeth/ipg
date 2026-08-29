package agents

import (
	"strings"
	"unicode"
)

// maxNameRunes bounds a proposed name.
//
// A model that has decided to answer with a sentence rather than a name will run past this
// almost immediately, which makes length a cheap first filter on output that was never a
// name at all.
const maxNameRunes = 40

// articles are stripped from the front of a proposed name.
//
// The referee answers with whatever the player wrote, and players write "the bandit". Without
// this, "the bandit", "a bandit" and "Bandit" are three different characters, and the same
// road-thief would be created afresh every turn.
var articles = map[string]bool{
	"the": true, "a": true, "an": true, // English
	"el": true, "la": true, "los": true, "las": true, "un": true, "una": true, // Spanish
}

// notAName rejects answers that are grammatically a name but semantically an absence.
//
// A model asked who the target is and having no answer reaches for one of these rather than
// leaving the field empty, and each would otherwise become a character called "Nobody"
// carrying a sword wound.
var notAName = map[string]bool{
	"none": true, "nobody": true, "no one": true, "noone": true, "nothing": true,
	"n a": true, "na": true, "null": true, "nil": true, "unknown": true, "unnamed": true,
	"empty": true, "target": true, "actor": true, "player": true, "self": true,
	"scene": true, "air": true, "ground": true, "nadie": true, "ninguno": true,
	"ninguna": true, "nada": true, "desconocido": true, "objetivo": true,
}

// absencePrefix is the subset of notAName that cannot begin a real name.
//
// Kept narrower than notAName on purpose: a name may legitimately open with "target", "player"
// or "air", and rejecting those would cost a real character. Nothing legitimate opens with
// "nobody".
var absencePrefix = map[string]bool{
	"none": true, "nobody": true, "no one": true, "noone": true, "nothing": true,
	"null": true, "nil": true, "unknown": true, "unnamed": true,
	"nadie": true, "ninguno": true, "ninguna": true, "nada": true, "desconocido": true,
}

// ProposedName turns a model's answer into a name a new character can be created under, or
// returns "" when the answer should not become a character at all.
//
// Pure and deliberately strict. This is the only thing standing between an agent's free-text
// output and a permanent row in the cast, and the failure it guards against is not a crash
// but a slow accumulation of garbage: a character called "the shadows", another called
// "none", a third called "the bandit's sword arm".
func ProposedName(answer string) string {
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return ""
	}

	// Punctuation beyond what a name uses means this was a phrase, not a name.
	for _, r := range answer {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), unicode.IsSpace(r):
		case r == '\'', r == '-', r == '.':
		default:
			return ""
		}
	}

	fields := strings.Fields(answer)
	if len(fields) > 0 && articles[strings.ToLower(fields[0])] {
		fields = fields[1:]
	}
	if len(fields) == 0 || len(fields) > 4 {
		// Four words is already "Torvin of the Iron Gate"; beyond that it is a description.
		return ""
	}

	name := strings.Join(fields, " ")
	if len([]rune(name)) > maxNameRunes || len([]rune(name)) < 2 {
		return ""
	}
	lower := strings.ToLower(strings.ReplaceAll(name, "/", " "))
	if notAName[lower] {
		return ""
	}
	// And an absence with a word after it. Measured: "Nobody Here" passed every check above —
	// it is two words, so the whole-phrase lookup missed it — and became a character called
	// Nobody Here who then answered the player. Only the unambiguous absences are checked this
	// way; "target" and "air" stay whole-phrase, because "Air Marshal Voss" is a person.
	for prefix := range absencePrefix {
		if strings.HasPrefix(lower, prefix+" ") {
			return ""
		}
	}
	// A name that is entirely digits is an id or a count, not a person.
	if strings.IndexFunc(name, unicode.IsLetter) < 0 {
		return ""
	}

	return titleCase(name)
}

// titleCase capitalises each word, so "the bandit" and "The Bandit" produce one character
// rather than two. Words already containing an inner capital are left alone, so "McRae" and
// "d'Arcy" survive.
func titleCase(name string) string {
	words := strings.Fields(name)
	for i, w := range words {
		runes := []rune(w)
		if hasInnerUpper(runes) {
			continue
		}
		runes[0] = unicode.ToUpper(runes[0])
		for j := 1; j < len(runes); j++ {
			runes[j] = unicode.ToLower(runes[j])
		}
		words[i] = string(runes)
	}
	return strings.Join(words, " ")
}

func hasInnerUpper(runes []rune) bool {
	for i := 1; i < len(runes); i++ {
		if unicode.IsUpper(runes[i]) {
			return true
		}
	}
	return false
}

// SameName reports whether two names refer to the same character, ignoring case, articles
// and surrounding space. Used to avoid creating a walk-on who is already in the cast.
func SameName(a, b string) bool {
	return strings.EqualFold(bareName(a), bareName(b))
}

// Mentions reports whether a passage of prose names someone.
//
// Bounded on both sides, because the naive substring test finds "Kes" inside "Kessler" and
// would put the wrong person in the room. The boundary is "not a letter or digit", so a name
// in dialogue, in possessive form or against punctuation still counts: `"Kes," he says` and
// `Kes's hand` both name Kes.
//
// Case-insensitive and article-insensitive, matching SameName, so an NPC recorded as "The
// Warden" is found in prose that says "the warden".
func Mentions(text, name string) bool {
	return NewHaystack(text).Mentions(name)
}

// Haystack is one passage of prose prepared to be searched repeatedly.
//
// Mentions is asked the same question about the same text once per candidate: presentAmong
// walks the transcript against the whole cast, MentionsPerson tries every part of a name, and
// placesNamedIn tries every place and then every word of every place. Each of those calls used
// to lowercase the passage and convert it to runes again, so the preparation cost was paid per
// CANDIDATE when it depends only on the text — on a scene of ordinary length against a small
// cast that is the same paragraph converted some hundreds of times.
//
// Hoisting it changes no answer. The comparison below is the same one, and the exported Mentions
// is now a one-line call into it, so a caller with a single question pays exactly what it paid
// before. TestHaystackAgreesWithMentions is the guard, at the seam.
//
// MEASURED (BenchmarkMentionsAcrossACast, one turn against a cast of seven): 14.3us and 16.0kB
// per sweep before, 6.3us and 2.5kB after — 2.3x the speed and a sixth of the garbage.
//
// BE HONEST ABOUT THE SCALE. presentAmong runs this over the transcript twice a turn, so even
// at View's 200-row window the whole saving is a couple of milliseconds against a turn that
// spends ten seconds in the model. This is not where the time went, and anyone reading this
// looking for the pause after the last token wants SettingsService.healthTTL instead. It is
// kept because it is strictly better, free, and guarded — not because it was the problem.
type Haystack struct {
	hay []rune
}

// NewHaystack prepares text for one or more Mentions questions.
func NewHaystack(text string) Haystack {
	return Haystack{hay: []rune(strings.ToLower(text))}
}

// Mentions reports whether this passage names someone, on the boundary rule Mentions documents.
func (h Haystack) Mentions(name string) bool {
	bare := strings.ToLower(bareName(name))
	if bare == "" {
		return false
	}
	needle := []rune(bare)
	for i := 0; i+len(needle) <= len(h.hay); i++ {
		// Compared rune by rune rather than by slicing out a string. The old form allocated
		// a fresh string at EVERY character position of the passage, which is a per-position
		// allocation for a comparison that fails at the first rune nearly every time.
		if !equalRunes(h.hay[i:i+len(needle)], needle) {
			continue
		}
		if i > 0 && isNameRune(h.hay[i-1]) {
			continue
		}
		if end := i + len(needle); end < len(h.hay) && isNameRune(h.hay[end]) {
			continue
		}
		return true
	}
	return false
}

// MentionsPerson is Haystack's form of the package-level function of the same name.
func (h Haystack) MentionsPerson(name string) bool {
	if h.Mentions(name) {
		return true
	}
	parts := strings.Fields(bareName(name))
	if len(parts) < 2 {
		return false // a one-word name has already been tried whole
	}
	for _, part := range parts {
		if len([]rune(part)) >= MinNameWord && h.Mentions(part) {
			return true
		}
	}
	return false
}

func equalRunes(a, b []rune) bool {
	for i, r := range b {
		if a[i] != r {
			return false
		}
	}
	return true
}

func isNameRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func bareName(s string) string {
	fields := strings.Fields(strings.TrimSpace(s))
	if len(fields) > 0 && articles[strings.ToLower(fields[0])] {
		fields = fields[1:]
	}
	return strings.Join(fields, " ")
}

// MinNameWord is the shortest part of a name that may stand in for the whole of it.
//
// Four runes, against MinPlaceWord's five, and the difference is what the two are made of. A
// place is named out of ordinary English — keep, gate, hall, road, well — so a short word there
// is a word before it is a place. A given name is a proper noun that is rarely anything else,
// and four is where the names people actually use begin: Sera, Bram, Kess, Rhys. Three would
// admit Tam and Bel and, worse, any three-letter word a cast member happens to be called.
//
// The cost of getting this wrong is not symmetric, which is why it errs short. A false positive
// costs one generation and a line from somebody who was not really being addressed; a false
// negative costs the whole feature on that beat, silently, which is the state this was written
// to fix.
const MinNameWord = 4

// MentionsPerson reports whether prose names somebody, allowing any substantial part of their
// name to stand in for the whole of it.
//
// Mentions alone is not enough for a PERSON, and the reason is the same one that made the
// wayfinder's scan loose: prose does not use full names. A character stored as "Sera Vane" is
// called Sera by everyone who talks to her, so a whole-name test finds her in the roster and
// never in the dialogue — and a rule keyed on being named would then fire for one-word names
// and for nobody else, which is a rule that looks like it works.
//
// Every part is tried rather than only the first, because people are called by their surname as
// often as by their given name — "Vane" is what somebody who dislikes her would say — and
// deciding which half of a name is the familiar one is not something this code can know.
// Articles are stripped first, so "The Warden" offers "Warden" and never "The".
func MentionsPerson(prose, name string) bool {
	return NewHaystack(prose).MentionsPerson(name)
}
