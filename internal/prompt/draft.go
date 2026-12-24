package prompt

import (
	"encoding/json"
	"errors"
	"strings"

	"ipg/internal/llm"
)

// DraftInput asks for a character card for somebody the story introduced without one.
type DraftInput struct {
	WorldName        string
	WorldDescription string
	WorldRules       string `json:",omitempty"`
	PlayerName       string
	// Who is the user's own words for the person: "the farmer", "the woman at the bar".
	Who string
	// Recent is the transcript up to and including the message they appeared in.
	Recent []Line
	// Known is what memory holds about them from earlier in the story, oldest first.
	Known []string
	// Role and Place, for somebody the story knows only by what they do: the model invents
	// their name, which may not be the role nor one of Taken (the cast and the player).
	Role  string
	Place string
	Taken []string
	// Initial is the letter Go rolled for the invented name's start: left to itself a model
	// names every innkeeper Bram.
	Initial string
}

// Draft is the model's proposal. Nothing is stored until the user saves it.
type Draft struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Personality string `json:"personality"`
	Core        string `json:"core"`
	// Examples are lines in their own voice; Example is the single line older answers gave.
	Examples []string `json:"examples"`
	Example  string   `json:"example,omitempty"`
}

// maxDraftExamples caps the example lines a draft keeps.
const maxDraftExamples = 3

// DraftMaxTokens bounds the answer: a card, not a story.
const DraftMaxTokens = 600

// draftRecent is how many lines of transcript the drafter sees.
const draftRecent = 12

// draftGrammar keeps the answer to the four fields on servers that honour GBNF. A grammar the
// server cannot parse is dropped silently, which is why ParseDraft does not rely on it.
const draftGrammar = `root ::= "{" ws "\"name\":" ws str "," ws "\"description\":" ws str "," ws "\"personality\":" ws str "," ws "\"core\":" ws str "," ws "\"examples\":" ws "[" ws str ("," ws str)* ws "]" ws "}"
str ::= "\"" ( [^"\\\n] | "\\" ["\\/bfnrt] )* "\""
ws ::= [ \t\n]*`

// BuildDraft assembles the drafting call.
func BuildDraft(in DraftInput) ([]llm.Message, string) {
	// The card is written in the story's language, as everything the model writes is.
	lang := StoryLanguage(lineTexts(in.Recent)...)
	lines := in.Recent
	if len(lines) > draftRecent {
		lines = lines[len(lines)-draftRecent:]
	}
	var t strings.Builder
	for _, l := range lines {
		name := l.Name
		if name == "" && l.Role == LineNarrator {
			name = NarratorName
		}
		t.WriteString(name)
		t.WriteString(": ")
		t.WriteString(strings.TrimSpace(l.Content))
		t.WriteString("\n\n")
	}
	system := "You write character cards for a roleplay. From the transcript, describe the person the " +
		"user names, using only what the story has shown about them and filling gaps so they fit the " +
		"world. Answer with JSON only, with these keys, every value " + inLanguage(lang, "in the language of the transcript") + ":\n" +
		"- name: their name if the story gave one, otherwise a fitting proper name for them.\n" +
		"- description: two to four sentences in third person: appearance, role, situation, what they want.\n" +
		"- personality: a short comma-separated list of traits.\n" +
		"- core: one line saying who they are: their role, two or three defining traits and how they talk " +
		"(\"the barkeep of the Gilded Eel; chatty, nosy, pious; talks in gossip and proverbs\").\n" +
		exampleRule
	world := in.WorldName
	if d := strings.TrimSpace(in.WorldDescription); d != "" {
		world += ": " + d
	}
	user := "World: " + world + "\n" + rulesFacts(in.WorldRules) + "\nTranscript:\n" + t.String()
	if len(in.Known) > 0 {
		user += "What the story has told of them before:\n- " + strings.Join(in.Known, "\n- ") + "\n\n"
	}
	if in.Role != "" {
		who := "the person the story calls \"" + RoleLabel(in.Role) + "\""
		if in.Place != "" && !strings.Contains(strings.ToLower(in.Role), strings.ToLower(in.Place)) {
			who += ", at " + in.Place
		}
		user += "Write the card for: " + who + "\n" +
			"The story has not named them yet: give them a fitting given name (and a family name if people in this world have them), " +
			"not their role"
		if len(in.Taken) > 0 {
			user += ", and none of these: " + strings.Join(in.Taken, ", ")
		}
		if in.Initial != "" {
			user += ". Their given name starts with the letter " + in.Initial
		}
		user += ". Their core starts with their role.\n"
	} else {
		user += "Write the card for: " + strings.TrimSpace(in.Who) + "\n"
	}
	user += "(" + in.PlayerName + " is the user's character; do not describe them.)" + languageReminder(lang)
	return []llm.Message{
		{Role: llm.RoleSystem, Content: system},
		{Role: llm.RoleUser, Content: user},
	}, draftGrammar
}

// ErrNoDraft means the answer held no usable card.
var ErrNoDraft = errors.New("no usable character in the answer")

// ParseDraft reads the model's answer as untrusted text: it finds the JSON object, repairs a
// truncated one, and requires at least a name and a description.
func ParseDraft(answer string) (Draft, error) {
	s := strings.TrimSpace(answer)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	if i := strings.Index(s, "{"); i >= 0 {
		s = s[i:]
	} else {
		return Draft{}, ErrNoDraft
	}
	var d Draft
	if err := json.Unmarshal([]byte(s), &d); err != nil {
		// Trailing prose after the object, or an object cut off by the token limit.
		if j := strings.LastIndex(s, "}"); j >= 0 && json.Unmarshal([]byte(s[:j+1]), &d) == nil {
			err = nil
		} else if json.Unmarshal([]byte(llm.CloseJSON(s)), &d) == nil {
			err = nil
		}
		if err != nil {
			return Draft{}, ErrNoDraft
		}
	}
	d.Name = strings.Trim(strings.TrimSpace(d.Name), `"*`)
	d.Description = strings.TrimSpace(d.Description)
	d.Personality = strings.TrimSpace(d.Personality)
	d.Core = strings.Join(strings.Fields(d.Core), " ")
	if d.Example != "" {
		d.Examples = append(d.Examples, d.Example)
		d.Example = ""
	}
	var ex []string
	for _, e := range d.Examples {
		// Quotes are kept: an example is speech in quotes with actions between.
		if e = strings.TrimSpace(e); e != "" && len(ex) < maxDraftExamples {
			ex = append(ex, e)
		}
	}
	d.Examples = ex
	if r := []rune(d.Name); len(r) > 60 {
		d.Name = string(r[:60])
	}
	if d.Name == "" || d.Description == "" {
		return Draft{}, ErrNoDraft
	}
	return d, nil
}

// ParseDraftFor is ParseDraft for a role-only person: a name that is their role, or one the
// cast or the player already has, is no name.
func ParseDraftFor(answer string, in DraftInput) (Draft, error) {
	d, err := ParseDraft(answer)
	if err != nil || in.Role == "" {
		return d, err
	}
	n := stripArticle(d.Name)
	if strings.EqualFold(n, in.Role) || strings.EqualFold(n, RoleHead(in.Role)) || !looksNamed(n) {
		return Draft{}, ErrNoDraft
	}
	for _, t := range in.Taken {
		if SameName(d.Name, t) {
			return Draft{}, ErrNoDraft
		}
	}
	return d, nil
}
