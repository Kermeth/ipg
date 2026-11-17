package prompt

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"ipg/internal/llm"
)

// TidyInput is an imported card to reorganise into the app's fields.
type TidyInput struct {
	WorldName        string
	WorldDescription string
	Name             string
	Description      string
	Personality      string
	Scenario         string
	// Focus, when set, is the one character to draw out of a card that describes several:
	// Others are the rest, who get cards of their own. NoLore skips the world lore, which
	// another member's tidy already took.
	Focus  string
	Others []string
	NoLore bool
	// Shape adds the answer's exact shape to the prompt, for servers that do not enforce the
	// grammar (anything but KoboldCpp; see TrackerInput.Shape).
	Shape bool
}

// cardShapeRule spells out the keys the tidy and conceive grammars enforce, for servers that
// do not enforce them. Told "- strengths and weaknesses: ...", Gemma 4 made one key of it.
func cardShapeRule(lead string, lore bool) string {
	s := "Answer with one JSON object of exactly this shape, the same keys in the same order (the values here are only placeholders):\n{" + lead +
		`"description": "...", "personality": "...", "core": "...", "strengths": ["..."], "weaknesses": ["..."], "examples": ["..."], ` +
		`"outfit": "...", "inventory": ["..."], "backstory": [{"text": "...", "importance": 5}], `
	if lore {
		s += `"lore": [{"title": "...", "keys": ["..."], "content": "..."}], `
	}
	return s + `"bonds": [{"with": "...", "bond": "...", "closeness": 0}]}` + "\n" +
		"- strengths and weaknesses are two separate lists. importance and closeness are plain whole numbers."
}

// Tidy is the model's reorganisation of a card. Nothing in it is trusted: ParseTidy cleans it.
type Tidy struct {
	Description string   `json:"description"`
	Personality string   `json:"personality"`
	Core        string   `json:"core"`
	Strengths   []string `json:"strengths"`
	Weaknesses  []string `json:"weaknesses"`
	Examples    []string `json:"examples"`
	Outfit      string   `json:"outfit"`
	Inventory   []string `json:"inventory"`
	Backstory   []Past   `json:"backstory"`
	// Lore is what the card says about the world rather than the character: it becomes
	// entries in a lorebook of its own.
	Lore []LoreNote `json:"lore"`
	// Bonds are who they are to the player or to other named people before the story.
	Bonds []TidyBond `json:"bonds"`
}

// TidyBond is one relationship a card sets up. With is a name or "{{user}}".
type TidyBond struct {
	With      string `json:"with"`
	Bond      string `json:"bond"`
	Closeness int    `json:"closeness"`
}

// LoreNote is one world-info entry a card brings.
type LoreNote struct {
	Title   string   `json:"title"`
	Keys    []string `json:"keys"`
	Content string   `json:"content"`
}

// Past is one episode of a character's life before the story, kept as a memory event.
type Past struct {
	Text       string `json:"text"`
	Importance int    `json:"importance"`
}

// importanceNote is the importance a model sometimes copies into an episode's text:
// "(Importance: 8)", or a bare "(7)" (a local model wrote that into every invented past).
var importanceNote = regexp.MustCompile(`(?i)\s*\(\s*(?:importance\s*:?\s*)?\d{1,2}\s*(?:/\s*10\s*)?\)\s*$`)

// UnmarshalJSON reads the {text, importance} the grammar enforces, or what a model without
// it writes: the text under another name (Gemma 4 on OpenRouter wrote "story", "event" and
// "episode"), importance as a string, or a bare string.
func (p *Past) UnmarshalJSON(b []byte) error {
	*p = Past{}
	var o map[string]json.RawMessage
	if json.Unmarshal(b, &o) != nil {
		var s string
		if json.Unmarshal(b, &s) == nil {
			p.Text = s
		}
		return nil
	}
	for _, k := range []string{"text", "story", "event", "episode", "description", "summary"} {
		var s looseText
		if raw, ok := o[k]; ok && json.Unmarshal(raw, &s) == nil && s != "" {
			p.Text = string(s)
			break
		}
	}
	var n looseInt
	if raw, ok := o["importance"]; ok && json.Unmarshal(raw, &n) == nil {
		p.Importance = int(n)
	}
	return nil
}

