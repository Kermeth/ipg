package agents

import (
	"strings"
	"unicode"
)

// Validators for the things a proposal can become.
//
// ProposedName cannot be reused for any of them, and the reason is worth stating once: it
// exists to REFUSE DESCRIPTIONS. That is right for a character — "the bandit's sword arm" must
// never become someone in the cast — and wrong for everything here. An item IS a description:
// "a rusted iron key" is exactly the right name for it, and stripping the article would leave
// "rusted iron key", which nobody says. A place keeps its article too, because "The Drowned
// Crow" is what the sign outside says. And an objective is a phrase with a verb in it.
//
// So each kind gets its own, in the same spirit: pure, strict, unit-tested, and the only thing
// standing between an agent's free text and a permanent row. What they share is what the
// failure actually looks like — not a crash, but a slow accumulation of garbage: a place called
// "none", an item called "the item", an objective called "Objective 1".

// Length bounds per kind. A model that has started writing a sentence instead of a name runs
// past these almost at once, which makes length the cheapest first filter on output that was
// never a name.
const (
	maxPlaceRunes     = 48
	maxItemRunes      = 48
	maxObjectiveRunes = 72
	maxFactionRunes   = 48
	maxCampaignRunes  = 64
)

// placeholder rejects answers that are grammatically fine and semantically empty.
//
// Separate from notAName, which is about people: "the room" is a perfectly good thing for a
// model to say and a useless thing to write down as a place, whereas "Air" had to stay
// allowed for characters because Air Marshal Voss is a person.
var placeholder = map[string]bool{
	"none": true, "nothing": true, "null": true, "nil": true, "n a": true, "na": true,
	"unknown": true, "unnamed": true, "empty": true, "undefined": true, "tbd": true,
	"item": true, "items": true, "object": true, "thing": true, "stuff": true,
	"place": true, "location": true, "area": true, "room": true, "here": true, "somewhere": true,
	"objective": true, "goal": true, "quest": true, "task": true, "todo": true,
	"campaign": true, "untitled": true, "adventure": true, "story": true, "game": true,
	"campana": true, "aventura": true, "historia": true, "juego": true,
	"nada": true, "ninguno": true, "ninguna": true, "desconocido": true,
	"objeto": true, "cosa": true, "lugar": true, "sitio": true, "aqui": true,
	"objetivo": true, "meta": true, "tarea": true,
}

// ProposedPlaceName turns an answer into a name a place can be created under, or "".
//
// The article STAYS, unlike a character's: a tavern called the Drowned Crow is "The Drowned
// Crow", and two proposals a scene apart naming it with and without the article are caught by
// slug comparison at the call site rather than by mangling the name here.
func ProposedPlaceName(raw string) string {
	words, ok := nameWords(raw, maxPlaceRunes, 6)
	if !ok {
		return ""
	}
	return titleCase(strings.Join(words, " "))
}

// ProposedCampaignName turns an answer into a title a campaign can be created under, or "".
//
// Casing is LEFT ALONE beyond the first letter, which is the one thing it does not share with a
// place. A place is title-cased because English place names are, and a campaign's title is not
// reliably English: "Las cenizas del camino" run through titleCase comes out "Las Cenizas Del
// Camino", which is a headline in a language that does not write headlines that way. The model
// already writes "The Hollow Crown" with the capitals it wants, so the safe move is to keep
// what it wrote.
//
// Longer than a place, because a title is allowed to be a phrase — "Ashes of the Levy Road" is
// four words and forty characters before it has said anything unusual.
func ProposedCampaignName(raw string) string {
	words, ok := nameWords(raw, maxCampaignRunes, 6)
	if !ok {
		return ""
	}
	title := strings.Join(words, " ")
	runes := []rune(title)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

// ProposedFactionName turns an answer into a name a faction can be created under, or "".
//
// Shaped like a place's rather than a person's, and for the same reason: an organisation keeps
// its article and its title case. "The Ashen Circle" read as "Ashen Circle" is a different
// organisation on every screen it appears on.
//
// A separate function rather than a call to ProposedPlaceName even though the rules currently
// coincide, following the note at the top of this file: these validators share what they
// REFUSE and nothing else, and collapsing two of them means the next time one needs to change
// the other changes with it silently.
func ProposedFactionName(raw string) string {
	words, ok := nameWords(raw, maxFactionRunes, 6)
	if !ok {
		return ""
	}
	return titleCase(strings.Join(words, " "))
}

// ProposedItemName turns an answer into a name an item can be created under, or "".
//
// Casing is left exactly as written, which is the one place this differs from the other two.
// An item's name is a noun phrase and the model's own casing carries the distinction that
// matters: "a rusted iron key" is a thing, "the Ledger of the Copper Kettle" is a specific
// thing, and title-casing the first would make it read as the second.
func ProposedItemName(raw string) string {
	words, ok := nameWords(raw, maxItemRunes, 6)
	if !ok {
		return ""
	}
	return strings.Join(words, " ")
}

// ProposedObjectiveTitle turns an answer into an objective's title, or "".
//
// Allowed to be longer and wordier than the other two, because it is a phrase rather than a
// name — "Recover the harbour ledger before the audit" is the whole point of the field, and
// six words would cut it in half. Only the first letter is touched: title-casing a sentence
// produces a headline, which is not what this is.
func ProposedObjectiveTitle(raw string) string {
	words, ok := nameWords(raw, maxObjectiveRunes, 10)
	if !ok {
		return ""
	}
	title := strings.Join(words, " ")
	runes := []rune(title)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

// nameWords is the shared gate: what all three refuse, and nothing about what any one accepts.
func nameWords(raw string, maxRunes, maxWords int) ([]string, bool) {
	// One trailing full stop is the model finishing a sentence it was not asked for, and is
	// worth forgiving rather than rejecting. Anything more punctuation-heavy than that was a
	// phrase, a list or an explanation.
	answer := strings.TrimSpace(raw)
	answer = strings.TrimRight(answer, ".")
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return nil, false
	}

	for _, r := range answer {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), unicode.IsSpace(r):
		case r == '\'', r == '’', r == '-', r == '.', r == '&':
		default:
			// Commas, colons, quotes, brackets and slashes all mean the same thing here: the
			// model wrote around the answer instead of writing it.
			return nil, false
		}
	}

	words := strings.Fields(answer)
	if len(words) == 0 || len(words) > maxWords {
		return nil, false
	}
	joined := strings.Join(words, " ")
	if n := len([]rune(joined)); n > maxRunes || n < 2 {
		return nil, false
	}
	// Nothing worth writing down is made only of digits: that is an id, a count or a heading
	// the model numbered for itself.
	if strings.IndexFunc(joined, unicode.IsLetter) < 0 {
		return nil, false
	}

	// Placeholders, with and without a leading article — a model that has nothing to say
	// reaches for "the item" as readily as for "item".
	lower := strings.ToLower(joined)
	if placeholder[lower] {
		return nil, false
	}
	if len(words) > 1 && articles[strings.ToLower(words[0])] {
		if placeholder[strings.ToLower(strings.Join(words[1:], " "))] {
			return nil, false
		}
	}
	return words, true
}
