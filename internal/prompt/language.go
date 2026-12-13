package prompt

import (
	"strings"
	"unicode"
)

// The background calls (tracker, extraction, summaries, arcs, meanwhile) are written in
// English, and a small model answers them in English whatever the story's language unless it
// is told plainly which one: "the language the new lines are written in" held for some
// windows and not others. So Go reads the language off the text it sends, by counting function
// words of the app's two languages, and names it. Text too short or too mixed to tell gets the
// general wording.

var (
	spanishWords = wordSet(`el la los las un una unos unas de del que y en con por para se su sus al
		es está no lo le les me te mi tu pero como más muy ya también porque cuando donde hacia sobre entre`)
	englishWords = wordSet(`the and of to in with is are was were her his their she he they it that
		this for on at but not you your from into by as be been have has had`)
)

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// StoryLanguage names the language of the texts, "Spanish" or "English", when one plainly
// outweighs the other, else "".
func StoryLanguage(texts ...string) string {
	es, en := 0, 0
	for _, t := range texts {
		for _, w := range strings.FieldsFunc(strings.ToLower(t), func(r rune) bool { return !unicode.IsLetter(r) }) {
			if spanishWords[w] {
				es++
			}
			if englishWords[w] {
				en++
			}
		}
	}
	switch {
	case es >= 6 && es >= 2*en:
		return "Spanish"
	case en >= 6 && en >= 2*es:
		return "English"
	}
	return ""
}

// inLanguage is how a rule says which language to write in: the named one, else the general
// fallback ("in the language the new lines are written in").
func inLanguage(lang, fallback string) string {
	if lang == "" {
		return fallback
	}
	return "in " + lang
}

// languageReminder closes the request with the language again, where a small model looks
// last; nothing when the language is unknown or English, which the model writes anyway.
func languageReminder(lang string) string {
	if lang == "" || lang == "English" {
		return ""
	}
	return " Write every text value in " + lang + "."
}

func lineTexts(lines []Line) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = l.Content
	}
	return out
}

// cardLanguageRule is the language rule of the calls that write a character card (tidy,
// conceive): the text in the story's language, the paragraph labels in English, since Go finds
// the "Look:" paragraph by its label.
func cardLanguageRule(lang, fallback string) string {
	return "Write every text value " + inLanguage(lang, fallback) + ", but keep the paragraph labels " +
		"(Who:, Look:, Tells:, Wants:, Intimacy:) in English exactly as given; names stay exactly as written."
}

// cardLanguageReminder is languageReminder for a card, with the labels' exception.
func cardLanguageReminder(lang string) string {
	if r := languageReminder(lang); r != "" {
		return strings.TrimSuffix(r, ".") + ", keeping the labels Who:, Look:, Tells:, Wants: in English."
	}
	return ""
}

// sceneLanguage reads the language of what the scene calls send: the end of the scene, the
// story so far, the wish, the cast's notes and the briefs' facts.
func sceneLanguage(in SceneCardsInput, bs []SceneHook) string {
	texts := append(append([]string{in.Hint}, in.Recent...), in.StorySoFar...)
	texts = append(texts, in.Threads...)
	for _, c := range in.Cast {
		texts = append(texts, c.Core, c.Note)
	}
	for _, b := range bs {
		texts = append(texts, b.Facts...)
	}
	return StoryLanguage(texts...)
}

// conceiveLanguage reads the language of the idea, the world, its lore and any card being
// fleshed out.
func conceiveLanguage(in ConceiveInput) string {
	// Not the rolled traits: Go writes them in English whatever the story's language.
	texts := []string{in.Idea, in.WorldDescription, in.Lore, in.Bond}
	for _, c := range in.Cast {
		texts = append(texts, c.Core)
	}
	if e := in.Existing; e != nil {
		texts = append(texts, e.Core, e.Description, e.Personality, e.Examples)
	}
	return StoryLanguage(texts...)
}

// playerLanguageLines is how many of the player's latest lines say, first, which language the
// story is played in.
const playerLanguageLines = 4

// replyLanguage is the language a story generation is written in. The player's own latest
// lines decide first, since they are what the user writes now; too few or too mixed to tell,
// the world, the place, the cards and the history decide together. The model's replies alone
// never decide, since they are what drifts: an English preset pulls a small model into English
// whatever the cards say. The narrator's built-in description is English and is left out.
func (in Input) replyLanguage() string {
	var mine []string
	for i := len(in.History) - 1; i >= 0 && len(mine) < playerLanguageLines; i-- {
		if in.History[i].Role == LinePlayer {
			mine = append(mine, in.History[i].Content)
		}
	}
	if lang := StoryLanguage(mine...); lang != "" {
		return lang
	}
	texts := []string{in.WorldDescription, in.LocationDescription, in.Player.Description}
	cards := in.Present
	if !in.Narrating {
		cards = append([]Character{in.Speaker}, cards...)
	}
	for _, c := range cards {
		texts = append(texts, c.Core, c.Description, c.Personality)
	}
	return StoryLanguage(append(texts, lineTexts(in.History)...)...)
}

// languageRule ends a story generation in a language other than English with that language,
// where a small model looks last; nothing for English, which the model writes anyway.
func (in Input) languageRule() string {
	if lang := in.replyLanguage(); lang != "" && lang != "English" {
		return "[Write in " + lang + ", the language of this story.]"
	}
	return ""
}