// Caps on what a tidy may bring. The description itself is not capped: a detailed character
// keeps its detail.
const (
	TidyMaxTokens   = 3000
	maxTidyTags     = 4
	maxTidyItems    = 12
	MaxTidyPast     = 8
	maxTidyExamples = 3
	MaxTidyLore     = 5
	MaxTidyBonds    = 4
	maxBondText     = 240
	maxLoreKeys     = 6
	maxLoreContent  = 1500
)

const tidyGrammar = `root ::= "{" ws "\"description\":" ws str "," ws "\"personality\":" ws str "," ws "\"core\":" ws str "," ws "\"strengths\":" ws list "," ws "\"weaknesses\":" ws list "," ws "\"examples\":" ws list "," ws "\"outfit\":" ws str "," ws "\"inventory\":" ws list "," ws "\"backstory\":" ws "[" ws (past ("," ws past)*)? ws "]" "," ws "\"lore\":" ws "[" ws (note ("," ws note)*)? ws "]" "," ws "\"bonds\":" ws "[" ws (bond ("," ws bond)*)? ws "]" ws "}"
bond ::= "{" ws "\"with\":" ws str "," ws "\"bond\":" ws str "," ws "\"closeness\":" ws "-"? [0-5] ws "}"
note ::= "{" ws "\"title\":" ws str "," ws "\"keys\":" ws list "," ws "\"content\":" ws str ws "}"
past ::= "{" ws "\"text\":" ws str "," ws "\"importance\":" ws [0-9] [0-9]? ws "}"
list ::= "[" ws (str ("," ws str)*)? ws "]"
str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""
ws ::= [ \t\n]*`

// exampleRule asks for example dialogue in the reply convention, with the character's own
// body language, so each character carries a way of acting as well as a way of talking.
const exampleRule = "- examples: two or three short moments of them, each showing a different side of them: " +
	"what they say in \"double quotes\", with a brief action in *asterisks* showing how they move, " +
	"look or carry themselves, in a way that is theirs and nobody else's (*She slaps the notice " +
	"down.* \"Quest complete!\" *A grin, a little too wide.*). No name in front."

