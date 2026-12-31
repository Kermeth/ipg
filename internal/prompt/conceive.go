package prompt

import (
	"encoding/json"
	"strings"
	"unicode"

	"ipg/internal/llm"
)

// ConceiveInput asks for a new character, invented from the user's idea to fit the world.
type ConceiveInput struct {
	WorldName        string
	WorldDescription string
	WorldRules       string `json:",omitempty"`
	PlayerName       string
	// Idea is the user's own words for who they want ("a retired knight who runs a bakery").
	Idea string
	// Name is a name the user (or a spark) wishes them to have; may be empty.
	Name string
	// Traits are rolled ingredients in plain words ("wants: to be forgiven").
	Traits []string
	// Place is the map place they belong to, if one was chosen.
	Place string
	// BondTo is a cast name or "{{user}}" they have a tie with, and Bond what it is, if chosen.
	BondTo string
	Bond   string
	// Cast is everyone already in the world (the player not included), so a bond can name them
	// and a new name never repeats theirs.
	Cast []OpeningChar
	// Lore is the world info activated by the idea, already rendered.
	Lore string
	// Existing is the card of a character who already exists, to flesh out rather than
	// invent: everything it says is kept. Name is then their name. Idea, if any, is how the
	// user wants them taken further.
	Existing *ExistingCard `json:",omitempty"`
	// Shape adds the answer's exact shape to the prompt, for servers that do not enforce the
	// grammar (anything but KoboldCpp; see TrackerInput.Shape).
	Shape bool `json:",omitempty"`
}

// ExistingCard is what a character's card says now.
type ExistingCard struct {
	Description string
	Personality string
	Core        string
	Examples    string
	// Bonds are their bonds as "with: bond" lines, so the new ones do not repeat them.
	Bonds []string
	// Player says this is {{user}}, the user's own character: described, never decided for.
	// Their card is the description alone, so the personality is folded into it and no core
	// or example lines are kept.
	Player bool `json:",omitempty"`
}

// Conception is the model's new character: a name and the same fields an import tidy fills,
// with no lore (inventing somebody never writes new world facts).
type Conception struct {
	Name string `json:"name"`
	Tidy
}

// ConceiveTask opens the system prompt, so the call is recognisable (the test model routes
// on it).
const ConceiveTask = "You invent characters for a roleplay set in the world described below."

// ConceiveMaxTokens bounds the answer: a full card with a past, not a story.
const ConceiveMaxTokens = 2000

const conceiveGrammar = `root ::= "{" ws "\"name\":" ws str "," ws "\"description\":" ws str "," ws "\"personality\":" ws str "," ws "\"core\":" ws str "," ws "\"strengths\":" ws list "," ws "\"weaknesses\":" ws list "," ws "\"examples\":" ws list "," ws "\"outfit\":" ws str "," ws "\"inventory\":" ws list "," ws "\"backstory\":" ws "[" ws (past ("," ws past)*)? ws "]" "," ws "\"bonds\":" ws "[" ws (bond ("," ws bond)*)? ws "]" ws "}"
bond ::= "{" ws "\"with\":" ws str "," ws "\"bond\":" ws str "," ws "\"closeness\":" ws "-"? [0-5] ws "}"
past ::= "{" ws "\"text\":" ws str "," ws "\"importance\":" ws [0-9] [0-9]? ws "}"
list ::= "[" ws (str ("," ws str)*)? ws "]"
str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""
ws ::= [ \t\n]*`

