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
	if notAName[strings.ToLower(strings.ReplaceAll(name, "/", " "))] {
		return ""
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

func bareName(s string) string {
	fields := strings.Fields(strings.TrimSpace(s))
	if len(fields) > 0 && articles[strings.ToLower(fields[0])] {
		fields = fields[1:]
	}
	return strings.Join(fields, " ")
}