// BuildTidy assembles the call that reorganises an imported card.
func BuildTidy(in TidyInput) ([]llm.Message, string) {
	system := "You reorganise roleplay character cards for an app that keeps some things outside the " +
		"description. Read the card and answer with JSON only, with these keys:\n" +
		"- description: who they are, in third person, as short labelled paragraphs, each on its own line: " +
		"\"Who:\" (age, people, role, situation and standing in the world, history in brief), \"Look:\" (lasting features: face, body, " +
		"marks; not clothes they could change), \"Tells:\" (habits, quirks, how their body or powers betray " +
		"them), \"Wants:\" (goals and fears), and, only if the card covers it, \"Intimacy:\" (their " +
		"preferences, as plainly as the card has them). Keep every detail that shapes how they are " +
		"played; do not shorten for its own sake. Leave out what goes in the other keys. Never name " +
		"characters from other works (\"X meets Y\" mash-ups): describe the traits meant instead.\n" +
		"- personality: how they think, feel and react, in two to five sentences.\n" +
		"- core: one line saying who they are: their role, two or three defining traits and how they talk " +
		"(\"the barkeep of the Gilded Eel; chatty, nosy, pious; talks in gossip and proverbs\").\n" +
		"- strengths and weaknesses: up to four short tags each (one to three words) that would matter " +
		"when they attempt something risky (\"swordplay\", \"keen eyes\", \"lies badly\", \"afraid of heights\").\n" +
		exampleRule + " Take their words from the card where it has them.\n" +
		"- outfit: what they are wearing now, in one line.\n" +
		"- inventory: things they carry now, money included, one short item each.\n" +
		"- backstory: up to eight episodes of their past that the card tells as stories, each as one " +
		"or two sentences in third person past tense, with importance from 1 (trivia) to 10 (defines them).\n" +
		"- lore: what the card (its scenario above all) says about the world rather than about them: " +
		"places, organisations, ranks, customs, magic, peoples, tone. Up to five entries, each with a " +
		"title, two to four keys (words that will come up in the story when the entry matters) and its " +
		"content in a few sentences. What concerns them goes in the description instead. An empty list " +
		"when the card says nothing about the world.\n" +
		"- bonds: relationships the card sets up from before the story, with {{user}} or with other named " +
		"people: family, lovers, old friends, rivals, master and servant. Up to four. with: the other's name, " +
		"or {{user}}; bond: one sentence saying who the other is to them, then the history they share " +
		"(\"her younger brother; she raised him after their parents died\", \"his mother; he hides his plans from her\"); " +
		"closeness: -5 (bitter enemies) to 5 (inseparable). Only ties that exist before the story begins: " +
		"a stranger, guest or customer they meet in the opening is no bond. An empty list when the card " +
		"sets up none; never invent one.\n" +
		"Use only what the card says. Write their name rather than {{char}}; keep {{user}} as it is."
	var u strings.Builder
	world := in.WorldName
	if d := strings.TrimSpace(in.WorldDescription); d != "" {
		world += ": " + d
	}
	if world != "" {
		u.WriteString("World: " + world + "\n\n")
	}
	if in.Focus != "" {
		system += "\nThis card describes several characters: " + strings.Join(append([]string{in.Focus}, in.Others...), ", ") +
			". Reorganise only " + in.Focus + "'s: every key is about " + in.Focus + " alone, and what is only " +
			"about the others is left out, since they get cards of their own. Bonds include what " + in.Focus +
			" is to each of them, as the card has it."
		if in.NoLore {
			system += " Answer lore with an empty list: the world lore is taken from this card once, elsewhere."
		}
	}
	lang := StoryLanguage(in.Description, in.Personality, in.Scenario)
	system += "\n" + cardLanguageRule(lang, "in the language the card is written in")
	if in.Shape {
		system += "\n" + cardShapeRule("", true)
	}
	if in.Focus != "" {
		u.WriteString("Character: " + in.Focus + " (from the card \"" + strings.TrimSpace(in.Name) + "\")\n\nDescription:\n" + strings.TrimSpace(in.Description) + "\n")
	} else {
		u.WriteString("Name: " + strings.TrimSpace(in.Name) + "\n\nDescription:\n" + strings.TrimSpace(in.Description) + "\n")
	}
	if p := strings.TrimSpace(in.Personality); p != "" {
		u.WriteString("\nPersonality:\n" + p + "\n")
	}
	if s := strings.TrimSpace(in.Scenario); s != "" {
		u.WriteString("\nScenario:\n" + s + "\n")
	}
	u.WriteString(strings.TrimSpace(cardLanguageReminder(lang)))
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: u.String()},
	}, tidyGrammar
}

// CardName drops the subtitle card sites put after a character's name ("Alise - Betrayed In
// The Dungeon", "Mira | The Witch"): a separator with spaces around it. A name that would come
// out empty is kept whole.
func CardName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	cut := len(name)
	for _, sep := range []string{" - ", " – ", " — ", " | ", " ~ "} {
		if i := strings.Index(name, sep); i >= 0 && i < cut {
			cut = i
		}
	}
	if n := strings.TrimSpace(name[:cut]); n != "" {
		return n
	}
	return name
}

// ErrNoTidy means the answer held no usable description.
var ErrNoTidy = errors.New("no usable card in the answer")