// BuildConceive assembles the call that invents a character from an idea.
func BuildConceive(in ConceiveInput) ([]llm.Message, string) {
	system := ConceiveTask + " From the user's idea, write one new person who belongs in this world: " +
		"use the world's own places, peoples, factions and customs where they fit, and fill in what " +
		"the idea leaves open so they are specific and playable, with wants that pull them into " +
		"trouble. Answer with JSON only, with these keys:\n" +
		"- name: a proper name that suits the world and is nobody else's in the cast.\n" +
		"- description: who they are, in third person, as short labelled paragraphs, each on its own line: " +
		"\"Who:\" (age, people, role, situation and standing in the world, history in brief), \"Look:\" " +
		"(lasting features: face, body, marks; not clothes they could change), \"Tells:\" (habits, quirks, " +
		"how their body betrays them), \"Wants:\" (goals and fears). Concrete details, no filler.\n" +
		"- personality: how they think, feel and react, in two to five sentences.\n" +
		"- core: one line saying who they are: their role, two or three defining traits and how they talk " +
		"(\"the barkeep of the Gilded Eel; chatty, nosy, pious; talks in gossip and proverbs\").\n" +
		"- strengths and weaknesses: up to four short tags each (one to three words) that would matter " +
		"when they attempt something risky (\"swordplay\", \"keen eyes\", \"lies badly\", \"afraid of heights\").\n" +
		exampleRule + "\n" +
		"- outfit: what they are wearing now, in one line.\n" +
		"- inventory: things they carry now, money included, one short item each.\n" +
		"- backstory: three to six episodes of their past that shaped them, each as one or two sentences " +
		"in third person past tense, with importance from 1 (trivia) to 10 (defines them).\n" +
		"- bonds: up to three ties from before the story: with someone of the cast listed, or with a person " +
		"of their own past (give them a name); with {{user}} only when the idea asks for it, since " +
		"{{user}} is usually a stranger to them. with: the other's name, or {{user}}; bond: " +
		"one sentence saying who the other is to them and the history they share; closeness: -5 (bitter " +
		"enemies) to 5 (inseparable).\n" +
		"Never name characters from other works. Write their name rather than {{char}}; "
	if in.Existing != nil && in.Existing.Player {
		system += "this person is " + in.PlayerName + ", the user's own character, whom the user plays: describe " +
			"who they are and what shaped them, never what they decide, say or feel now. Write their name, not {{user}}. " +
			"Their bonds are with other people, never with themselves."
	} else {
		system += in.PlayerName + " is the user's own character, written {{user}}, and is not to be described."
	}
	if in.Existing != nil {
		system += "\nThis person already exists and their card is thin. Flesh it out: keep their name and every " +
			"fact the card gives (never contradict it, never swap their role or nature), keep the voice of its " +
			"example lines, and fill in what it leaves open. Every fact of the old card must be written again in " +
			"the new description or personality, even small ones (a pet, a scar, a habit): the examples and the " +
			"past add to the description, they never replace it. Bonds they already have are listed; add only new ones."
	}
	var u strings.Builder
	u.WriteString(worldPreamble(in.WorldName, in.WorldDescription, in.WorldRules, in.Lore))
	if len(in.Cast) > 0 {
		u.WriteString("Already in the cast:\n")
		for _, c := range in.Cast {
			u.WriteString("- " + c.Name)
			if c.Core != "" {
				u.WriteString(": " + c.Core)
			}
			if c.Where != "" {
				u.WriteString(" (at " + c.Where + ")")
			}
			u.WriteString("\n")
		}
		u.WriteString("\n")
	}
	idea := strings.TrimSpace(in.Idea)
	if e := in.Existing; e != nil {
		u.WriteString("Their card as it stands:\n")
		for _, f := range []struct{ label, text string }{
			{"Core", e.Core}, {"Description", e.Description}, {"Personality", e.Personality}, {"Example lines", e.Examples},
		} {
			if t := strings.TrimSpace(f.text); t != "" {
				u.WriteString(f.label + ": " + t + "\n")
			}
		}
		if len(e.Bonds) > 0 {
			u.WriteString("Bonds they have: " + strings.Join(e.Bonds, "; ") + "\n")
		}
		u.WriteString("\n")
		if idea != "" {
			u.WriteString("Take them further this way: " + idea + "\n")
		}
	} else {
		if idea == "" {
			idea = "someone who would make the story more interesting"
		}
		u.WriteString("The idea: " + idea + "\n")
	}
	if n := strings.TrimSpace(in.Name); n != "" {
		u.WriteString("Their name: " + n + "\n")
	}
	if len(in.Traits) > 0 {
		u.WriteString("Work these in:\n")
		for _, t := range in.Traits {
			if t = strings.TrimSpace(t); t != "" {
				u.WriteString("- " + t + "\n")
			}
		}
	}
	if p := strings.TrimSpace(in.Place); p != "" {
		u.WriteString("They live or work at: " + p + "\n")
	}
	if w := strings.TrimSpace(in.BondTo); w != "" {
		if BondIsPlayer(w) {
			w = "{{user}}"
		}
		line := "They have a tie with " + w
		if b := strings.TrimSpace(in.Bond); b != "" {
			line += ": " + b
		}
		u.WriteString(line + " (one of the bonds)\n")
	}
	lang := conceiveLanguage(in)
	system += "\n" + cardLanguageRule(lang, "in the language of the idea and the world")
	u.WriteString(strings.TrimSpace(cardLanguageReminder(lang)))
	if in.Shape {
		system += "\n" + cardShapeRule(`"name": "...", `, false)
	}
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: u.String()},
	}, conceiveGrammar
}

// MaxConceiveBonds caps the bonds a new character keeps.
const MaxConceiveBonds = 3