// ParseTidy reads the model's answer as untrusted text: it finds the JSON object, repairs a
// truncated one, trims and caps every list, and requires a description.
func ParseTidy(answer string) (Tidy, error) {
	var t Tidy
	if !decodeObject(answer, &t) {
		return Tidy{}, ErrNoTidy
	}
	// Told "- strengths and weaknesses: ..." with no grammar to say otherwise, Gemma 4 wrote
	// one key of that name holding both lists. Take them from any object that holds them.
	if len(t.Strengths) == 0 && len(t.Weaknesses) == 0 {
		var top map[string]json.RawMessage
		if decodeObject(answer, &top) {
			for _, v := range top {
				var both struct {
					Strengths  looseStrings `json:"strengths"`
					Weaknesses looseStrings `json:"weaknesses"`
				}
				if json.Unmarshal(v, &both) == nil && (len(both.Strengths) > 0 || len(both.Weaknesses) > 0) {
					t.Strengths, t.Weaknesses = both.Strengths, both.Weaknesses
					break
				}
			}
		}
	}
	t.Description = tidyParagraphs(t.Description)
	t.Personality = strings.TrimSpace(t.Personality)
	t.Core = strings.Join(strings.Fields(t.Core), " ")
	t.Outfit = strings.Join(strings.Fields(t.Outfit), " ")
	t.Strengths = tidyList(t.Strengths, maxTidyTags, 40, `"`)
	t.Weaknesses = tidyList(t.Weaknesses, maxTidyTags, 40, `"`)
	// Quotes are kept: an example is speech in quotes with actions between.
	t.Examples = tidyList(t.Examples, maxTidyExamples, 600, "")
	t.Inventory = tidyList(t.Inventory, maxTidyItems, 80, `"`)
	var past []Past
	for _, p := range t.Backstory {
		p.Text = strings.TrimSpace(importanceNote.ReplaceAllString(strings.Join(strings.Fields(p.Text), " "), ""))
		if p.Text == "" || len(past) == MaxTidyPast {
			continue
		}
		if r := []rune(p.Text); len(r) > MaxEventText*2 {
			p.Text = string(r[:MaxEventText*2])
		}
		p.Importance = min(max(p.Importance, 1), 10)
		past = append(past, p)
	}
	t.Backstory = past
	var notes []LoreNote
	for _, n := range t.Lore {
		n.Title = strings.Join(strings.Fields(n.Title), " ")
		if r := []rune(n.Title); len(r) > 80 {
			n.Title = string(r[:80])
		}
		n.Content = tidyParagraphs(n.Content)
		if r := []rune(n.Content); len(r) > maxLoreContent {
			n.Content = string(r[:maxLoreContent])
		}
		if n.Title == "" || n.Content == "" || len(notes) == MaxTidyLore {
			continue
		}
		if n.Keys = tidyList(n.Keys, maxLoreKeys, 40, `"`); len(n.Keys) == 0 {
			n.Keys = []string{n.Title}
		}
		notes = append(notes, n)
	}
	t.Lore = notes
	var bonds []TidyBond
	seen := map[string]bool{}
	for _, b := range t.Bonds {
		b.With = strings.Trim(strings.Join(strings.Fields(b.With), " "), `"`)
		b.Bond = strings.Join(strings.Fields(b.Bond), " ")
		if r := []rune(b.Bond); len(r) > maxBondText {
			b.Bond = string(r[:maxBondText])
		}
		b.Closeness = min(max(b.Closeness, -5), 5)
		k := strings.ToLower(b.With)
		if BondIsPlayer(b.With) {
			b.With, k = "{{user}}", "{{user}}"
		}
		if b.With == "" || b.Bond == "" || seen[k] || len(bonds) == MaxTidyBonds {
			continue
		}
		seen[k] = true
		bonds = append(bonds, b)
	}
	t.Bonds = bonds
	if t.Description == "" {
		return Tidy{}, ErrNoTidy
	}
	return t, nil
}

// escapeRawControls escapes newlines and tabs written raw inside JSON strings, which JSON
// forbids and models write anyway when no grammar holds them (a description in paragraphs).
func escapeRawControls(s string) string {
	var b strings.Builder
	in, esc := false, false
	for _, r := range s {
		switch {
		case esc:
			esc = false
		case in && r == '\\':
			esc = true
		case r == '"':
			in = !in
		case in && r == '\n':
			b.WriteString(`\n`)
			continue
		case in && r == '\r':
			continue
		case in && r == '\t':
			b.WriteString(`\t`)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// tidyParagraphs trims each line and collapses runs of blank lines to one.
func tidyParagraphs(s string) string {
	var out []string
	blank := false
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			blank = len(out) > 0
			continue
		}
		if blank {
			out = append(out, "")
			blank = false
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

// tidyList trims, unquotes, drops blanks and duplicates, and caps count and length.
func tidyList(in []string, most, runes int, cut string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, x := range in {
		x = strings.Trim(strings.Join(strings.Fields(x), " "), cut)
		if r := []rune(x); len(r) > runes {
			x = string(r[:runes])
		}
		k := strings.ToLower(x)
		if x == "" || seen[k] || len(out) == most {
			continue
		}
		seen[k] = true
		out = append(out, x)
	}
	return out
}