// ParseConceive reads the answer as untrusted text, cleaned as a tidy is. A name that is
// already someone's in the cast (or the player's) is dropped, leaving the user to name them;
// the wished name wins over the model's when it is free. Lore the model added anyway is
// discarded.
func ParseConceive(answer string, in ConceiveInput) (Conception, error) {
	t, err := ParseTidy(answer)
	if err != nil {
		return Conception{}, err
	}
	t.Lore = nil
	var head struct {
		Name string `json:"name"`
	}
	decodeObject(answer, &head)
	taken := func(n string) bool {
		if SameName(n, in.PlayerName) {
			return true
		}
		for _, c := range in.Cast {
			if SameName(n, c.Name) {
				return true
			}
		}
		return false
	}
	name := CardName(strings.Trim(strings.Join(strings.Fields(head.Name), " "), `"`))
	if r := []rune(name); len(r) > 60 {
		name = string(r[:60])
	}
	if wish := CardName(strings.TrimSpace(in.Name)); wish != "" && !taken(wish) {
		name = wish
	}
	if taken(name) {
		name = ""
	}
	if in.Existing != nil {
		// Fleshing out never renames anyone (the player's name is "taken" by themselves).
		name = strings.TrimSpace(in.Name)
	}
	var bonds []TidyBond
	for _, b := range t.Bonds {
		if len(bonds) == MaxConceiveBonds || (name != "" && SameName(b.With, name)) {
			continue
		}
		bonds = append(bonds, b)
	}
	t.Bonds = bonds
	if e := in.Existing; e != nil && e.Player {
		// The player's card is the description alone: how they are goes in it, and nothing
		// is written in their voice. A bond with themselves is dropped.
		if p := strings.TrimSpace(t.Personality); p != "" {
			t.Description = strings.TrimSpace(t.Description + "\nPersonality: " + p)
		}
		t.Personality, t.Core, t.Examples = "", "", nil
		var keep []TidyBond
		for _, b := range t.Bonds {
			if !BondIsPlayer(b.With) && !SameName(b.With, name) && !SameName(b.With, in.PlayerName) {
				keep = append(keep, b)
			}
		}
		t.Bonds = keep
	}
	if e := in.Existing; e != nil {
		// A small model moves a thin card's facts into the examples or the past (the parrot
		// becomes a bond) and the description, which every prompt reads, loses them. What the
		// new card does not say again is carried over word for word.
		if lost := LostFacts(e.Description+"\n"+e.Personality, t.Description+"\n"+t.Personality+"\n"+t.Core, name); len(lost) > 0 {
			t.Description = strings.TrimSpace(t.Description + "\n\nAlso: " + strings.Join(lost, " "))
		}
	}
	return Conception{Name: name, Tidy: t}, nil
}

// decodeObject finds the JSON object in an answer and decodes what it can of it, repairing a
// truncated one, as ParseTidy does. It reports whether anything decoded.
func decodeObject(answer string, v any) bool {
	s := strings.TrimSpace(answer)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	i := strings.Index(s, "{")
	if i < 0 {
		return false
	}
	s = escapeRawControls(s[i:])
	if json.Unmarshal([]byte(s), v) == nil {
		return true
	}
	if j := strings.LastIndex(s, "}"); j >= 0 && json.Unmarshal([]byte(s[:j+1]), v) == nil {
		return true
	}
	return json.Unmarshal([]byte(llm.CloseJSON(s)), v) == nil
}

// factStopwords are words too common to mark a fact.
var factStopwords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`that with have this will your from they them their there then than what when where
		which while about would could should been were very much some just like only also into over such more most
		other being does doing made make makes always never often sometimes everyone someone something
		quite rather really still each every both este esta para pero como cuando donde tiene sobre entre todo`) {
		factStopwords[w] = true
	}
}

// LostFacts returns the sentences of old that the new text no longer covers: a sentence with
// a word of four letters or more (not the name, not a common word) that appears nowhere in
// the new text, matched loosely on a stem so "sailor" covers "sailing".
func LostFacts(old, now, name string) []string {
	have := strings.ToLower(now)
	skip := map[string]bool{}
	for _, w := range strings.Fields(strings.ToLower(name)) {
		skip[w] = true
	}
	var lost []string
	for _, sent := range sentences(old) {
		for _, w := range strings.FieldsFunc(strings.ToLower(sent), func(r rune) bool { return !unicode.IsLetter(r) }) {
			if len([]rune(w)) < 4 || factStopwords[w] || skip[w] {
				continue
			}
			// A loose stem: "sailor" covers "sailing", "parrots" covers "parrot".
			r := []rune(w)
			stem := string(r[:min(max(4, len(r)-2), 6)])
			if !strings.Contains(have, stem) {
				lost = append(lost, sent)
				break
			}
		}
	}
	return lost
}

// sentences splits prose into trimmed sentences, at ., ! or ? followed by space or the end,
// and at line breaks.
func sentences(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		start := 0
		r := []rune(line)
		for i, c := range r {
			if (c == '.' || c == '!' || c == '?') && (i+1 == len(r) || unicode.IsSpace(r[i+1])) {
				if t := strings.TrimSpace(string(r[start : i+1])); t != "" {
					out = append(out, t)
				}
				start = i + 1
			}
		}
		if t := strings.TrimSpace(string(r[start:])); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// worldPreamble opens a request to make something that fits the world: what the world is, its
// rules, and the lore called up.
func worldPreamble(name, description, rules, lore string) string {
	var u strings.Builder
	world := strings.TrimSpace(name)
	if d := strings.TrimSpace(description); d != "" {
		world += ": " + d
	}
	if world != "" {
		u.WriteString("World: " + world + "\n\n")
	}
	if r := rulesFacts(rules); r != "" {
		u.WriteString(r + "\n")
	}
	if l := strings.TrimSpace(lore); l != "" {
		u.WriteString("What the world's lore says that may matter:\n" + l + "\n\n")
	}
	return u.String()
}
